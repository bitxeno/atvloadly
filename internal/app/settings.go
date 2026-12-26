package app

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/utils"
)

var (
	Settings *SettingsConfiguration

	settingsPath   string
	saveSettingsMu sync.Mutex
)

const (
	OneDayAgoMode TaskMode = "1"
	CustomMode    TaskMode = "2"
)

type TaskMode string

type SettingsConfiguration struct {
	App struct {
		Language string `koanf:"language" json:"language"`
	} `koanf:"app" json:"app"`
	Task struct {
		Enabled       bool     `koanf:"enabled" json:"enabled" default:"true"`
		IphoneEnabled bool     `koanf:"iphone_enabled" json:"iphone_enabled" default:"true"`
		Mode          TaskMode `koanf:"mode" json:"mode" default:"1"`
		CrodTime      string   `koanf:"crod_time" json:"crod_time" default:"0,30 3-6 * * *"`
		AdvanceDays   int      `koanf:"advance_days" json:"advance_days" default:"1"`
	} `koanf:"task" json:"task"`
	Update struct {
		CheckInterval int `koanf:"check_interval" json:"check_interval" default:"6"` // hours between background update checks, 0 disables them
		// GitHubToken holds the AES-256-GCM sealed token (base64) persisted
		// in settings.json. It never holds plaintext: read it with
		// GetGitHubToken and write it with Set/DeleteGitHubToken. The
		// settings API only reports whether a token is configured.
		GitHubToken string `koanf:"github_token" json:"github_token"`
		// NotifiedRelease is the atvloadly release tag already notified, so
		// each new release is notified once across restarts.
		NotifiedRelease string `koanf:"notified_release" json:"notified_release"`
		// ReleaseNotify enables the notification of new atvloadly releases.
		ReleaseNotify bool `koanf:"release_notify" json:"release_notify" default:"true"`
	} `koanf:"update" json:"update"`
	Notification struct {
		Enabled  bool   `koanf:"enabled" json:"enabled"`
		Type     string `koanf:"type" json:"type" default:"weixin"`
		Telegram struct {
			BotToken string `koanf:"bot_token" json:"bot_token"`
			ChatID   string `koanf:"chat_id" json:"chat_id"`
		} `koanf:"telegram" json:"telegram"`
		Weixin struct {
			CorpID     string `koanf:"corp_id" json:"corp_id"`
			CorpSecret string `koanf:"corp_secret" json:"corp_secret"`
			AgentID    string `koanf:"agent_id" json:"agent_id"`
			ToUser     string `koanf:"to_user" json:"to_user"`
		} `koanf:"weixin" json:"weixin"`
		Bark struct {
			BarkServer string `koanf:"bark_server" json:"bark_server" default:"https://api.day.app"`
			DeviceKey  string `koanf:"device_key" json:"device_key"`
		} `koanf:"bark" json:"bark"`
		Email struct {
			SMTPHost string `koanf:"smtp_host" json:"smtp_host"`
			SMTPPort int    `koanf:"smtp_port" json:"smtp_port" default:"587"`
			Username string `koanf:"username" json:"username"`
			Password string `koanf:"password" json:"password"`
			From     string `koanf:"from" json:"from"`
			To       string `koanf:"to" json:"to"`
		} `koanf:"email" json:"email"`
		Webhook struct {
			URL         string `koanf:"url" json:"url"`
			Method      string `koanf:"method" json:"method" default:"POST"`
			ContentType string `koanf:"content_type" json:"content_type" default:"application/json"`
			Header      string `koanf:"header" json:"header"`
			Body        string `koanf:"body" json:"body"`
		} `koanf:"webhook" json:"webhook"`
	} `koanf:"notification" json:"notification"`
	Network struct {
		ProxyEnabled bool   `koanf:"proxy_enabled" json:"proxy_enabled"`
		HTTPProxy    string `koanf:"http_proxy" json:"http_proxy"`
		HTTPSProxy   string `koanf:"https_proxy" json:"https_proxy"`
	} `koanf:"network" json:"network"`
	Advanced struct {
		// DebugMode turns on debug logging for both atvloadly and the signing
		// engine: install commands run with RUST_LOG=debug and the application
		// log level drops to debug.
		DebugMode bool `koanf:"debug_mode" json:"debug_mode"`
	} `koanf:"advanced" json:"advanced"`
}

