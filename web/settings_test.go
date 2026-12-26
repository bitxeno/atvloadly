package web

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/secret"
	"github.com/gofiber/fiber/v2"
	"github.com/rs/zerolog"
)

const settingsChildEnv = "ATVLOADLY_WEB_SETTINGS_CHILD"

// runSettingsUpdateInFreshProcess reruns the calling test in its own test
// process and reports whether the current process is that child. Saving update
// settings calls task.ReloadTask, which starts the process-wide install worker.
// In the full web test binary that worker drains installs left queued by the
// router tests and writes into their temporary directories while Go removes
// them. A fresh process has an empty queue, so the worker stays idle.
func runSettingsUpdateInFreshProcess(t *testing.T) bool {
	t.Helper()
	if os.Getenv(settingsChildEnv) == "1" {
		return true
	}

	cmd := exec.Command(os.Args[0], "-test.v", "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), settingsChildEnv+"=1")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("isolated test process failed: %v\n%s", err, output)
	}
	if !strings.Contains(string(output), "--- PASS: "+t.Name()) {
		t.Fatalf("isolated test process did not run %s:\n%s", t.Name(), output)
	}
	return false
}

func setupGithubTokenSettings(t *testing.T, token string) {
	t.Helper()
	oldSettings := app.Settings
	oldConfig := app.Config
	t.Cleanup(func() { app.Settings = oldSettings; app.Config = oldConfig })

	app.Settings = &app.SettingsConfiguration{}
	app.Settings.Update.CheckInterval = 6
	app.Settings.Task.Enabled = true
	app.Settings.Task.CrodTime = "0,30 3-6 * * *"
	app.Settings.Task.AdvanceDays = 1
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()

	keyFile := filepath.Join(t.TempDir(), "keys", "secret-store.key")
	secret.Configure(keyFile)
	t.Cleanup(func() { secret.Configure("") })

	if token != "" {
		if err := app.SetGitHubToken(token); err != nil {
			t.Fatalf("SetGitHubToken: %v", err)
		}
	}
}

func decodeAPI(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	if result.Code != 200 {
		t.Fatalf("code = %d (%s), body %q", result.Code, result.Msg, body)
	}
	if len(result.Data) == 0 || string(result.Data) == "true" || string(result.Data) == "null" {
		return nil
	}
	var data map[string]any
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatalf("decode data %q: %v", result.Data, err)
	}
	return data
}

func TestGetSettingsNeverLeaksGitHubToken(t *testing.T) {
	const token = "ghp_1234567890abcdef1234567890ab"
	setupGithubTokenSettings(t, token)
	server, _ := newTestServer(t)

	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if err != nil {
		t.Fatal(err)
	}
	data := decodeAPI(t, resp)
	raw, _ := json.Marshal(data)
	if strings.Contains(string(raw), token) {
		t.Fatal("GET /api/settings leaks the full token")
	}
	update, _ := data["update"].(map[string]any)
	if update == nil {
		t.Fatal("missing update section")
	}
	if _, ok := update["github_token"]; ok {
		t.Fatal("GET /api/settings exposes github_token")
	}
	if _, ok := update["github_token_sealed"]; ok {
		t.Fatal("GET /api/settings exposes the sealed token")
	}
	if _, ok := update["github_token_masked"]; ok {
		t.Fatal("GET /api/settings exposes a token mask")
	}
	if update["github_token_set"] != true {
		t.Fatalf("github_token_set = %v, want true", update["github_token_set"])
	}
}

func TestSaveUpdateSettingsBlankRemovesToken(t *testing.T) {
	if !runSettingsUpdateInFreshProcess(t) {
		return
	}
	const token = "ghp_1234567890abcdef1234567890ab"
	setupGithubTokenSettings(t, token)
	server, _ := newTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/settings/update", strings.NewReader(`{"check_interval":12,"github_token":""}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = decodeAPI(t, resp)
	if app.GitHubTokenConfigured() {
		t.Fatal("blank save did not remove the token")
	}
	if app.Settings.Update.CheckInterval != 12 {
		t.Fatalf("interval = %d, want 12", app.Settings.Update.CheckInterval)
	}
}

