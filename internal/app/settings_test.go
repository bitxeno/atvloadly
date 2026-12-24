package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveSettingsReplacesFile(t *testing.T) {
	oldSettings, oldPath := Settings, settingsPath
	t.Cleanup(func() { Settings, settingsPath = oldSettings, oldPath })

	conf := &Configuration{}
	conf.Server.DataDir = t.TempDir()
	path := filepath.Join(conf.Server.DataDir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"app":{"language":"de"}}`), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := InitSettings(conf, false); err != nil {
		t.Fatal(err)
	}
	if Settings.App.Language != "de" {
		t.Fatalf("language = %q, want de", Settings.App.Language)
	}

	Settings.Notification.Telegram.BotToken = "token"
	SaveSettings()

	if _, err := InitSettings(conf, false); err != nil {
		t.Fatal(err)
	}
	if Settings.App.Language != "de" || Settings.Notification.Telegram.BotToken != "token" {
		t.Fatalf("settings after reload = %q, %q", Settings.App.Language, Settings.Notification.Telegram.BotToken)
	}
	entries, err := os.ReadDir(conf.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("data directory = %v, want only settings.json", entries)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("settings.json mode = %o, want 600", info.Mode().Perm())
	}
}
