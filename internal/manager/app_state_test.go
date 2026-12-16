package manager

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/model"
)

// fakeAppSwapEngine puts a plumesign on PATH that records the arguments of
// `app backup`, `app uninstall` and `app restore`.
func fakeAppSwapEngine(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "args")
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do\n" +
		"  if [ \"$a\" = '--help' ]; then\n" +
		"    echo 'Commands:'\n" +
		"    echo '  uninstall   Uninstall an app from the device'\n" +
		"    echo '  backup      Back up an installed app data container'\n" +
		"    echo '  restore     Restore a previously saved data container'\n" +
		"    exit 0\n" +
		"  fi\n" +
		"done\n" +
		"cmd=''\n" +
		"for a in \"$@\"; do\n" +
		"  case \"$a\" in backup|uninstall|restore) cmd=\"$a\";; esac\n" +
		"done\n" +
		"case \"$cmd\" in\n" +
		"  'backup')\n" +
		"    printf '%s\\n' \"$@\" > " + record + ".backup\n" +
		"    if [ \"$ATVLOADLY_TEST_BACKUP_FAIL\" = 1 ]; then\n" +
		"      echo 'Error: house_arrest cannot read the container' >&2\n" +
		"      exit 2\n" +
		"    fi\n" +
		"    echo 'PLUMESIGN_PROGRESS {\"phase\":\"backup\",\"stage\":\"scan\",\"total_files\":2,\"total_bytes\":15}'\n" +
		"    echo 'PLUMESIGN_PROGRESS {\"phase\":\"backup\",\"stage\":\"copy\",\"done_files\":1,\"total_files\":2,\"done_bytes\":5,\"total_bytes\":15,\"path\":\"a.txt\"}'\n" +
		"    echo 'PLUMESIGN_PROGRESS {\"phase\":\"backup\",\"stage\":\"done\",\"done_files\":2,\"total_files\":2,\"done_bytes\":15,\"total_bytes\":15}'\n" +
		"    echo 'Backed up app.example'\n" +
		"    ;;\n" +
		"  'uninstall')\n" +
		"    printf '%s\\n' \"$@\" > " + record + ".uninstall\n" +
		"    echo 'Uninstalled app.example'\n" +
		"    ;;\n" +
		"  'restore')\n" +
		"    printf '%s\\n' \"$@\" > " + record + ".restore\n" +
		"    echo 'PLUMESIGN_PROGRESS {\"phase\":\"restore\",\"stage\":\"copy\",\"done_files\":2,\"total_files\":2,\"done_bytes\":15,\"total_bytes\":15}'\n" +
		"    echo 'Restored app.example'\n" +
		"    ;;\n" +
		"esac\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ATVLOADLY_TEST_BACKUP_FAIL", "0")
	return record
}

func appSwapTestConfig(t *testing.T) {
	t.Helper()
	previousConfig, previousSettings := app.Config, app.Settings
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	app.Settings = &app.SettingsConfiguration{}
	t.Cleanup(func() { app.Config, app.Settings = previousConfig, previousSettings })
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

// TestAppBackupDir verifies the backup lives beside the saved IPA.
func TestAppBackupDir(t *testing.T) {
	ipaPath := filepath.Join("data", "ipa", "12", "app.ipa")
	want := filepath.Join("data", "ipa", "12", "backup")
	if got := AppBackupDir(ipaPath); got != want {
		t.Fatalf("AppBackupDir(%q) = %q, want %q", ipaPath, got, want)
	}
}

// TestBackupAppArgs verifies the RSD device arguments, the backup directory
// beside the saved IPA, and --force, so a previous backup is refreshed.
func TestBackupAppArgs(t *testing.T) {
	record := fakeAppSwapEngine(t)
	appSwapTestConfig(t)
	backupDir := filepath.Join(t.TempDir(), "backup")

	dev := &model.Device{UDID: "udid-1", Name: "Apple TV", IP: "192.168.1.9", Port: 5555}
	if err := BackupApp(context.Background(), dev, "com.example.app", backupDir, nil); err != nil {
		t.Fatalf("BackupApp: %v", err)
	}

	args := readLines(t, record+".backup")
	base := []string{
		"app", "backup",
		"--ip", "192.168.1.9", "--port", "5555", "--udid", "udid-1",
		"--bundle-identifier", "com.example.app", "--output", backupDir, "--force",
	}
	want := append(append([]string{}, base...), backupExcludeArgs()...)
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("backup args = %q, want %q", args, want)
	}
}

