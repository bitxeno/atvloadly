package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
)

func TestRejectedTokenPreservesUpdateSettings(t *testing.T) {
	server, _ := newTestServer(t)

	previous := app.Settings
	app.Settings = &app.SettingsConfiguration{}
	t.Cleanup(func() { app.Settings = previous })

	app.Settings.Update.CheckInterval = 6
	app.Settings.Update.ReleaseNotify = true

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/settings/update",
		strings.NewReader(`{
			"check_interval": 12,
			"release_notify": false,
			"github_token": "********"
		}`),
	)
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

	if result.Code != -1 {
		t.Fatalf("invalid token was accepted: %d", result.Code)
	}

	if app.Settings.Update.CheckInterval != 6 {
		t.Errorf("rejected request changed interval: %d",
			app.Settings.Update.CheckInterval)
	}

	if !app.Settings.Update.ReleaseNotify {
		t.Error("rejected request disabled release notifications")
	}
}
