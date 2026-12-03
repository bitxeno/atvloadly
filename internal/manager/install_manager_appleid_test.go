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

// fakeAppleIDEngine puts a plumesign on PATH that records the arguments of the
// sign command it is given and reports a successful installation. The AFC
// check records its arguments and can simulate a connection failure.
func fakeAppleIDEngine(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "args")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = sign ] || [ \"$1\" = sign-rsd ]; then\n" +
		"  printf '%s\\n' \"$@\" > " + record + "\n" +
		"  echo 'Installation Succeeded'\n" +
		"  echo 'Installation complete!'\n" +
		"elif [ \"$1\" = check ]; then\n" +
		"  printf '%s\\n' \"$@\" > " + record + ".afc\n" +
		"  if [ \"$ATVLOADLY_TEST_AFC_FAIL\" = 1 ] || { [ -n \"$ATVLOADLY_TEST_AFC_BAD_IP\" ] && [ \"$4\" = \"$ATVLOADLY_TEST_AFC_BAD_IP\" ]; }; then\n" +
		"    echo 'Error: network is unreachable (os error 101)' >&2\n" +
		"    exit 1\n" +
		"  fi\n" +
		"  echo 'SUCCESS'\n" +
		"fi\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ATVLOADLY_TEST_AFC_FAIL", "0")
	t.Setenv("ATVLOADLY_TEST_AFC_BAD_IP", "")
	return record
}

// setupAppleIDInstall prepares the configuration and the device registry an
// Apple ID installation reads.
func setupAppleIDInstall(t *testing.T, udid string) {
	t.Helper()
	previousConfig, previousSettings := app.Config, app.Settings
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	app.Settings = &app.SettingsConfiguration{}
	t.Cleanup(func() { app.Config, app.Settings = previousConfig, previousSettings })

	deviceManager.devices.Store(udid, model.Device{UDID: udid, Name: "Apple TV", DeviceClass: "AppleTV"})
	t.Cleanup(func() { deviceManager.devices.Delete(udid) })
}

// An Apple ID installation passes the custom bundle identifier to the engine,
// and a refresh passes it again: the stored IPA still carries the bundle
// identifier of the original package, so without it the app would be refreshed
// under another App ID.
func TestStartAppleIDPassesCustomIdentifier(t *testing.T) {
	const udid = "TEST-DEVICE-UDID"
	for _, tt := range []struct {
		name        string
		refresh     bool
		custom      string
		wantFlag    string
		wantRefresh bool
	}{
		{name: "install with custom identifier", custom: "app.custom", wantFlag: "--custom-identifier=app.custom"},
		{name: "refresh with custom identifier", custom: "app.custom", refresh: true, wantFlag: "--custom-identifier=app.custom", wantRefresh: true},
		{name: "install without custom identifier"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			record := fakeAppleIDEngine(t)
			setupAppleIDInstall(t, udid)

			mgr := NewInstallManager()
			defer mgr.Close()

			err := mgr.Start(context.Background(), InstallOptions{
				UDID:             udid,
				Account:          "user@example.com",
				IpaPath:          "app.ipa",
				CustomIdentifier: tt.custom,
				RefreshMode:      tt.refresh,
			})
			if err != nil {
				t.Fatalf("install failed: %v", err)
			}

			data, err := os.ReadFile(record)
			if err != nil {
				t.Fatalf("the signing engine was not run: %v", err)
			}
			args := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
			joined := strings.Join(args, " ")

			if tt.wantFlag == "" {
				if strings.Contains(joined, "--custom-identifier") {
					t.Fatalf("no custom identifier was requested but the engine got %q", joined)
				}
			} else if !containsArg(args, tt.wantFlag) {
				t.Fatalf("engine args %q do not contain %q", joined, tt.wantFlag)
			}
			if gotRefresh := containsArg(args, "--refresh"); gotRefresh != tt.wantRefresh {
				t.Fatalf("--refresh present = %v, want %v (%q)", gotRefresh, tt.wantRefresh, joined)
			}
		})
	}
}

// A stored custom icon is passed to the engine on every Apple ID install,
// including a refresh: the stored IPA still carries its original icons, so
// without the flag the app would be refreshed with those instead.
func TestStartAppleIDPassesCustomIcon(t *testing.T) {
	const udid = "TEST-DEVICE-UDID"
	for _, tt := range []struct {
		name    string
		refresh bool
		icon    string
	}{
		{name: "install with custom icon", icon: "/data/ipa/1/custom-icon.png"},
		{name: "refresh with custom icon", icon: "/data/ipa/1/custom-icon.png", refresh: true},
		{name: "install without custom icon"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			record := fakeAppleIDEngine(t)
			setupAppleIDInstall(t, udid)

			mgr := NewInstallManager()
			defer mgr.Close()

			if err := mgr.Start(context.Background(), InstallOptions{
				UDID:           udid,
				Account:        "user@example.com",
				IpaPath:        "app.ipa",
				CustomIconPath: tt.icon,
				RefreshMode:    tt.refresh,
			}); err != nil {
				t.Fatalf("install failed: %v", err)
			}

			data, err := os.ReadFile(record)
			if err != nil {
				t.Fatalf("the signing engine was not run: %v", err)
			}
			args := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
			joined := strings.Join(args, " ")

			if tt.icon == "" {
				if strings.Contains(joined, "--custom-icon") {
					t.Fatalf("no custom icon was requested but the engine got %q", joined)
				}
			} else if !containsArg(args, "--custom-icon="+tt.icon) {
				t.Fatalf("engine args %q do not contain the custom icon", joined)
			}
			if gotRefresh := containsArg(args, "--refresh"); gotRefresh != tt.refresh {
				t.Fatalf("--refresh present = %v, want %v (%q)", gotRefresh, tt.refresh, joined)
			}
		})
	}
}