func SaveSettings() {
	saveSettingsMu.Lock()
	defer saveSettingsMu.Unlock()

	if settingsPath == "" {
		log.Info("Setting path is empty.")
		return
	}
	if err := writeSettings(settingsPath, utils.ToIndentJSON(Settings)); err != nil {
		log.Err(err).Msg("Save settings error.")
		return
	}
	log.Infof("Save settings success. %s", settingsPath)
}

// writeSettings replaces the file at path in one step, so a crash or a full
// disk leaves the previous settings in place. os.CreateTemp creates the file
// with mode 0600: the settings hold tokens and passwords.
// A settings.json that is mounted into the container on its own cannot be
// replaced and is written in place.
func writeSettings(path string, data []byte) error {
	// Replace the file a symlink points to, not the link.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.json")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		log.Warnf("Could not replace %s, writing it in place: %v", path, err)
		return os.WriteFile(path, data, 0o600)
	}
	return nil
}

// redactSecret reports whether a secret value is set without revealing it.
func redactSecret(v string) string {
	if v == "" {
		return "(empty)"
	}
	return "(set)"
}

// redactProxyURL strips userinfo (username/password) from a proxy URL so debug
// logs never leak credentials embedded like http://user:password@proxy.
func redactProxyURL(raw string) string {
	if raw == "" {
		return ""
	}
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		if u.User != nil {
			u.User = url.UserPassword("***", "***")
			return u.String()
		}
		return raw
	}
	// Fallback for values url.Parse cannot handle: mask userinfo manually.
	if i := strings.LastIndex(raw, "@"); i != -1 {
		if j := strings.Index(raw, "://"); j != -1 && j+3 < i {
			return raw[:j+3] + "***:***@" + raw[i+1:]
		}
		return "***:***@" + raw[i+1:]
	}
	return raw
}

// printRedactedSettings logs the settings for --debug without leaking tokens,
// passwords or the sealed GitHub blob.
func printRedactedSettings() {
	if Settings == nil {
		return
	}
	redacted := map[string]any{
		"app":  Settings.App,
		"task": Settings.Task,
		"update": map[string]any{
			"check_interval": Settings.Update.CheckInterval,
			"release_notify": Settings.Update.ReleaseNotify,
			"github_token":   redactSecret(Settings.Update.GitHubToken),
		},
		"notification": map[string]any{
			"enabled":  Settings.Notification.Enabled,
			"type":     Settings.Notification.Type,
			"telegram": map[string]any{"bot_token": redactSecret(Settings.Notification.Telegram.BotToken), "chat_id": Settings.Notification.Telegram.ChatID},
			"weixin":   map[string]any{"corp_id": Settings.Notification.Weixin.CorpID, "corp_secret": redactSecret(Settings.Notification.Weixin.CorpSecret), "agent_id": Settings.Notification.Weixin.AgentID},
			"bark":     map[string]any{"bark_server": Settings.Notification.Bark.BarkServer, "device_key": redactSecret(Settings.Notification.Bark.DeviceKey)},
			"email":    map[string]any{"username": Settings.Notification.Email.Username, "password": redactSecret(Settings.Notification.Email.Password)},
			"webhook":  map[string]any{"url": Settings.Notification.Webhook.URL, "method": Settings.Notification.Webhook.Method},
		},
		"network": map[string]any{
			"proxy_enabled": Settings.Network.ProxyEnabled,
			"http_proxy":    redactProxyURL(Settings.Network.HTTPProxy),
			"https_proxy":   redactProxyURL(Settings.Network.HTTPSProxy),
		},
		"advanced": map[string]any{
			"debug_mode": Settings.Advanced.DebugMode,
		},
	}
	log.Infof("Load settings (redacted): %s", utils.ToJSON(redacted))
}
