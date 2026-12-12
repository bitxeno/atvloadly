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

// fakeAppStateEngine puts a plumesign on PATH that records the arguments of
// `app state`, `app deactivate` and `app activate`, and can simulate the
// certificate-limit stop that `app activate` reports.
func fakeAppStateEngine(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "args")
	script := "#!/bin/sh\n" +
		"for a in \"$@\"; do\n" +
		"  if [ \"$a\" = '--help' ]; then\n" +
		"    echo 'Commands:'\n" +
		"    echo '  state       Show whether an installed app is deactivated'\n" +
		"    echo '  deactivate  Remove an app provisioning profiles'\n" +
		"    echo '  activate    Sign an app again'\n" +
		"    exit 0\n" +
		"  fi\n" +
		"done\n" +
		"cmd=''\n" +
		"for a in \"$@\"; do\n" +
		"  case \"$a\" in deactivate|activate|state) cmd=\"$a\";; esac\n" +
		"done\n" +
		"case \"$cmd\" in\n" +
		"  'state')\n" +
		"    printf '%s\\n' \"$@\" > " + record + ".state\n" +
		"    echo '{\"installed\":true,\"deactivated\":true}'\n" +
		"    ;;\n" +
		"  'deactivate')\n" +
		"    printf '%s\\n' \"$@\" > " + record + ".deactivate\n" +
		"    echo 'Deactivated app.example'\n" +
		"    ;;\n" +
		"  'activate')\n" +
		"    printf '%s\\n' \"$@\" > " + record + ".activate\n" +
		"    if [ \"$ATVLOADLY_TEST_CERT_LIMIT\" = 1 ]; then\n" +
		"      echo 'Error: [certificate_reset_required] the account has no free certificate slot' >&2\n" +
		"      exit 2\n" +
		"    fi\n" +
		"    echo 'SUCCESS: app.example activated'\n" +
		"    ;;\n" +
		"esac\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ATVLOADLY_TEST_CERT_LIMIT", "0")
	return record
}

func appStateTestConfig(t *testing.T) {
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

// TestDeactivateAppArgs verifies the RSD device arguments, the bundle
// identifier, and the --protect list that keeps a shared profile on other apps.
func TestDeactivateAppArgs(t *testing.T) {
	record := fakeAppStateEngine(t)
	appStateTestConfig(t)

	dev := &model.Device{UDID: "udid-1", Name: "Apple TV", IP: "192.168.1.9", Port: 5555}
	if err := DeactivateApp(context.Background(), dev, "com.example.app", []string{"com.example.other", "", "com.example.app"}); err != nil {
		t.Fatalf("DeactivateApp: %v", err)
	}

	args := readLines(t, record+".deactivate")
	want := []string{
		"app", "deactivate",
		"--ip", "192.168.1.9", "--port", "5555", "--udid", "udid-1",
		"--bundle-identifier", "com.example.app",
		"--protect", "com.example.other",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("deactivate args = %q, want %q", args, want)
	}
}

// TestActivateAppArgs verifies the package path and account are passed and the
// revoke serial is attached when given.
func TestActivateAppArgs(t *testing.T) {
	record := fakeAppStateEngine(t)
	appStateTestConfig(t)

	dev := &model.Device{UDID: "udid-1", Name: "Apple TV", IP: "192.168.1.9", Port: 5555}
	var out strings.Builder
	if err := ActivateApp(context.Background(), dev, "com.example.app", "/tmp/app.ipa", "user@example.com", "SERIAL1", &out); err != nil {
		t.Fatalf("ActivateApp: %v", err)
	}

	args := readLines(t, record+".activate")
	want := []string{
		"app", "activate",
		"--ip", "192.168.1.9", "--port", "5555", "--udid", "udid-1",
		"--bundle-identifier", "com.example.app",
		"--package", "/tmp/app.ipa", "-u", "user@example.com",
		"--revoke-certificate", "SERIAL1",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("activate args = %q, want %q", args, want)
	}
	if !strings.Contains(out.String(), "activated") {
		t.Fatalf("activate output = %q, want it streamed to the writer", out.String())
	}
}

// TestAppStateNoRSDPort verifies a device without an IP or tunnel port reports
// a clear error instead of running the engine.
func TestAppStateNoRSDPort(t *testing.T) {
	fakeAppStateEngine(t)
	appStateTestConfig(t)

	dev := &model.Device{UDID: "udid-1", Name: "Apple TV"}
	if _, err := GetAppState(context.Background(), dev, "com.example.app"); err == nil {
		t.Fatal("GetAppState without IP/port: want error, got nil")
	}
}

// TestGetAppStateArgs verifies the subcommand comes first and the device
// options follow it, matching how `plumesign app state` parses its arguments.
func TestGetAppStateArgs(t *testing.T) {
	record := fakeAppStateEngine(t)
	appStateTestConfig(t)

	dev := &model.Device{UDID: "udid-1", Name: "Apple TV", IP: "192.168.1.9", Port: 5555}
	state, err := GetAppState(context.Background(), dev, "com.example.app")
	if err != nil {
		t.Fatalf("GetAppState: %v", err)
	}
	if !state.Deactivated {
		t.Fatal("state.Deactivated = false, want true")
	}

	args := readLines(t, record+".state")
	want := []string{
		"app", "state",
		"--ip", "192.168.1.9", "--port", "5555", "--udid", "udid-1",
		"--bundle-identifier", "com.example.app", "--json",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("state args = %q, want %q", args, want)
	}
}

// TestRunActivateClassifiesCertificateLimit verifies the streamed output of a
// certificate-limit stop is recognized, so the caller can offer a one-shot
// revocation like a refresh does.
func TestRunActivateClassifiesCertificateLimit(t *testing.T) {
	fakeAppStateEngine(t)
	appStateTestConfig(t)
	t.Setenv("ATVLOADLY_TEST_CERT_LIMIT", "1")

	dev := &model.Device{UDID: "udid-1", Name: "Apple TV", IP: "192.168.1.9", Port: 5555}
	mgr := NewInstallManager()
	defer mgr.Close()
	if err := mgr.RunActivate(context.Background(), dev, "com.example.app", "/tmp/app.ipa", "user@example.com", ""); err == nil {
		t.Fatal("RunActivate at certificate limit: want error, got nil")
	}
	if !mgr.NeedsCertificateReset() {
		t.Fatalf("NeedsCertificateReset = false, log = %q", mgr.OutputLog())
	}
}
