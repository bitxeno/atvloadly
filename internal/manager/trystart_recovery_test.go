package manager

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The device becomes reachable shortly after the first AFC check. On a
// desktop build there is no usbmuxd service to restart, but TryStart still
// has to wait before the single retry instead of retrying immediately.
func TestTryStartRecoversFromShortOutageWithoutUsbmuxd(t *testing.T) {
	const udid = "TEST-DEVICE-UDID"
	dir := t.TempDir()
	reachable := filepath.Join(dir, "reachable")
	checks := filepath.Join(dir, "checks")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = check ]; then\n" +
		"  echo check >> '" + checks + "'\n" +
		"  if [ -e '" + reachable + "' ]; then echo SUCCESS; exit 0; fi\n" +
		"  echo 'Error: no route to host (os error 65)'\n" +
		"  exit 1\n" +
		"fi\n" +
		"echo 'Installation Succeeded'\n" +
		"echo 'Installation complete!'\n"
	if err := os.WriteFile(filepath.Join(dir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	setupAppleIDInstall(t, udid)

	// Simulate the desktop builds: Restart is a no-op and TryWaitReady does
	// not sleep on its own.
	previousUsbmuxd := usbmuxdManager
	usbmuxdManager = &UsbmuxdManager{isSupport: false}
	t.Cleanup(func() { usbmuxdManager = previousUsbmuxd })

	previousWait := installRetryWait
	installRetryWait = 500 * time.Millisecond
	t.Cleanup(func() { installRetryWait = previousWait })

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, err := os.Stat(checks); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(150 * time.Millisecond)
		_ = os.WriteFile(reachable, nil, 0o600)
	}()

	mgr := NewInstallManager()
	defer mgr.Close()

	if err := mgr.TryStart(context.Background(), InstallOptions{
		UDID:    udid,
		Account: "user@example.com",
		IpaPath: "app.ipa",
	}); err != nil {
		t.Fatalf("TryStart did not recover from a short outage: %v", err)
	}

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the device did not become reachable in time")
	}
}

// TryWaitReady is still the startup wait for the Linux usbmuxd service, so
// unsupported platforms keep their no-op behavior there. TryStart performs
// its own wait before retrying an install.
func TestTryWaitReadyUnsupportedPlatformDoesNotSleep(t *testing.T) {
	m := &UsbmuxdManager{isSupport: false}
	started := time.Now()
	m.TryWaitReady(200 * time.Millisecond)
	if elapsed := time.Since(started); elapsed >= 100*time.Millisecond {
		t.Fatalf("TryWaitReady slept for %s on an unsupported platform", elapsed)
	}
}