// TestDefaultBackupExcludesCoverCommonCaches verifies the default blacklist
// targets the common image-loading library caches without excluding the
// whole Library/Caches directory (apps may keep their database there).
func TestDefaultBackupExcludesCoverCommonCaches(t *testing.T) {
	joined := strings.Join(defaultBackupExcludes, "\n")
	for _, pattern := range []string{
		"Library/Caches/**/com.onevcat.Kingfisher.ImageCache.*",
		"Library/Caches/**/com.hackemist.SDWebImageCache.*",
		"Library/Caches/**/com.github.kean.Nuke.*",
		// WebKit's stores and the cache of a bundled web app are rebuilt from
		// the network.
		"Library/WebKit",
		"Documents/WebApplet",
		"Library/SplashBoard",
	} {
		if !strings.Contains(joined, pattern) {
			t.Errorf("default backup excludes missing %q", pattern)
		}
	}
	for _, pattern := range defaultBackupExcludes {
		if pattern == "Library/Caches" || pattern == "Library/Caches/*" || pattern == "Library/Caches/**" {
			t.Fatalf("default backup excludes must not exclude all of Library/Caches: %q", pattern)
		}
	}
	if got, want := len(backupExcludeArgs()), len(defaultBackupExcludes)*2; got != want {
		t.Fatalf("backupExcludeArgs() = %d args, want %d", got, want)
	}
}

// TestBackupAppReportsProgress verifies the PLUMESIGN_PROGRESS lines are
// parsed into events for the caller.
func TestBackupAppReportsProgress(t *testing.T) {
	fakeAppSwapEngine(t)
	appSwapTestConfig(t)

	var events []AppProgress
	dev := &model.Device{UDID: "udid-1", Name: "Apple TV", IP: "192.168.1.9", Port: 5555}
	if err := BackupApp(context.Background(), dev, "com.example.app", filepath.Join(t.TempDir(), "backup"), func(p AppProgress) {
		events = append(events, p)
	}); err != nil {
		t.Fatalf("BackupApp: %v", err)
	}

	if len(events) != 3 {
		t.Fatalf("got %d progress events, want 3: %+v", len(events), events)
	}
	if events[0].Stage != "scan" || events[0].TotalFiles != 2 || events[0].TotalBytes != 15 {
		t.Fatalf("scan event = %+v", events[0])
	}
	if events[1].Stage != "copy" || events[1].Percent() != 33 || events[1].Path != "a.txt" {
		t.Fatalf("copy event = %+v", events[1])
	}
	if events[2].Stage != "done" || events[2].Percent() != 100 {
		t.Fatalf("done event = %+v", events[2])
	}
}

// TestRestoreAppArgs verifies the backup directory beside the saved IPA is
// read and --clean is passed so the container ends up exactly as backed up.
func TestRestoreAppArgs(t *testing.T) {
	record := fakeAppSwapEngine(t)
	appSwapTestConfig(t)
	backupDir := filepath.Join(t.TempDir(), "backup")

	dev := &model.Device{UDID: "udid-1", Name: "Apple TV", IP: "192.168.1.9", Port: 5555}
	if err := RestoreApp(context.Background(), dev, "com.example.app", backupDir, nil); err != nil {
		t.Fatalf("RestoreApp: %v", err)
	}

	args := readLines(t, record+".restore")
	want := []string{
		"app", "restore",
		"--ip", "192.168.1.9", "--port", "5555", "--udid", "udid-1",
		"--bundle-identifier", "com.example.app", "--input", backupDir, "--clean",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("restore args = %q, want %q", args, want)
	}
}

// TestAppSwapNoRSDPort verifies a device without an IP or tunnel port reports
// a clear error instead of running the engine.
func TestAppSwapNoRSDPort(t *testing.T) {
	fakeAppSwapEngine(t)
	appSwapTestConfig(t)

	dev := &model.Device{UDID: "udid-1", Name: "Apple TV"}
	if err := BackupApp(context.Background(), dev, "com.example.app", filepath.Join(t.TempDir(), "backup"), nil); err == nil {
		t.Fatal("BackupApp without IP/port: want error, got nil")
	}
}
