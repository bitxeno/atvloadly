package manager

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNeedsAnisetteReset(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   bool
	}{
		{
			name:   "engine rejection keeps the server code",
			output: "Error: Anisette error: Anisette server rejected the stored anisette data. Please reset anisette data and log in again: not provisioned for this server (-45061); reprovision required",
			want:   true,
		},
		{
			// The engine's wording may change; the server code is what counts.
			name:   "changed wording still carries the server code",
			output: "Error: Anisette error: anisette state no longer accepted: adi_pb is not modern-profile state (-45061)",
			want:   true,
		},
		{
			name:   "bare server code",
			output: "GetHeadersError: -45061\n",
			want:   true,
		},
		{
			name:   "longer negative code is a different error",
			output: "Error: Anisette error: Anisette server rejected the stored anisette data. Please reset anisette data and log in again: upstream code -450610",
			want:   false,
		},
		{
			name:   "code with a leading digit is a different error",
			output: "Error: Anisette error: upstream code 1-45061",
			want:   false,
		},
		{
			name:   "positive code is not the rejection",
			output: "Error: Anisette error: upstream code 45061",
			want:   false,
		},
		{
			name:   "identity rejected by Apple",
			output: "Error: Anisette error: Anisette identity rejected by Apple: -80045",
			want:   false,
		},
		{
			name:   "provisioning failed",
			output: "Error: Anisette error: Anisette provisioning failed: timed out",
			want:   false,
		},
		{
			name:   "device mux error",
			output: "Error: AFC_E_MUX_ERROR",
			want:   false,
		},
		{
			name:   "empty output",
			output: "",
			want:   false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mgr := NewInstallManager()
			defer mgr.Close()
			mgr.WriteLog(tt.output)
			if got := mgr.NeedsAnisetteReset(); got != tt.want {
				t.Fatalf("NeedsAnisetteReset() = %v, want %v", got, tt.want)
			}
		})
	}
}

// The anisette server rejected the stored Anisette data: only resetting it and
// logging in again fixes that. The device connection is fine, so TryStart must
// not restart usbmuxd or retry the installation.
func TestTryStartDoesNotRetryWhenAnisetteDataRejected(t *testing.T) {
	const udid = "TEST-ANISETTE-UDID"
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = check ]; then echo SUCCESS; exit 0; fi\n" +
		"echo \"$1\" >> '" + calls + "'\n" +
		"echo 'Error: Anisette error: anisette state no longer accepted: not provisioned for this server (-45061)' >&2\n" +
		"exit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	setupAppleIDInstall(t, udid)

	// Without a usbmuxd service a retry would sleep and run the engine again.
	// Keep the wait short so a regression fails fast instead of hanging.
	previousUsbmuxd := usbmuxdManager
	usbmuxdManager = &UsbmuxdManager{isSupport: false}
	t.Cleanup(func() { usbmuxdManager = previousUsbmuxd })
	previousWait := installRetryWait
	installRetryWait = 100 * time.Millisecond
	t.Cleanup(func() { installRetryWait = previousWait })

	mgr := NewInstallManager()
	defer mgr.Close()

	err := mgr.TryStart(context.Background(), InstallOptions{
		UDID:    udid,
		Account: "user@example.com",
		IpaPath: "app.ipa",
	})
	if err == nil {
		t.Fatal("TryStart() error = nil, want the engine failure")
	}
	if !mgr.NeedsAnisetteReset() {
		t.Fatalf("NeedsAnisetteReset() = false, output: %s", mgr.OutputLog())
	}
	data, readErr := os.ReadFile(calls)
	if readErr != nil {
		t.Fatalf("the signing engine was not run: %v", readErr)
	}
	if got := strings.Count(string(data), "\n"); got != 1 {
		t.Fatalf("engine ran %d times, want 1 without a retry: %q", got, data)
	}
}
