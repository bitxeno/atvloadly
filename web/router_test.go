package web

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/db"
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
	if err := store.AutoMigrate(&model.InstalledApp{}, &model.SigningIdentity{}); err != nil {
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

// Deleting an app while it is queued for refresh/reinstall would remove its
// stored IPA directory out from under the worker. Refuse the delete until the
// operation has finished, matching the source-edit guards.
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

// The capabilities route reports whether the engine can deactivate/activate.
func TestAppCapabilitiesRoute(t *testing.T) {
	server, _ := newTestServer(t)

	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/apps/capabilities", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		Code int `json:"code"`
		Data struct {
			Deactivate bool `json:"deactivate"`
			Activate   bool `json:"activate"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result.Code != 200 {
		t.Fatalf("code = %d, want 200", result.Code)
	}
}

// Deactivating an app that is currently installing is refused, so a row cannot
// change state under a running install.
func TestDeactivateRefusesInstallingApp(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900101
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

	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(record.ID), 10)+"/deactivate", nil))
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

// An external-certificate app cannot be deactivated: the endpoint refuses it.
func TestDeactivateRefusesExternalApp(t *testing.T) {
	server, dataDir := newTestServer(t)
	const appID uint = 900102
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

	resp, err := server.Test(httptest.NewRequest(http.MethodPost, "/api/apps/"+strconv.FormatUint(uint64(record.ID), 10)+"/deactivate", nil))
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
