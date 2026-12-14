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
		"    echo 'Backed up app.example'\n" +
		"    ;;\n" +
		"  'uninstall')\n" +
		"    printf '%s\\n' \"$@\" > " + record + ".uninstall\n" +
		"    echo 'Uninstalled app.example'\n" +
		"    ;;\n" +
		"  'restore')\n" +
		"    printf '%s\\n' \"$@\" > " + record + ".restore\n" +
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
	if err := BackupApp(context.Background(), dev, "com.example.app", backupDir); err != nil {
		t.Fatalf("BackupApp: %v", err)
	}

	args := readLines(t, record+".backup")
	want := []string{
		"app", "backup",
		"--ip", "192.168.1.9", "--port", "5555", "--udid", "udid-1",
		"--bundle-identifier", "com.example.app", "--output", backupDir, "--force",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("backup args = %q, want %q", args, want)
	}
}

// TestUninstallAppArgs verifies the subcommand comes first and the device
// options follow it, matching how `plumesign app uninstall` parses arguments.
func TestUninstallAppArgs(t *testing.T) {
	record := fakeAppSwapEngine(t)
	appSwapTestConfig(t)

	dev := &model.Device{UDID: "udid-1", Name: "Apple TV", IP: "192.168.1.9", Port: 5555}
	if err := UninstallApp(context.Background(), dev, "com.example.app"); err != nil {
		t.Fatalf("UninstallApp: %v", err)
	}

	args := readLines(t, record+".uninstall")
	want := []string{
		"app", "uninstall",
		"--ip", "192.168.1.9", "--port", "5555", "--udid", "udid-1",
		"--bundle-identifier", "com.example.app",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("uninstall args = %q, want %q", args, want)
	}
}

// TestRestoreAppArgs verifies the backup directory beside the saved IPA is
// read and --clean is passed so the container ends up exactly as backed up.
func TestRestoreAppArgs(t *testing.T) {
	record := fakeAppSwapEngine(t)
	appSwapTestConfig(t)
	backupDir := filepath.Join(t.TempDir(), "backup")

	dev := &model.Device{UDID: "udid-1", Name: "Apple TV", IP: "192.168.1.9", Port: 5555}
	if err := RestoreApp(context.Background(), dev, "com.example.app", backupDir); err != nil {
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
	if err := BackupApp(context.Background(), dev, "com.example.app", filepath.Join(t.TempDir(), "backup")); err == nil {
		t.Fatal("BackupApp without IP/port: want error, got nil")
	}
}
