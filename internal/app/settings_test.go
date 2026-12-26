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

func TestWriteSettingsKeepsSymlink(t *testing.T) {
	target := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "settings.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}
	if err := writeSettings(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatalf("link = %q, %v; want %q", got, err, target)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "new" {
		t.Fatalf("linked file = %q, %v; want new", got, err)
	}
}