func containsArg(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func TestStartAppleIDChecksSigningEndpoint(t *testing.T) {
	const udid = "TEST-ENDPOINT-UDID"
	for _, tt := range []struct {
		name      string
		ip        string
		port      uint16
		wantCheck []string
		wantSign  string
		staleIP   string
	}{
		{
			name:      "remote refresh",
			staleIP:   "192.0.2.99",
			ip:        "192.0.2.10",
			port:      49152,
			wantCheck: []string{"check", "afc", "--ip", "192.0.2.10", "--port", "49152", "--udid", udid},
			wantSign:  "sign-rsd",
		},
		{
			name:      "remote port changed",
			ip:        "192.0.2.10",
			port:      49152,
			wantCheck: []string{"check", "afc", "--ip", "192.0.2.10", "--port", "49152", "--udid", udid},
			wantSign:  "sign-rsd",
			staleIP:   "192.0.2.10",
		},
		{
			name:      "lockdown refresh",
			staleIP:   "192.0.2.99",
			ip:        "192.0.2.10",
			wantCheck: []string{"check", "afc", "--udid", udid},
			wantSign:  "sign",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			record := fakeAppleIDEngine(t)
			setupAppleIDInstall(t, udid)

			t.Setenv("ATVLOADLY_TEST_AFC_BAD_IP", "192.0.2.99")

			// Discovery may change after the caller selected its endpoint.
			// Neither AFC nor signing should silently switch to this entry.
			deviceManager.devices.Store(udid, model.Device{
				UDID:       udid,
				Name:       "Apple TV",
				IP:         tt.staleIP,
				Port:       50000,
				Connection: model.DeviceConnectionRemote,
			})

			mgr := NewInstallManager()
			defer mgr.Close()
			if err := mgr.Start(context.Background(), InstallOptions{
				UDID:        udid,
				IP:          tt.ip,
				Port:        tt.port,
				Account:     "user@example.com",
				IpaPath:     "app.ipa",
				RefreshMode: true,
			}); err != nil {
				t.Fatalf("refresh failed: %v", err)
			}

			data, err := os.ReadFile(record + ".afc")
			if err != nil {
				t.Fatal(err)
			}
			checkArgs := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
			if !reflect.DeepEqual(checkArgs, tt.wantCheck) {
				t.Fatalf("AFC arguments = %q, want %q", checkArgs, tt.wantCheck)
			}
			data, err = os.ReadFile(record)
			if err != nil {
				t.Fatal(err)
			}
			signArgs := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
			if len(signArgs) == 0 || signArgs[0] != tt.wantSign {
				t.Fatalf("signing arguments = %q, want command %q", signArgs, tt.wantSign)
			}
			if tt.port != 0 {
				// The engine's endpoint flags must be the same as the AFC check.
				if !strings.Contains(strings.Join(signArgs, " "), strings.Join(tt.wantCheck[2:], " ")) {
					t.Fatalf("signing arguments %q do not match AFC endpoint %q", signArgs, tt.wantCheck)
				}
			} else if containsArg(signArgs, "--ip") || containsArg(signArgs, "--port") {
				t.Fatalf("lockdown signing unexpectedly used remote flags: %q", signArgs)
			}
			if !containsArg(signArgs, "--refresh") {
				t.Fatalf("refresh flag is missing: %q", signArgs)
			}
		})
	}
}

func TestStartAppleIDDoesNotSignAfterAfcFailure(t *testing.T) {
	const udid = "TEST-FAILED-AFC-UDID"
	record := fakeAppleIDEngine(t)
	setupAppleIDInstall(t, udid)
	t.Setenv("ATVLOADLY_TEST_AFC_FAIL", "1")

	mgr := NewInstallManager()
	defer mgr.Close()
	err := mgr.Start(context.Background(), InstallOptions{
		UDID:        udid,
		IP:          "192.0.2.10",
		Port:        49152,
		Account:     "user@example.com",
		IpaPath:     "app.ipa",
		RefreshMode: true,
	})
	if err == nil || !strings.Contains(err.Error(), "afc service not available: error: network is unreachable (os error 101)") {
		t.Fatalf("unexpected AFC failure: %v", err)
	}
	if _, err := os.Stat(record); !os.IsNotExist(err) {
		t.Fatalf("signing engine must not run after failed AFC check: %v", err)
	}
}
