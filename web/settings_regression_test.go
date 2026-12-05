package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
)

func TestRejectedSchedulePreservesSettings(t *testing.T) {
	server, _ := newTestServer(t)

	previous := app.Settings
	app.Settings = &app.SettingsConfiguration{}
	t.Cleanup(func() { app.Settings = previous })

	app.Settings.Task.Enabled = true
	app.Settings.Task.CrodTime = "0,30 3-6 * * *"

	before := app.Settings.Task

	payload := app.SettingsConfiguration{}
	payload.Task = before
	payload.Task.CrodTime = "invalid cron expression"
	payload.Task.Enabled = false

	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/settings/task",
		strings.NewReader(string(body)),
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
		t.Fatalf("invalid schedule was accepted: %d", result.Code)
	}

	if app.Settings.Task.CrodTime != before.CrodTime {
		t.Errorf("rejected request changed cron schedule: %q",
			app.Settings.Task.CrodTime)
	}

	if app.Settings.Task.Enabled != before.Enabled {
		t.Error("rejected request changed enabled state")
	}
}
