package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	conf "github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/manager"
	"github.com/bitxeno/atvloadly/internal/model"
)

// fakeEngine puts a plumesign on PATH whose sign command succeeds and prints
// the engine's success marker.
func fakeEngine(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"  sign|sign-rsd) echo 'engine output of this run'; echo 'Installation complete!' ;;\n" +
		"  check) echo 'SUCCESS' ;;\n" +
		"esac\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func newestActivityLog(t *testing.T) (manager.ActivityLogEntry, string) {
	t.Helper()
	entries, err := manager.ListActivityLogs()
	if err != nil || len(entries) == 0 {
		t.Fatalf("ListActivityLogs() = (%d entries, %v), want at least one", len(entries), err)
	}
	output, err := manager.ReadActivityLog(entries[0].RunID)
	if err != nil {
		t.Fatal(err)
	}
	return entries[0], output
}

// Runs on one install page socket share an install manager: each saved run
// must hold its own output, and a successful install must remove its uploads.
func TestInteractiveInstallSavesItsOwnLogAndCleansUploads(t *testing.T) {
	dataDir := setTestDataDir(t)
	previousSettings := conf.Settings
	conf.Settings = &conf.SettingsConfiguration{}
	t.Cleanup(func() { conf.Settings = previousSettings })
	if err := db.Open(db.Config{Path: t.TempDir(), FileName: "test.db"}).AutoMigrate(&model.InstalledApp{}, &model.SavedSource{}, &model.AccountProfile{}, &model.AppBackup{}); err != nil {
		t.Fatal(err)
	}
	fakeEngine(t)

	dev := &model.Device{UDID: "U1", Name: "Apple TV", DeviceClass: string(model.DeviceClassAppleTV)}
	mgr := manager.NewWebsocketManager(nil)
	defer mgr.Cancel()
	installMgr := manager.NewInteractiveInstallManager()
	defer installMgr.Close()
	unreachable := model.InstalledApp{IpaName: "Broken", IpaPath: "http://127.0.0.1:1/app.ipa", UDID: "U1", Account: "user@example.com"}

	// A failure before the engine starts keeps its error in the saved log.
	runInstallMessage(mgr, installMgr, unreachable, dev)
	entry, output := newestActivityLog(t)
	if entry.Status != "failed" || !strings.Contains(output, "failed to download IPA") {
		t.Fatalf("early failure saved as (%q, %q), want failed with its error", entry.Status, output)
	}

	ipaPath := writeTestFile(t, filepath.Join(dataDir, "tmp", "app_1.ipa"))
	iconPath := writeTestFile(t, filepath.Join(dataDir, "tmp", "icon_1.png"))
	customIcon := writeTestFile(t, filepath.Join(dataDir, "tmp", "custom_1.png"))
	good := model.InstalledApp{IpaName: "Sample", IpaPath: ipaPath, Icon: iconPath, CustomIconPath: customIcon,
		UDID: "U1", Account: "user@example.com", BundleIdentifier: "com.example.app", Version: "1.0"}
	runInstallMessage(mgr, installMgr, good, dev)
	entry, output = newestActivityLog(t)
	if entry.Status != "success" || entry.AppID == 0 || !strings.Contains(output, "engine output of this run") {
		t.Fatalf("successful install saved as (%q, app %d, %q), want success with the engine output", entry.Status, entry.AppID, output)
	}
	for _, upload := range []string{ipaPath, iconPath, customIcon} {
		if _, err := os.Stat(upload); err == nil {
			t.Errorf("upload %s still in tmp after a successful install", filepath.Base(upload))
		}
	}

	// A later failure on the same socket must not save the previous output.
	runInstallMessage(mgr, installMgr, unreachable, dev)
	_, output = newestActivityLog(t)
	if strings.Contains(output, "engine output of this run") {
		t.Fatalf("failed run saved the previous run's output: %q", output)
	}
}