func TestSaveUpdateSettingsAbsentTokenKeepsIt(t *testing.T) {
	if !runSettingsUpdateInFreshProcess(t) {
		return
	}
	const token = "ghp_1234567890abcdef1234567890ab"
	setupGithubTokenSettings(t, token)
	server, _ := newTestServer(t)

	req := httptest.NewRequest(http.MethodPost, "/api/settings/update", strings.NewReader(`{"check_interval":12}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = decodeAPI(t, resp)
	if got := app.GetGitHubToken(); got != token {
		t.Fatalf("absent token field cleared it, got %q", got)
	}
}

func TestSaveUpdateSettingsReplacesAndClearsToken(t *testing.T) {
	if !runSettingsUpdateInFreshProcess(t) {
		return
	}
	setupGithubTokenSettings(t, "")
	server, _ := newTestServer(t)

	const token = "github_pat_1234567890abcdefghij1234567890abcd"
	req := httptest.NewRequest(http.MethodPost, "/api/settings/update", strings.NewReader(`{"check_interval":6,"github_token":"`+token+`"}`))
	req.Header.Set("Content-Type", "application/json")
	if resp, err := server.Test(req); err != nil {
		t.Fatal(err)
	} else {
		_ = decodeAPI(t, resp)
	}
	if got := app.GetGitHubToken(); got != token {
		t.Fatalf("token = %q, want the new value", got)
	}

	clearReq := httptest.NewRequest(http.MethodPost, "/api/settings/update", strings.NewReader(`{"check_interval":6,"clear_github_token":true}`))
	clearReq.Header.Set("Content-Type", "application/json")
	if resp, err := server.Test(clearReq); err != nil {
		t.Fatal(err)
	} else {
		_ = decodeAPI(t, resp)
	}
	if app.GitHubTokenConfigured() {
		t.Fatal("clear flag did not remove the token")
	}

	maskedReq := httptest.NewRequest(http.MethodPost, "/api/settings/update", strings.NewReader(`{"github_token":"ghp_****abcd"}`))
	maskedReq.Header.Set("Content-Type", "application/json")
	resp, err := server.Test(maskedReq)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var result struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if result.Code != -1 {
		t.Fatalf("masked preview accepted, code = %d", result.Code)
	}
}

// The reset endpoint names the account it resets, because Anisette state is
// provisioned per account; the flag it reports is the engine result.
func TestResetAnisetteRouteRunsEngineCommandForAccount(t *testing.T) {
	engineDir := t.TempDir()
	record := filepath.Join(engineDir, "args")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + record + "\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(engineDir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", engineDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	server, _ := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/settings/reset/anisette", strings.NewReader(`{"email":"user@example.com"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = decodeAPI(t, resp)

	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("the engine was not run: %v", err)
	}
	want := "anisette reset -u user@example.com"
	if got := strings.Join(strings.Fields(string(data)), " "); got != want {
		t.Errorf("arguments = %q, want %q", got, want)
	}
}

// Without an account the request names no Anisette state to reset, so it is
// rejected instead of resetting an unrelated account.
func TestResetAnisetteRouteRejectsMissingAccount(t *testing.T) {
	engineDir := t.TempDir()
	record := filepath.Join(engineDir, "args")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + record + "\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(engineDir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", engineDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	server, _ := newTestServer(t)
	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/settings/reset/anisette", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	if result.Code == 200 {
		t.Fatalf("a missing account was accepted, body %q", body)
	}
	if _, err := os.Stat(record); !os.IsNotExist(err) {
		t.Errorf("the engine was run without an account (stat err = %v)", err)
	}
}

// The anisette account list comes from the engine, so an account whose login
// failed but whose data still exists is offered for reset, marked orphaned when
// it is absent from accounts.json.
func TestAnisetteAccountsRouteReadsEngineList(t *testing.T) {
	// Isolate the engine's data directory so a real accounts.json is not read.
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), ".config"))
	engineDir := t.TempDir()
	script := "#!/bin/sh\n" +
		"cat <<'EOF'\n" +
		"Accounts with Anisette data:\n" +
		"ACCOUNT                           NAME                  TEAM ID\n" +
		"orphan@example.com                -                     -\n" +
		"EOF\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(engineDir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", engineDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	server, _ := newTestServer(t)
	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/settings/anisette/accounts", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Code int `json:"code"`
		Data []struct {
			Email  string `json:"email"`
			Name   string `json:"name"`
			TeamID string `json:"team_id"`
			Orphan bool   `json:"orphan"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	if result.Code != 200 {
		t.Fatalf("code = %d, body %q", result.Code, body)
	}
	if len(result.Data) != 1 {
		t.Fatalf("got %d accounts, want 1: %+v", len(result.Data), result.Data)
	}
	if result.Data[0].Email != "orphan@example.com" {
		t.Errorf("email = %q, want orphan@example.com", result.Data[0].Email)
	}
	if !result.Data[0].Orphan {
		t.Error("an account absent from accounts.json was not marked orphaned")
	}
}

// Deleting leftover anisette data for an orphaned account runs the engine's
// remove command for that account.
func TestRemoveAnisetteRouteRunsEngineCommandForAccount(t *testing.T) {
	engineDir := t.TempDir()
	record := filepath.Join(engineDir, "args")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + record + "\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(engineDir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", engineDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	server, _ := newTestServer(t)
	req := httptest.NewRequest(http.MethodPost, "/api/settings/remove/anisette", strings.NewReader(`{"email":"orphan@example.com"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = decodeAPI(t, resp)

	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("the engine was not run: %v", err)
	}
	want := "anisette remove -u orphan@example.com"
	if got := strings.Join(strings.Fields(string(data)), " "); got != want {
		t.Errorf("arguments = %q, want %q", got, want)
	}
}

