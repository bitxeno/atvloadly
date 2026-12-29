package manager

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The device becomes reachable shortly after the first AFC check. TryStart
// has to wait before the single retry instead of retrying immediately.
func TestTryStartRecoversFromShortOutage(t *testing.T) {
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
