package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/manager"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/bitxeno/atvloadly/internal/service"
	"github.com/bitxeno/atvloadly/internal/signing"
	"github.com/bitxeno/atvloadly/internal/task"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// newTestServer returns the routed server over a fresh data directory and
// database. It returns the data directory.
func newTestServer(t *testing.T) (*fiber.App, string) {
	t.Helper()
	previous := app.Config
	dataDir := t.TempDir()
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = dataDir
	t.Cleanup(func() { app.Config = previous })

	// manager.GetRunEnvs (probed by the capabilities route) reads app.Settings.
	// Only provide a default when a test has not set its own, so tests that
	// configure settings before calling newTestServer keep them.
	if app.Settings == nil {
		app.Settings = &app.SettingsConfiguration{}
		t.Cleanup(func() { app.Settings = nil })
	}

	store := db.Open(db.Config{Path: t.TempDir(), FileName: "test.db"})
	if err := store.AutoMigrate(&model.InstalledApp{}, &model.SigningIdentity{}, &model.AppBackup{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sqlDB, err := db.Store().DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	server := fiber.New()
	route(server)
	return server, dataDir
}

func writeFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The icon route serves the icons stored with installed apps only: a record
// pointing anywhere else must not expose that file.
func TestAppIconServesOnlyStoredIcons(t *testing.T) {
	server, dataDir := newTestServer(t)
	stored := writeFile(t, filepath.Join(dataDir, "ipa", "1", "app.png"), "stored icon")
	uploaded := writeFile(t, filepath.Join(dataDir, "tmp", "app_1.png"), "uploaded icon")
	outside := writeFile(t, filepath.Join(t.TempDir(), "secret"), "secret")

	tests := []struct {
		name     string
		icon     string
		wantCode int
	}{
		{name: "stored icon", icon: stored, wantCode: http.StatusOK},
		{name: "outside the data directory", icon: outside, wantCode: http.StatusNotFound},
		{name: "upload directory", icon: uploaded, wantCode: http.StatusNotFound},
		{name: "no icon", wantCode: http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			record := model.InstalledApp{IpaName: "Test", Icon: tt.icon}
			if err := db.Store().Create(&record).Error; err != nil {
				t.Fatal(err)
			}
			resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/apps/"+strconv.FormatUint(uint64(record.ID), 10)+"/icon", nil))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != tt.wantCode {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tt.wantCode)
			}
			if tt.wantCode == http.StatusOK && string(body) != "stored icon" {
				t.Fatalf("body = %q, want the stored icon", body)
			}
			if tt.wantCode != http.StatusOK && len(body) != 0 {
				t.Fatalf("refused icon leaked %q", body)
			}
		})
	}
}