func TestSaveUpdateSettingsReleaseNotify(t *testing.T) {
	if !runSettingsUpdateInFreshProcess(t) {
		return
	}
	setupGithubTokenSettings(t, "ghp_1234567890abcdef1234567890ab")
	app.Settings.Update.ReleaseNotify = true
	server, _ := newTestServer(t)

	post := func(body string) {
		req := httptest.NewRequest(http.MethodPost, "/api/settings/update", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = decodeAPI(t, resp)
	}

	post(`{"check_interval":6,"release_notify":false}`)
	if app.Settings.Update.ReleaseNotify {
		t.Fatal("release_notify=false did not disable release notifications")
	}
	post(`{"check_interval":6}`)
	if app.Settings.Update.ReleaseNotify {
		t.Fatal("an absent release_notify changed the setting")
	}
}

// The debug mode toggle is persisted through the flat advanced section and
// takes effect on the running process without a restart.
func TestSaveAdvancedSettingsDebugMode(t *testing.T) {
	previous := app.Settings
	app.Settings = &app.SettingsConfiguration{}
	t.Cleanup(func() { app.Settings = previous })
	log.SetInfoLevel()
	t.Cleanup(log.SetInfoLevel)

	server, _ := newTestServer(t)

	post := func(body string) {
		req := httptest.NewRequest(http.MethodPost, "/api/settings/advanced", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = decodeAPI(t, resp)
	}

	post(`{"advanced":{"debug_mode":true}}`)
	if !app.Settings.Advanced.DebugMode {
		t.Fatal("debug_mode=true was not persisted")
	}
	if zerolog.GlobalLevel() != zerolog.DebugLevel {
		t.Fatalf("log level = %v, want debug", zerolog.GlobalLevel())
	}

	getResp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if err != nil {
		t.Fatal(err)
	}
	data := decodeAPI(t, getResp)
	advanced, _ := data["advanced"].(map[string]any)
	if advanced == nil || advanced["debug_mode"] != true {
		t.Fatalf("GET /api/settings advanced = %v, want debug_mode true", data["advanced"])
	}

	post(`{"advanced":{"debug_mode":false}}`)
	if app.Settings.Advanced.DebugMode {
		t.Fatal("debug_mode=false was not persisted")
	}
	if zerolog.GlobalLevel() != zerolog.InfoLevel {
		t.Fatalf("log level = %v, want info", zerolog.GlobalLevel())
	}
}

const (
	testTelegramToken       = "telegram-secret-token-123"
	testWeixinCorpSecret    = "weixin-secret-value-456"
	testBarkDeviceKey       = "bark-secret-device-key-789"
	testEmailPassword       = "email-smtp-password-abc"
	testWebhookHeaderSecret = "Authorization: Bearer webhook-secret-def"
)

func setupNotificationSettings(t *testing.T) {
	t.Helper()
	oldSettings := app.Settings
	t.Cleanup(func() { app.Settings = oldSettings })

	app.Settings = &app.SettingsConfiguration{}
	n := &app.Settings.Notification
	n.Enabled = true
	n.Type = "email"
	n.Telegram.BotToken = testTelegramToken
	n.Telegram.ChatID = "123456"
	n.Weixin.CorpID = "corp-id"
	n.Weixin.CorpSecret = testWeixinCorpSecret
	n.Weixin.AgentID = "1000002"
	n.Weixin.ToUser = "@all"
	n.Bark.BarkServer = "https://api.day.app"
	n.Bark.DeviceKey = testBarkDeviceKey
	n.Email.SMTPHost = "smtp.example.com"
	n.Email.SMTPPort = 587
	n.Email.Username = "mailer@example.com"
	n.Email.Password = testEmailPassword
	n.Email.From = "atvloadly@example.com"
	n.Email.To = "recipient@example.com"
	n.Webhook.URL = "https://hooks.example.com/notify"
	n.Webhook.Method = "POST"
	n.Webhook.ContentType = "application/json"
	n.Webhook.Header = testWebhookHeaderSecret
	n.Webhook.Body = `{"title":"{{title}}","message":"{{message}}"}`
}

func postNotification(t *testing.T, server *fiber.App, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatalf("decode %q: %v", raw, err)
	}
	return result.Code, result.Msg
}

func TestGetSettingsRedactsNotificationSecrets(t *testing.T) {
	setupNotificationSettings(t)
	server, _ := newTestServer(t)

	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if err != nil {
		t.Fatal(err)
	}
	data := decodeAPI(t, resp)
	raw, _ := json.Marshal(data)
	for _, secret := range []string{
		testTelegramToken,
		testWeixinCorpSecret,
		testBarkDeviceKey,
		testEmailPassword,
		testWebhookHeaderSecret,
	} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("GET /api/settings leaks notification secret %q", secret)
		}
	}

	notification, ok := data["notification"].(map[string]any)
	if !ok {
		t.Fatalf("missing notification section: %v", data["notification"])
	}
	checks := []struct {
		section    string
		secretKey  string
		flagKey    string
		nonSecret  string
		nonSecretW any
	}{
		{"telegram", "bot_token", "bot_token_set", "chat_id", "123456"},
		{"weixin", "corp_secret", "corp_secret_set", "corp_id", "corp-id"},
		{"bark", "device_key", "device_key_set", "bark_server", "https://api.day.app"},
		{"email", "password", "password_set", "smtp_host", "smtp.example.com"},
		{"webhook", "header", "header_set", "url", "https://hooks.example.com/notify"},
	}
	for _, check := range checks {
		section, ok := notification[check.section].(map[string]any)
		if !ok {
			t.Fatalf("missing notification.%s: %v", check.section, notification[check.section])
		}
		if _, ok := section[check.secretKey]; ok {
			t.Errorf("GET /api/settings exposes notification.%s.%s", check.section, check.secretKey)
		}
		if section[check.flagKey] != true {
			t.Errorf("notification.%s.%s = %v, want true", check.section, check.flagKey, section[check.flagKey])
		}
		if section[check.nonSecret] != check.nonSecretW {
			t.Errorf("notification.%s.%s = %v, want %v", check.section, check.nonSecret, section[check.nonSecret], check.nonSecretW)
		}
	}
}

