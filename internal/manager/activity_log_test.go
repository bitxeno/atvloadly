package manager

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/model"
)

func TestActiveInstallLogTracksOutputUntilTaskFinishes(t *testing.T) {
	install := NewInstallManager()
	RegisterActiveInstallLog(42, install)

	install.WriteLog("signing started\n")
	if got, ok := ActiveInstallLog(42); !ok || got != "signing started\n" {
		t.Fatalf("ActiveInstallLog() = (%q, %v), want current output", got, ok)
	}

	RemoveActiveInstallLog(42, install)
	if got, ok := ActiveInstallLog(42); ok || got != "" {
		t.Fatalf("ActiveInstallLog() after removal = (%q, %v), want empty and inactive", got, ok)
	}
}

func TestActiveInstallLogIgnoresZeroID(t *testing.T) {
	install := NewInstallManager()
	RegisterActiveInstallLog(0, install)
	if _, ok := ActiveInstallLog(0); ok {
		t.Fatal("new install without an app ID must not be registered under zero")
	}
}

func TestSaveLogKeepsDistinctRunsAndPreservesPreHistoryLog(t *testing.T) {
	previous := app.Config
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	t.Cleanup(func() { app.Config = previous })

	latestPath := filepath.Join(app.Config.Server.DataDir, "log", "task_7.log")
	if err := os.MkdirAll(filepath.Dir(latestPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(latestPath, []byte("old latest run\nInstallation complete!\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(latestPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	first := NewInstallManager()
	first.WriteLog("new successful output")
	first.SaveLog(7, ActivityLogEntry{AppName: "Sample", Device: "Apple TV", Status: "success"})

	entries, err := ListActivityLogs()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("history entries = %d, want legacy snapshot plus current run", len(entries))
	}
	for _, name := range []string{entries[0].RunID + ".log", entries[0].RunID + ".json"} {
		info, err := os.Stat(filepath.Join(app.Config.Server.DataDir, "log", "history", name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("archived file mode = %04o, want 0600", info.Mode().Perm())
		}
	}
	info, err := os.Stat(filepath.Join(app.Config.Server.DataDir, "log", "history"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("history directory mode = %04o, want 0700", info.Mode().Perm())
	}
	if entries[0].Status != "success" || entries[1].Status != "success" {
		t.Fatalf("history statuses = %q, %q, want both successful", entries[0].Status, entries[1].Status)
	}

	second := NewInstallManager()
	second.WriteLog("failed run output")
	second.SaveLog(7, ActivityLogEntry{AppName: "Sample", Device: "Apple TV", Status: "failed"})

	entries, err = ListActivityLogs()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("history entries after second run = %d, want 3", len(entries))
	}
	if entries[0].Status != "failed" {
		t.Fatalf("latest history status = %q, want failed", entries[0].Status)
	}
	output, err := ReadActivityLog(entries[0].RunID)
	if err != nil || output != "failed run output" {
		t.Fatalf("ReadActivityLog() = (%q, %v), want latest run output", output, err)
	}
	latest, err := os.ReadFile(latestPath)
	if err != nil || string(latest) != "failed run output" {
		t.Fatalf("latest compatibility log = (%q, %v), want latest run output", latest, err)
	}
	// The test created both 0755/0644, as earlier builds did.
	for path, want := range map[string]os.FileMode{latestPath: 0o600, filepath.Dir(latestPath): 0o700} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Fatalf("%s mode = %04o, want %04o", filepath.Base(path), info.Mode().Perm(), want)
		}
	}

}

func TestSaveLogWritesLatestWhenHistoryCannotBeWritten(t *testing.T) {
	previous := app.Config
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	t.Cleanup(func() { app.Config = previous })

	logDir := filepath.Join(app.Config.Server.DataDir, "log")
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		t.Fatal(err)
	}
	latestPath := filepath.Join(logDir, "task_7.log")
	if err := os.WriteFile(latestPath, []byte("previous log"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "history"), []byte("not a directory"), 0o600); err != nil {
		t.Fatal(err)
	}

	install := NewInstallManager()
	install.WriteLog("new output")
	install.SaveLog(7, ActivityLogEntry{AppName: "Sample", Status: "success"})

	latest, err := os.ReadFile(latestPath)
	if err != nil || string(latest) != "new output" {
		t.Fatalf("latest compatibility log = (%q, %v), want the new output even when the history fails", latest, err)
	}
}

func TestActivityDeviceLabelPrefersKnownDeviceName(t *testing.T) {
	deviceManager.devices.Store("U-LABEL", model.Device{UDID: "U-LABEL", Name: "Living Room"})
	t.Cleanup(func() { deviceManager.devices.Delete("U-LABEL") })

	if got := ActivityDeviceLabel("U-LABEL", "aa:bb:cc:dd:ee:ff"); got != "Living Room" {
		t.Fatalf("label of a known device = %q, want its name", got)
	}
	if got := ActivityDeviceLabel("U-UNKNOWN", "Apple TV"); got != "Apple TV" {
		t.Fatalf("label of an unknown device = %q, want the record's value", got)
	}
}

func TestReadActivityLogRejectsPathsAndNonRunIDs(t *testing.T) {
	previous := app.Config
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	t.Cleanup(func() { app.Config = previous })

	logDir := filepath.Join(app.Config.Server.DataDir, "log")
	if err := os.MkdirAll(filepath.Join(logDir, "history"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logDir, "task_7.log"), []byte("latest log"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, runID := range []string{"../task_7", "", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"} {
		if out, err := ReadActivityLog(runID); err == nil {
			t.Fatalf("ReadActivityLog(%q) = %q, want an error", runID, out)
		}
	}
}

func TestSaveLogKeepsNewestRunsPerApp(t *testing.T) {
	previous := app.Config
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	t.Cleanup(func() { app.Config = previous })

	for i := 0; i < maxActivityRunsPerApp+3; i++ {
		install := NewInstallManager()
		install.WriteLog(fmt.Sprintf("run %d", i))
		install.SaveLog(9, ActivityLogEntry{AppName: "Busy", Status: "failed"})
	}
	other := NewInstallManager()
	other.WriteLog("other app")
	other.SaveLog(8, ActivityLogEntry{AppName: "Quiet", Status: "success"})

	entries, err := ListActivityLogs()
	if err != nil {
		t.Fatal(err)
	}
	busy := 0
	for _, entry := range entries {
		if entry.AppID == 9 {
			busy++
		}
	}
	if busy != maxActivityRunsPerApp || len(entries) != maxActivityRunsPerApp+1 {
		t.Fatalf("entries = %d (app 9: %d), want %d runs of app 9 plus the other app", len(entries), busy, maxActivityRunsPerApp)
	}
	oldest := entries[len(entries)-1]
	if oldest.AppID == 9 {
		if out, _ := ReadActivityLog(oldest.RunID); out != "run 3" {
			t.Fatalf("oldest kept run of app 9 = %q, want run 3", out)
		}
	}
	files, err := os.ReadDir(filepath.Join(app.Config.Server.DataDir, "log", "history"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2*(maxActivityRunsPerApp+1) {
		t.Fatalf("history files = %d, want %d (a log and a metadata file per kept run)", len(files), 2*(maxActivityRunsPerApp+1))
	}
}

func TestSaveLogOfNewInstallKeepsOnlyHistory(t *testing.T) {
	previous := app.Config
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	t.Cleanup(func() { app.Config = previous })

	install := NewInstallManager()
	install.WriteLog("download failed")
	install.SaveLog(0, ActivityLogEntry{AppName: "New", Status: "failed"})

	if _, err := os.Stat(filepath.Join(app.Config.Server.DataDir, "log", "task_0.log")); !os.IsNotExist(err) {
		t.Fatalf("task_0.log stat error = %v, want no latest log for an app without a record", err)
	}
	entries, err := ListActivityLogs()
	if err != nil || len(entries) != 1 || entries[0].AppID != 0 {
		t.Fatalf("history = (%v, %v), want the failed new install", entries, err)
	}
}
