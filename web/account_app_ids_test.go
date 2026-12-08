package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/model"
)

// The route lists the App IDs the engine reports for the account and
// attributes them to the apps installed with it. The engine logs on standard
// error, which must not break the JSON it prints on standard output.
func TestAccountAppIDsRouteAttributesEngineList(t *testing.T) {
	engineDir := t.TempDir()
	script := "#!/bin/sh\n" +
		"echo 'INFO Using account user@example.com' >&2\n" +
		"cat <<'EOF'\n" +
		`{"team_id":"TEAM123456","max_quantity":10,"available_quantity":7,"app_ids":[` +
		`{"id":"A1","identifier":"com.example.tv.TEAM123456","name":"TV","platform":"ios","wildcard":false,"expiration_date":"2026-12-15T10:00:00Z"},` +
		`{"id":"A2","identifier":"com.example.tv.TEAM123456.TopShelf","name":"TopShelf","platform":"ios","wildcard":false,"expiration_date":"2026-12-15T10:00:00Z"},` +
		`{"id":"A3","identifier":"org.other.TEAM123456","name":"Other","platform":"ios","wildcard":false,"expiration_date":null}]}` + "\n" +
		"EOF\n"
	if err := os.WriteFile(filepath.Join(engineDir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", engineDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	previous := app.Settings
	app.Settings = &app.SettingsConfiguration{}
	t.Cleanup(func() { app.Settings = previous })

	server, _ := newTestServer(t)
	installed := model.InstalledApp{IpaName: "TV App", Account: "user@example.com", BundleIdentifier: "com.example.tv", Device: "Living Room"}
	if err := db.Store().Create(&installed).Error; err != nil {
		t.Fatal(err)
	}

	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/accounts/appids?email=user@example.com", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Code int                 `json:"code"`
		Data model.AccountAppIDs `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	if result.Code != 200 {
		t.Fatalf("code = %d, body %q", result.Code, body)
	}
	data := result.Data
	if data.AvailableQuantity == nil || *data.AvailableQuantity != 7 || data.MaxQuantity == nil || *data.MaxQuantity != 10 {
		t.Errorf("budget = %v / %v, want 7 of 10", data.AvailableQuantity, data.MaxQuantity)
	}
	if len(data.AppIDs) != 3 {
		t.Fatalf("got %d App IDs, want 3: %+v", len(data.AppIDs), data.AppIDs)
	}
	for i, want := range []int{1, 1, 0} {
		if got := len(data.AppIDs[i].InstalledAppIDs); got != want {
			t.Errorf("%s owners = %v, want %d", data.AppIDs[i].Identifier, data.AppIDs[i].InstalledAppIDs, want)
		}
	}
	if len(data.Apps) != 1 || data.Apps[0].InstalledAppID != installed.ID || data.Apps[0].Count != 2 {
		t.Errorf("Apps = %+v, want TV App using 2 App IDs", data.Apps)
	}
}

func TestAccountAppIDsRouteRequiresEmail(t *testing.T) {
	server, _ := newTestServer(t)
	resp, err := server.Test(httptest.NewRequest(http.MethodGet, "/api/accounts/appids", nil))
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
	if result.Code == 200 {
		t.Fatal("the route accepted a request without an email")
	}
}