func TestSaveNotificationSettingsPreservesOmittedSecrets(t *testing.T) {
	setupNotificationSettings(t)
	server, _ := newTestServer(t)

	body := `{"notification":{
		"enabled":true,
		"type":"email",
		"telegram":{"chat_id":"999999"},
		"weixin":{"corp_id":"new-corp","agent_id":"1000003","to_user":"user1"},
		"bark":{"bark_server":"https://bark.example.com"},
		"email":{"smtp_host":"smtp2.example.com","smtp_port":465,"username":"new@example.com","from":"newfrom@example.com","to":"newto@example.com"},
		"webhook":{"url":"https://hooks.example.com/v2","method":"POST","content_type":"application/json","body":"{}"}
	}}`
	if code, msg := postNotification(t, server, "/api/settings/notification", body); code != 200 {
		t.Fatalf("save failed: code=%d msg=%q", code, msg)
	}

	n := app.Settings.Notification
	if n.Telegram.BotToken != testTelegramToken {
		t.Errorf("telegram bot token = %q, want stored secret preserved", n.Telegram.BotToken)
	}
	if n.Weixin.CorpSecret != testWeixinCorpSecret {
		t.Errorf("weixin corp secret = %q, want stored secret preserved", n.Weixin.CorpSecret)
	}
	if n.Bark.DeviceKey != testBarkDeviceKey {
		t.Errorf("bark device key = %q, want stored secret preserved", n.Bark.DeviceKey)
	}
	if n.Email.Password != testEmailPassword {
		t.Errorf("email password = %q, want stored secret preserved", n.Email.Password)
	}
	if n.Webhook.Header != testWebhookHeaderSecret {
		t.Errorf("webhook header = %q, want stored secret preserved", n.Webhook.Header)
	}

	if n.Telegram.ChatID != "999999" || n.Email.SMTPHost != "smtp2.example.com" || n.Email.SMTPPort != 465 {
		t.Errorf("non-secret fields were not updated: %+v", n)
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if err != nil {
		t.Fatal(err)
	}
	data := decodeAPI(t, resp)
	notification := data["notification"].(map[string]any)
	for _, check := range []struct{ section, flag string }{
		{"telegram", "bot_token_set"},
		{"weixin", "corp_secret_set"},
		{"bark", "device_key_set"},
		{"email", "password_set"},
		{"webhook", "header_set"},
	} {
		section := notification[check.section].(map[string]any)
		if section[check.flag] != true {
			t.Errorf("after save notification.%s.%s = %v, want true", check.section, check.flag, section[check.flag])
		}
	}
}

func TestSaveNotificationSettingsReplacesAndClearsSecrets(t *testing.T) {
	setupNotificationSettings(t)
	server, _ := newTestServer(t)

	replaceBody := `{"notification":{
		"enabled":true,
		"type":"email",
		"telegram":{"bot_token":"new-telegram-token","chat_id":"123456"},
		"weixin":{"corp_id":"corp-id","agent_id":"1000002","to_user":"@all"},
		"bark":{"bark_server":"https://api.day.app"},
		"email":{"smtp_host":"smtp.example.com","smtp_port":587,"username":"mailer@example.com","from":"atvloadly@example.com","to":"recipient@example.com"},
		"webhook":{"url":"https://hooks.example.com/notify","method":"POST","content_type":"application/json","body":"{}"}
	}}`
	if code, msg := postNotification(t, server, "/api/settings/notification", replaceBody); code != 200 {
		t.Fatalf("replace failed: code=%d msg=%q", code, msg)
	}
	n := app.Settings.Notification
	if n.Telegram.BotToken != "new-telegram-token" {
		t.Errorf("telegram bot token = %q, want replaced value", n.Telegram.BotToken)
	}
	if n.Email.Password != testEmailPassword || n.Weixin.CorpSecret != testWeixinCorpSecret {
		t.Errorf("omitted secrets changed: email=%q weixin=%q", n.Email.Password, n.Weixin.CorpSecret)
	}

	clearBody := `{"notification":{
		"enabled":true,
		"type":"email",
		"telegram":{"chat_id":"123456"},
		"weixin":{"corp_id":"corp-id","corp_secret":"","agent_id":"1000002","to_user":"@all"},
		"bark":{"bark_server":"https://api.day.app"},
		"email":{"smtp_host":"smtp.example.com","smtp_port":587,"username":"mailer@example.com","password":"","from":"atvloadly@example.com","to":"recipient@example.com"},
		"webhook":{"url":"https://hooks.example.com/notify","method":"POST","content_type":"application/json","header":"","body":"{}"}
	}}`
	if code, msg := postNotification(t, server, "/api/settings/notification", clearBody); code != 200 {
		t.Fatalf("clear failed: code=%d msg=%q", code, msg)
	}
	n = app.Settings.Notification
	if n.Telegram.BotToken != "new-telegram-token" {
		t.Errorf("omitted telegram token = %q, want preserved value", n.Telegram.BotToken)
	}
	if n.Weixin.CorpSecret != "" || n.Email.Password != "" || n.Webhook.Header != "" {
		t.Errorf("blank secrets were not cleared: weixin=%q email=%q header=%q", n.Weixin.CorpSecret, n.Email.Password, n.Webhook.Header)
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if err != nil {
		t.Fatal(err)
	}
	data := decodeAPI(t, resp)
	notification := data["notification"].(map[string]any)
	for _, check := range []struct {
		section string
		flag    string
		want    bool
	}{
		{"telegram", "bot_token_set", true},
		{"weixin", "corp_secret_set", false},
		{"email", "password_set", false},
		{"webhook", "header_set", false},
		{"bark", "device_key_set", true},
	} {
		section := notification[check.section].(map[string]any)
		if section[check.flag] != check.want {
			t.Errorf("notification.%s.%s = %v, want %v", check.section, check.flag, section[check.flag], check.want)
		}
	}
}

func TestSendTestNotificationUsesStoredSecrets(t *testing.T) {
	setupNotificationSettings(t)

	// Reserve an unused local port so the SMTP dial fails fast after the
	// notification service has been built with the stored credentials.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	n := &app.Settings.Notification
	n.Type = "email"
	n.Email.SMTPHost = "127.0.0.1"
	n.Email.SMTPPort = port
	n.Email.Username = "mailer@example.com"
	n.Email.Password = testEmailPassword
	n.Email.From = "atvloadly@example.com"
	n.Email.To = "recipient@example.com"

	server, _ := newTestServer(t)

	body := `{"notification":{
		"enabled":true,
		"type":"email",
		"email":{
			"smtp_host":"127.0.0.1",
			"smtp_port":` + strconv.Itoa(port) + `,
			"username":"mailer@example.com",
			"from":"atvloadly@example.com",
			"to":"recipient@example.com"
		}
	}}`
	code, msg := postNotification(t, server, "/api/notify/send/test", body)
	if code == 200 {
		t.Fatal("test notification unexpectedly succeeded against a closed port")
	}
	if strings.Contains(msg, "requires both username and password") {
		t.Fatalf("stored password was not used: %q", msg)
	}
	if !strings.Contains(msg, "send email via 127.0.0.1") {
		t.Fatalf("error = %q, want the SMTP dial error", msg)
	}

	// An explicitly blank password overrides the stored one instead of
	// silently falling back to it.
	clearedBody := strings.Replace(body, `"from":`, `"password":"","from":`, 1)
	code, msg = postNotification(t, server, "/api/notify/send/test", clearedBody)
	if code == 200 {
		t.Fatal("test notification with cleared password succeeded")
	}
	if !strings.Contains(msg, "requires both username and password") {
		t.Fatalf("cleared password error = %q, want validation error", msg)
	}
}

func TestMaskProxyPassword(t *testing.T) {
	for proxy, want := range map[string]string{
		"":                                  "",
		"http://proxy.example.com:8080":     "http://proxy.example.com:8080",
		"http://user@proxy.example.com":     "http://user@proxy.example.com",
		"http://user:p@ss:1@proxy.lan:8080": "http://user:******@proxy.lan:8080",
		"user:pass@proxy.lan:8080":          "user:******@proxy.lan:8080",
	} {
		if got := maskProxyPassword(proxy); got != want {
			t.Errorf("maskProxyPassword(%q) = %q, want %q", proxy, got, want)
		}
	}
}

func TestSaveNetworkSettingsKeepsMaskedPassword(t *testing.T) {
	const stored = "http://user:proxy-secret@proxy.lan:8080"
	previous := app.Settings
	app.Settings = &app.SettingsConfiguration{}
	app.Settings.Network.ProxyEnabled = true
	app.Settings.Network.HTTPProxy = stored
	t.Cleanup(func() { app.Settings = previous })
	server, _ := newTestServer(t)

	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(decodeAPI(t, resp))
	if strings.Contains(string(raw), "proxy-secret") {
		t.Fatal("GET /api/settings returns the proxy password")
	}

	tests := []struct {
		name, proxy, want string
		code              int
	}{
		{"unchanged", "http://user:******@proxy.lan:8080", stored, 200},
		{"other host with the mask", "http://user:******@other.lan:8080", stored, -1},
		{"new password", "http://user:new@proxy.lan:8080", "http://user:new@proxy.lan:8080", 200},
		{"cleared", "", "", 200},
	}
	for _, tt := range tests {
		body, _ := json.Marshal(map[string]any{"network": map[string]any{"proxy_enabled": true, "http_proxy": tt.proxy}})
		req := httptest.NewRequest(http.MethodPost, "/api/settings/network", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Code int `json:"code"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if result.Code != tt.code || app.Settings.Network.HTTPProxy != tt.want {
			t.Fatalf("%s: code %d, proxy %q; want %d, %q", tt.name, result.Code, app.Settings.Network.HTTPProxy, tt.code, tt.want)
		}
	}
}