func TestActivityLogAPIListsLegacyAndArchivedRuns(t *testing.T) {
	server, dataDir := newTestServer(t)
	installed := model.InstalledApp{IpaName: "Sample app", Device: "Apple TV", Version: "1.0", RefreshedResult: true}
	if err := db.Store().Create(&installed).Error; err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(dataDir, "log", "task_"+strconv.FormatUint(uint64(installed.ID), 10)+".log")
	writeFile(t, legacyPath, "legacy run output")

	legacyEntries := requestActivityEntries(t, server)
	if len(legacyEntries) != 1 || legacyEntries[0].AppID != installed.ID {
		t.Fatalf("legacy activity entries = %#v, want the pre-history log as one entry", legacyEntries)
	}
	if again := requestActivityEntries(t, server); len(again) != 1 || again[0].RunID != legacyEntries[0].RunID {
		t.Fatalf("activity entries on the next list = %#v, want the same preserved entry", again)
	}
	legacyResponse, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/activity/logs/"+legacyEntries[0].RunID, nil))
	if err != nil {
		t.Fatal(err)
	}
	legacyBody, _ := io.ReadAll(legacyResponse.Body)
	_ = legacyResponse.Body.Close()
	if legacyResponse.StatusCode != http.StatusOK || string(legacyBody) != "legacy run output" {
		t.Fatalf("legacy log response = (%d, %q), want saved legacy output", legacyResponse.StatusCode, legacyBody)
	}

	install := manager.NewInstallManager()
	install.WriteLog("archived run output")
	install.SaveLog(installed.ID, manager.ActivityLogEntry{AppName: installed.IpaName, Device: installed.Device, Version: installed.Version, Status: "success"})
	entries := requestActivityEntries(t, server)
	if len(entries) != 2 {
		t.Fatalf("activity entries after a run = %d, want legacy plus archived run", len(entries))
	}
	pageResponse, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/activity/logs?offset=1&limit=1", nil))
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Data struct {
			Entries []manager.ActivityLogEntry `json:"entries"`
			Total   int                        `json:"total"`
			Offset  int                        `json:"offset"`
			Limit   int                        `json:"limit"`
		} `json:"data"`
	}
	if err := json.NewDecoder(pageResponse.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	_ = pageResponse.Body.Close()
	if page.Data.Total != 2 || page.Data.Offset != 1 || page.Data.Limit != 1 || len(page.Data.Entries) != 1 {
		t.Fatalf("paginated activity response = %#v, want one row at offset 1 of 2", page.Data)
	}
	if entries[0].RunID == legacyEntries[0].RunID || entries[0].Status != "success" {
		t.Fatalf("newest activity entry = %#v, want the successful archived run", entries[0])
	}

	archiveResponse, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/activity/logs/"+entries[0].RunID, nil))
	if err != nil {
		t.Fatal(err)
	}
	archiveBody, _ := io.ReadAll(archiveResponse.Body)
	_ = archiveResponse.Body.Close()
	if archiveResponse.StatusCode != http.StatusOK || string(archiveBody) != "archived run output" {
		t.Fatalf("archived log response = (%d, %q), want archived run output", archiveResponse.StatusCode, archiveBody)
	}
	// Escaped slashes reach the handler as one run ID; a plain "../" would be
	// cleaned by the router and never test the ID check.
	writeFile(t, filepath.Join(dataDir, "log", "history", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz.log"), "not a run")
	for _, runID := range []string{"..%2F..%2Fapp.db", "..%2Ftask_" + strconv.FormatUint(uint64(installed.ID), 10), "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"} {
		badResponse, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/activity/logs/"+runID, nil))
		if err != nil {
			t.Fatal(err)
		}
		_ = badResponse.Body.Close()
		if badResponse.StatusCode != http.StatusNotFound {
			t.Fatalf("invalid run ID %q status = %d, want 404", runID, badResponse.StatusCode)
		}
	}
}

func TestActivityLogAPIClampsPaging(t *testing.T) {
	server, _ := newTestServer(t)
	for i := 0; i < 3; i++ {
		install := manager.NewInstallManager()
		install.WriteLog("run output")
		install.SaveLog(uint(900200+i), manager.ActivityLogEntry{AppName: "Sample", Status: "success"})
	}
	tests := []struct {
		query                    string
		wantOffset, wantLimit, n int
	}{
		{"offset=-1&limit=2", 0, 2, 2},
		{"offset=abc", 0, 100, 3},
		{"offset=10", 3, 100, 0},
		{"limit=0", 0, 100, 3},
		{"limit=1000", 0, 200, 3},
		{"offset=2&limit=5", 2, 5, 1},
	}
	for _, tt := range tests {
		resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/activity/logs?"+tt.query, nil))
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Data struct {
				Entries []manager.ActivityLogEntry `json:"entries"`
				Total   int                        `json:"total"`
				Offset  int                        `json:"offset"`
				Limit   int                        `json:"limit"`
			} `json:"data"`
		}
		err = json.NewDecoder(resp.Body).Decode(&page)
		_ = resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if page.Data.Total != 3 || page.Data.Offset != tt.wantOffset || page.Data.Limit != tt.wantLimit || len(page.Data.Entries) != tt.n {
			t.Errorf("%s: total=%d offset=%d limit=%d rows=%d, want 3/%d/%d/%d", tt.query,
				page.Data.Total, page.Data.Offset, page.Data.Limit, len(page.Data.Entries), tt.wantOffset, tt.wantLimit, tt.n)
		}
	}
}

func requestActivityEntries(t *testing.T, server *fiber.App) []manager.ActivityLogEntry {
	t.Helper()
	response, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/activity/logs", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	var result struct {
		Code int `json:"code"`
		Data struct {
			Entries []manager.ActivityLogEntry `json:"entries"`
			Total   int                        `json:"total"`
			Offset  int                        `json:"offset"`
			Limit   int                        `json:"limit"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || result.Code != http.StatusOK {
		t.Fatalf("activity list response = (%d, %d)", response.StatusCode, result.Code)
	}
	return result.Data.Entries
}

// Deleting an app while it is queued for refresh/reinstall would remove its
// stored IPA directory out from under the worker. Refuse the delete until the
// operation has finished, matching the source-edit guards.
// A queued app has not started its run yet, so the saved log on disk belongs
// to the previous run and must not be shown as the current one.
func TestAppLogOfQueuedAppIsEmpty(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900101
	writeFile(t, filepath.Join(dataDir, "log", fmt.Sprintf("task_%d.log", appID)), "previous run output")
	record := model.InstalledApp{
		Model:            gorm.Model{ID: appID},
		IpaName:          "Test",
		IpaPath:          writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa"),
		BundleIdentifier: "com.example.queued",
		UDID:             "device",
		Account:          "user@example.com",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	if task.StartInstallApps([]model.InstalledApp{record}, false) != 1 {
		t.Fatal("failed to queue test app")
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodGet, fmt.Sprintf("/apps/%d/log", appID), nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(body), "previous run output") {
		t.Fatalf("queued app log = %q, want no output from the previous run", body)
	}
}

// The live list keeps every app field and adds device_name for the Activity
// page; an unknown device falls back to the record's Device.
func TestInstallingAppsCarryDeviceName(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900102
	record := model.InstalledApp{
		Model:            gorm.Model{ID: appID},
		IpaName:          "Live",
		IpaPath:          writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa"),
		BundleIdentifier: "com.example.live",
		UDID:             "device-not-discovered",
		Device:           "aa:bb:cc:dd:ee:ff",
		Account:          "user@example.com",
		Password:         "secret",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	if task.StartInstallApps([]model.InstalledApp{record}, false) != 1 {
		t.Fatal("failed to queue test app")
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/apps/installing", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var result struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	for _, item := range result.Data {
		if item["ID"] == float64(appID) {
			if item["ipa_name"] != "Live" || item["device_name"] != "aa:bb:cc:dd:ee:ff" || item["password"] != "" {
				t.Fatalf("installing app = %v, want its fields plus device_name", item)
			}
			return
		}
	}
	t.Fatalf("installing apps = %v, want app %d", result.Data, appID)
}

func TestDeleteRefusesInstallingApp(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900001
	ipaPath := writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa")
	record := model.InstalledApp{
		Model:            gorm.Model{ID: appID},
		IpaName:          "Test",
		IpaPath:          ipaPath,
		BundleIdentifier: "com.example.test",
		UDID:             "device",
		Account:          "user@example.com",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}

	if task.StartInstallApps([]model.InstalledApp{record}, false) != 1 {
		t.Fatal("failed to queue test app")
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(record.ID), 10)+"/delete", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		Code int `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Code != -1 {
		t.Fatalf("code = %d, want -1", result.Code)
	}
	if _, err := os.Stat(ipaPath); err != nil {
		t.Fatalf("stored IPA was removed while install is queued: %v", err)
	}
	var count int64
	if err := db.Store().Model(&model.InstalledApp{}).Where("id = ?", record.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("installed app record count = %d, want 1", count)
	}
}

// The operation progress route reports the queued backup operation, and
// returns a null data payload for an app that has no operation.
func TestAppOperationProgressRoute(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900105
	record := model.InstalledApp{
		Model:            gorm.Model{ID: appID},
		IpaName:          "Test",
		IpaPath:          writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa"),
		BundleIdentifier: "com.example.test",
		UDID:             "device",
		Account:          "user@example.com",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/backup", nil))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	resp, err = server.Test(httptest.NewRequest(http.MethodGet, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/operation-progress", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		Code int `json:"code"`
		Data struct {
			Operation string `json:"operation"`
			State     string `json:"state"`
			Step      string `json:"step"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Code != 200 || result.Data.Operation != "backup" || result.Data.State != "queued" || result.Data.Step != "queued" {
		t.Fatalf("progress = %+v", result)
	}

	resp2, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/apps/1/operation-progress", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp2.Body.Close() }()
	var empty struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&empty); err != nil {
		t.Fatal(err)
	}
	if empty.Code != 200 || string(empty.Data) != "null" {
		t.Fatalf("unknown app progress = %+v", empty)
	}
}

// A queued backup operation can be interrupted through the cancel route:
// its progress turns canceled and a second cancel is refused.
func TestAppOperationCancelRoute(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900106
	record := model.InstalledApp{
		Model:            gorm.Model{ID: appID},
		IpaName:          "Test",
		IpaPath:          writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa"),
		BundleIdentifier: "com.example.test",
		UDID:             "device",
		Account:          "user@example.com",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/backup", nil))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	resp, err = server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/operation-cancel", nil))
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Code int  `json:"code"`
		Data bool `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if result.Code != 200 || !result.Data {
		t.Fatalf("cancel = %+v, want success", result)
	}

	resp, err = server.Test(httptest.NewRequest(http.MethodGet, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/operation-progress", nil))
	if err != nil {
		t.Fatal(err)
	}
	var progress struct {
		Data struct {
			State string `json:"state"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&progress); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if progress.Data.State != "canceled" {
		t.Fatalf("state = %q, want canceled", progress.Data.State)
	}

	resp, err = server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/operation-cancel", nil))
	if err != nil {
		t.Fatal(err)
	}
	var again struct {
		Code int `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&again); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if again.Code != -1 {
		t.Fatalf("second cancel code = %d, want -1", again.Code)
	}
}

// Backing up an app that is currently installing is refused, so a row cannot
// change state under a running install.
func TestBackupRefusesInstallingApp(t *testing.T) {
	server, dataDir := newTestServer(t)
	// A unique app ID: the task's InstallingApps map is process-global and the
	// queued item is never drained in tests.
	const appID uint = 900103
	record := model.InstalledApp{
		Model:            gorm.Model{ID: appID},
		IpaName:          "Test",
		IpaPath:          writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa"),
		BundleIdentifier: "com.example.test",
		UDID:             "device",
		Account:          "user@example.com",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	if task.StartInstallApps([]model.InstalledApp{record}, false) != 1 {
		t.Fatal("failed to queue test app")
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(record.ID), 10)+"/backup", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		Code int `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Code != -1 {
		t.Fatalf("code = %d, want -1", result.Code)
	}
}

// A backup is data-only and needs no signing: an external-certificate app can
// be backed up too.
func TestBackupAllowsExternalApp(t *testing.T) {
	server, dataDir := newTestServer(t)
	// A unique app ID: the task's InstallingApps map is process-global and the
	// queued item is never drained in tests.
	const appID uint = 900104
	record := model.InstalledApp{
		Model:                  gorm.Model{ID: appID},
		IpaName:                "Test",
		IpaPath:                writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa"),
		BundleIdentifier:       "com.example.test",
		SignedBundleIdentifier: "com.example.test",
		UDID:                   "device",
		SigningMode:            model.SigningModeExternalCertificate,
		SigningIdentityID:      1,
		Enabled:                true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(record.ID), 10)+"/backup", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		Code int  `json:"code"`
		Data bool `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Code != 200 || !result.Data {
		t.Fatalf("backup external app = %+v, want success", result)
	}
}

// The backups route lists an app's saved backups and the restore route queues
// the chosen backup.
func TestAppBackupsRouteAndRestoreSelection(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900107
	record := model.InstalledApp{
		Model:            gorm.Model{ID: appID},
		IpaName:          "Test",
		IpaPath:          writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa"),
		BundleIdentifier: "com.example.test",
		UDID:             "device",
		Account:          "user@example.com",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	first := &model.AppBackup{AppID: appID, FileName: "backup-1.zip", Size: 100}
	if err := service.CreateAppBackup(first); err != nil {
		t.Fatal(err)
	}
	second := &model.AppBackup{AppID: appID, FileName: "backup-2.zip", Size: 200}
	if err := service.CreateAppBackup(second); err != nil {
		t.Fatal(err)
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/backups", nil))
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Code int `json:"code"`
		Data []struct {
			ID       uint   `json:"id"`
			FileName string `json:"file_name"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if list.Code != 200 || len(list.Data) != 2 || list.Data[0].FileName != "backup-2.zip" {
		t.Fatalf("backups list = %+v", list)
	}

	body := strings.NewReader(`{"backup_id":` + strconv.FormatUint(uint64(list.Data[1].ID), 10) + `}`)
	req := httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/restore", body)
	req.Header.Set("Content-Type", "application/json")
	resp, err = server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	var restored struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&restored); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if restored.Code != 200 {
		t.Fatalf("restore = %+v, want success", restored)
	}
}

// Restore requires a backup id that belongs to the app.
func TestRestoreRequiresOwnBackup(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900108
	record := model.InstalledApp{
		Model:            gorm.Model{ID: appID},
		IpaName:          "Test",
		IpaPath:          writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa"),
		BundleIdentifier: "com.example.test",
		UDID:             "device",
		Account:          "user@example.com",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	if err := service.CreateAppBackup(&model.AppBackup{AppID: 900999, FileName: "other.zip"}); err != nil {
		t.Fatal(err)
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/restore", strings.NewReader(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	var missing struct {
		Code int `json:"code"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&missing)
	_ = resp.Body.Close()
	if missing.Code != -1 {
		t.Fatalf("restore without backup_id = %+v, want error", missing)
	}

	resp, err = server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/restore", strings.NewReader(`{"backup_id":1}`)))
	if err != nil {
		t.Fatal(err)
	}
	var other struct {
		Code int `json:"code"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&other)
	_ = resp.Body.Close()
	if other.Code != -1 {
		t.Fatalf("restore with foreign backup = %+v, want error", other)
	}
}

// Deleting a backup removes both its record and its archive file.
func TestDeleteBackupDeletesRecordAndFile(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900109
	record := model.InstalledApp{
		Model:            gorm.Model{ID: appID},
		IpaName:          "Test",
		IpaPath:          writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa"),
		BundleIdentifier: "com.example.test",
		UDID:             "device",
		Account:          "user@example.com",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "backup")
	archive := writeFile(t, filepath.Join(backupDir, "backup-1.zip"), "zip")
	backup := &model.AppBackup{AppID: appID, FileName: "backup-1.zip", Size: 3}
	if err := service.CreateAppBackup(backup); err != nil {
		t.Fatal(err)
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/backups/"+strconv.FormatUint(uint64(backup.ID), 10)+"/delete", nil))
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
	if result.Code != 200 {
		t.Fatalf("delete backup = %+v, want success", result)
	}
	if _, err := os.Stat(archive); !os.IsNotExist(err) {
		t.Fatalf("backup file still exists: %v", err)
	}
	if backups, _ := service.GetAppBackups(appID); len(backups) != 0 {
		t.Fatalf("backup record not deleted: %+v", backups)
	}
}

// A manual refresh may retry with one certificate serial the user authorized
// to revoke, mirroring the install page. Anything else is refused before the
// task is queued.
func TestRefreshAcceptsCertificateRevocationSerial(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900002
	record := model.InstalledApp{
		Model:            gorm.Model{ID: appID},
		IpaName:          "Test",
		IpaPath:          writeFile(t, filepath.Join(dataDir, "ipa", strconv.FormatUint(uint64(appID), 10), "app.ipa"), "ipa"),
		BundleIdentifier: "com.example.test",
		UDID:             "device",
		Account:          "user@example.com",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}

	refresh := func(serial string) ApiResult {
		t.Helper()
		body, err := json.Marshal(map[string]string{"revoke_certificate_serial": serial})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(appID), 10)+"/refresh", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var result ApiResult
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}

	if result := refresh("not-a-serial"); result.Code != -1 {
		t.Fatalf("invalid serial: code = %d, want -1", result.Code)
	}
	if task.IsInstalling(appID) {
		t.Fatal("invalid serial queued the refresh")
	}

	if result := refresh("AB12cd34"); result.Code != 200 {
		t.Fatalf("valid serial: code = %d, want 200", result.Code)
	}
	for _, app := range task.GetCurrentInstallingApps() {
		if app.ID == appID {
			if app.RevokeCertificateSerial != "AB12cd34" {
				t.Fatalf("queued serial = %q, want AB12cd34", app.RevokeCertificateSerial)
			}
			return
		}
	}
	t.Fatal("refresh was not queued")
}

// A custom bundle identifier is refused before anything is queued when the
// installation cannot use it.
func TestInstallRefusesUnusableCustomIdentifier(t *testing.T) {
	server, dataDir := newTestServer(t)
	identity := model.SigningIdentity{Name: "Test", CertificateSHA256: "cert", ProfileUUID: "profile", TeamID: "ABCDE12345"}
	if err := db.Store().Create(&identity).Error; err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		fields   map[string]string
		wantCode string
	}{
		{
			name:     "apple id",
			fields:   map[string]string{"account": "user@example.com", "custom_identifier": "com.example/custom"},
			wantCode: signing.CodeCustomIdentifierInvalid,
		},
		{
			name:     "invalid identifier",
			fields:   map[string]string{"signing_mode": string(model.SigningModeExternalCertificate), "signing_identity_id": strconv.FormatUint(uint64(identity.ID), 10), "custom_identifier": "com.example/custom"},
			wantCode: signing.CodeCustomIdentifierInvalid,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			for k, v := range tt.fields {
				_ = form.WriteField(k, v)
			}
			part, err := form.CreateFormFile("file", "App.ipa")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = part.Write([]byte("ipa"))
			_ = form.Close()

			req := httptest.NewRequest(http.MethodPost, "/api/install", &body)
			req.Header.Set("Content-Type", form.FormDataContentType())
			resp, err := server.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()

			var result struct {
				Code int             `json:"code"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
			if result.Code != -1 {
				t.Fatalf("code = %d, want -1", result.Code)
			}
			var data *SigningErrorData
			if err := json.Unmarshal(result.Data, &data); err != nil {
				t.Fatal(err)
			}
			gotCode := ""
			if data != nil {
				gotCode = data.Code
			}
			if gotCode != tt.wantCode {
				t.Fatalf("signing code = %q, want %q", gotCode, tt.wantCode)
			}
			if entries, _ := os.ReadDir(filepath.Join(dataDir, "tmp")); len(entries) != 0 {
				t.Fatalf("the refused upload was kept: %v", entries)
			}
		})
	}
}

func TestInstallRejectsInvalidDeviceType(t *testing.T) {
	server, _ := newTestServer(t)

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("device_type", "iphone"); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/install", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Code != -1 {
		t.Fatalf("code = %d, want -1", result.Code)
	}
	if result.Msg != "invalid device_type: iphone; valid values are: AppleTV, iPhone, iPad" {
		t.Fatalf("msg = %q, want invalid device type and valid values", result.Msg)
	}
}

// An Apple ID install with a valid custom bundle identifier is accepted: it
// passes validation and is queued, so it is not refused as an unusable
// combination.
func TestInstallAcceptsAppleIDCustomIdentifier(t *testing.T) {
	server, _ := newTestServer(t)

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("account", "user@example.com")
	_ = form.WriteField("custom_identifier", "com.example.custom")
	part, err := form.CreateFormFile("file", "App.ipa")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("ipa"))
	_ = form.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/install", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	var data *SigningErrorData
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data != nil && data.Code == signing.CodeCustomIdentifierInvalid {
		t.Fatalf("a valid custom identifier was refused: %+v", data)
	}
}

// The custom icon upload endpoint decodes the image, normalizes it to PNG and
// returns a path inside the upload directory that /api/install accepts.
func TestCustomIconUpload(t *testing.T) {
	server, dataDir := newTestServer(t)

	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "icon.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(pngData.Bytes())
	_ = form.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/custom-icon/upload", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Path string `json:"path"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Code != 200 {
		t.Fatalf("code = %d, msg = %q, want 200", result.Code, result.Msg)
	}
	path := result.Data.Path
	if path == "" || filepath.Dir(path) != filepath.Join(dataDir, "tmp") {
		t.Fatalf("the returned icon path is not an upload: %q", path)
	}
	if _, err := service.ResolveCustomIconPath(path); err != nil {
		t.Fatalf("the uploaded icon is not accepted by the install API: %v", err)
	}
}

// A non-image upload is refused with a stable signing code and stores nothing.
func TestCustomIconUploadRejectsNonImage(t *testing.T) {
	server, dataDir := newTestServer(t)

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("file", "icon.png")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("not an image"))
	_ = form.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/custom-icon/upload", &body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	resp, err := server.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Code != -1 {
		t.Fatalf("code = %d, want -1", result.Code)
	}
	var data *SigningErrorData
	if err := json.Unmarshal(result.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data == nil || data.Code != signing.CodeCustomIconInvalid {
		t.Fatalf("signing code = %+v, want %q", data, signing.CodeCustomIconInvalid)
	}
	if entries, _ := os.ReadDir(filepath.Join(dataDir, "tmp")); len(entries) != 0 {
		t.Fatalf("the refused upload was kept: %v", entries)
	}
}

// The app icon route shows the custom icon when one is stored, and falls back
// to the IPA icon when the custom icon is missing.
func TestAppIconPrefersCustomIcon(t *testing.T) {
	server, dataDir := newTestServer(t)
	saveDir := filepath.Join(dataDir, "ipa", "1")
	original := writeFile(t, filepath.Join(saveDir, "app.png"), "original icon")
	custom := writeFile(t, filepath.Join(saveDir, "custom-icon.png"), "custom icon")

	tests := []struct {
		name       string
		customIcon string
		wantBody   string
	}{
		{name: "custom icon", customIcon: custom, wantBody: "custom icon"},
		{name: "missing custom icon falls back", customIcon: filepath.Join(saveDir, "gone.png"), wantBody: "original icon"},
		{name: "no custom icon", wantBody: "original icon"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			record := model.InstalledApp{IpaName: "Test", Icon: original, CustomIconPath: tt.customIcon}
			if err := db.Store().Create(&record).Error; err != nil {
				t.Fatal(err)
			}
			url := "/apps/" + strconv.FormatUint(uint64(record.ID), 10) + "/icon"
			resp, err := server.Test(httptest.NewRequest(http.MethodGet, url, nil))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			body, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if string(body) != tt.wantBody {
				t.Fatalf("body = %q, want %q", body, tt.wantBody)
			}
		})
	}
}

func TestTTYRouteIsNotRegistered(t *testing.T) {
	server := fiber.New()
	route(server)

	for _, r := range server.GetRoutes(true) {
		if r.Method == fiber.MethodGet && r.Path == "/ws/tty" {
			t.Fatal("deprecated TTY route is still registered")
		}
	}
}

// The certificate import reports a stable signing code when the P12 cannot be
// used, and keeps nothing on disk: the upload is decoded in process.
func TestCertificateImportRefusesUnusableP12(t *testing.T) {
	server, dataDir := newTestServer(t)

	tests := []struct {
		name     string
		file     []byte
		password string
		noFile   bool
		wantCode string
	}{
		{name: "not a PKCS#12 file", file: []byte("not a PKCS#12 file"), wantCode: signing.CodeP12Invalid},
		{name: "too large", file: bytes.Repeat([]byte{0x30}, signing.MaxP12Size+1), wantCode: signing.CodeUploadTooLarge},
		{name: "missing file", noFile: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			_ = form.WriteField("email", "user@example.com")
			_ = form.WriteField("password", tt.password)
			if !tt.noFile {
				part, err := form.CreateFormFile("file", "identity.p12")
				if err != nil {
					t.Fatal(err)
				}
				_, _ = part.Write(tt.file)
			}
			_ = form.Close()

			req := httptest.NewRequest(http.MethodPost, "/api/certificates/import", &body)
			req.Header.Set("Content-Type", form.FormDataContentType())
			resp, err := server.Test(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()

			var result struct {
				Code int             `json:"code"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
			if result.Code != -1 {
				t.Fatalf("code = %d, want -1", result.Code)
			}
			if tt.noFile {
				return
			}
			var data *SigningErrorData
			if err := json.Unmarshal(result.Data, &data); err != nil {
				t.Fatal(err)
			}
			gotCode := ""
			if data != nil {
				gotCode = data.Code
			}
			if gotCode != tt.wantCode {
				t.Fatalf("signing code = %q, want %q", gotCode, tt.wantCode)
			}
			if entries, _ := os.ReadDir(filepath.Join(dataDir, "tmp")); len(entries) != 0 {
				t.Fatalf("the refused upload was kept: %v", entries)
			}
		})
	}
}

// A request without a multipart body is refused instead of crashing the
// handler on the missing form.
func TestUploadWithoutFormIsRefused(t *testing.T) {
	server, _ := newTestServer(t)
	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/upload", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var result ApiResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("status %d, decode: %v", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || result.Code != -1 {
		t.Fatalf("upload without form = (%d, %+v), want a refused request", resp.StatusCode, result)
	}
}

func TestAutoBackupSettingIsValidatedAndSaved(t *testing.T) {
	server, _ := newTestServer(t)
	record := model.InstalledApp{
		Model:            gorm.Model{ID: 900010},
		IpaName:          "Test",
		BundleIdentifier: "com.example.autobackup",
		UDID:             "device",
		Enabled:          true,
	}
	if err := db.Store().Create(&record).Error; err != nil {
		t.Fatal(err)
	}
	url := "/api/apps/" + strconv.FormatUint(uint64(record.ID), 10) + "/auto-backup"

	post := func(body string) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := server.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var result struct {
			Code int `json:"code"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		return result.Code
	}

	if code := post(`{"mode":"interval","interval_days":0,"keep":3}`); code != -1 {
		t.Fatalf("interval without days: code = %d, want -1", code)
	}
	if code := post(`{"mode":"interval","interval_days":7,"keep":2}`); code == -1 {
		t.Fatal("a valid setting was refused")
	}

	saved, err := service.GetApp(record.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := model.AppAutoBackup{Mode: model.AutoBackupInterval, IntervalDays: 7, Keep: 2}
	if saved.AutoBackup != want {
		t.Fatalf("saved setting = %+v, want %+v", saved.AutoBackup, want)
	}
}
