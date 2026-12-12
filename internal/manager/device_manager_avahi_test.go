//go:build linux

package manager

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/holoplot/go-avahi"
)

// TestAvahiBrowsersCloseFreesBrowsersOnce verifies that operation-owned
// browsers are released exactly once, even when Close is called repeatedly.
func TestAvahiBrowsersCloseFreesBrowsersOnce(t *testing.T) {
	browsers := newAvahiBrowsers(nil)

	// Simulate browsers created by the scan loop and by the per-type
	// goroutines.
	freed := make([]string, 0, 2)
	if !browsers.create(func() func() { return func() { freed = append(freed, "typeBrowser") } }) {
		t.Fatal("first browser should be tracked")
	}
	if !browsers.create(func() func() { return func() { freed = append(freed, "serviceBrowser") } }) {
		t.Fatal("second browser should be tracked")
	}

	browsers.Close()

	if len(freed) != 2 {
		t.Fatalf("every browser should be freed exactly once, got %v", freed)
	}
	if freed[0] != "typeBrowser" || freed[1] != "serviceBrowser" {
		t.Errorf("browsers freed out of order: %v", freed)
	}

	// Close must be idempotent: the deferred Close in ScanServices runs
	// even when the loop already ended.
	browsers.Close()
	if len(freed) != 2 {
		t.Errorf("second Close freed browsers again: %v", freed)
	}
}

// TestAvahiBrowsersRejectsBrowserAfterClose covers a browser created by a
// per-type goroutine after the set was torn down. No allocation is allowed.
func TestAvahiBrowsersRejectsBrowserAfterClose(t *testing.T) {
	browsers := newAvahiBrowsers(nil)
	browsers.Close()

	if browsers.create(func() func() { t.Error("must not create a browser after Close"); return nil }) {
		t.Fatal("browser created after Close should be rejected")
	}
}

// TestStartSkipsDiscoveryWhenAvahiUnavailable covers issue #235: on a host
// without Avahi/D-Bus (manual-IP / Tailscale deployments) Start must not keep
// retrying the connection. It should give up immediately instead of logging
// "Avahi server unavailable" every few seconds.
func TestStartSkipsDiscoveryWhenAvahiUnavailable(t *testing.T) {
	orig := avahiAvailable
	avahiAvailable = func(context.Context) (*avahi.Server, error) {
		return nil, errors.New("cannot get system bus: no such file or directory")
	}
	t.Cleanup(func() { avahiAvailable = orig })

	dm := newDeviceManager()

	done := make(chan struct{})
	go func() {
		dm.Start()
		close(done)
	}()

	select {
	case <-done:
		// Start returned without ever running discovery.
	case <-time.After(2 * time.Second):
		dm.Stop()
		t.Fatal("Start did not return when Avahi was unavailable")
	}
}

// Closing only this provider's private bus connection simulates a D-Bus restart
// without interrupting the daemon or other clients on the test host.
func TestAvahiDisconnectWakesIdleBrowser(t *testing.T) {
	provider := newAvahiServerProvider()
	server, err := provider.get()
	if err != nil {
		t.Skipf("requires a system D-Bus: %v", err)
	}
	t.Cleanup(func() { _ = provider.conn.Close() })
	if _, err := server.GetAPIVersion(); err != nil {
		t.Skipf("requires avahi-daemon: %v", err)
	}
	browser, err := server.ServiceBrowserNew(avahi.InterfaceUnspec, avahi.ProtoUnspec, "_atvloadly-test._tcp", "local", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.conn.Close(); err != nil {
		t.Fatal(err)
	}

	// Discovery must wake up without a scan or another call to provider.get.
	timeout := time.After(3 * time.Second)
	for {
		select {
		case _, ok := <-browser.AddChannel:
			if !ok {
				return
			}
		case _, ok := <-browser.RemoveChannel:
			if !ok {
				return
			}
		case <-timeout:
			t.Fatal("idle browser still waiting after D-Bus disconnect")
		}
	}
}

func TestAvahiBrowsersConcurrentCreateClose(t *testing.T) {
	for i := 0; i < 100; i++ {
		b := newAvahiBrowsers(nil)
		var created, freed int
		var wg sync.WaitGroup
		for j := 0; j < 64; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				b.create(func() func() {
					created++
					return func() { freed++ }
				})
			}()
		}
		b.Close()
		wg.Wait()
		b.Close()
		if created != freed {
			t.Fatalf("created %d, freed %d", created, freed)
		}
	}
}

func TestAvahiBrowsersFailedCreation(t *testing.T) {
	b := newAvahiBrowsers(nil)

	if b.create(func() func() { return nil }) {
		t.Fatal("failed creation must not be registered")
	}

	if len(b.cleanups) != 0 {
		t.Fatal("failed creation registered a cleanup")
	}

	freed := 0

	if !b.create(func() func() {
		return func() { freed++ }
	}) {
		t.Fatal("creation after failure should succeed")
	}

	b.Close()
	b.Close()

	if freed != 1 {
		t.Fatalf("expected one cleanup, got %d", freed)
	}
}

// TestAvahiProviderReconnectAfterDisconnect verifies that the provider
// replaces a dead connection and can allocate a browser on the replacement.
func TestAvahiProviderReconnectAfterDisconnect(t *testing.T) {
	provider := newAvahiServerProvider()
	first, err := provider.get()
	if err != nil {
		t.Skipf("requires a system D-Bus: %v", err)
	}
	oldConn := provider.conn
	t.Cleanup(func() {
		if provider.conn != nil {
			_ = provider.conn.Close()
		}
		_ = oldConn.Close()
	})
	if _, err := first.GetAPIVersion(); err != nil {
		t.Skipf("requires avahi-daemon: %v", err)
	}
	if err := oldConn.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := provider.get()
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if second == first || provider.conn == oldConn {
		t.Fatal("provider reused a disconnected server or connection")
	}
	if _, err := second.GetAPIVersion(); err != nil {
		t.Fatalf("replacement daemon probe: %v", err)
	}
	browser, err := second.ServiceBrowserNew(avahi.InterfaceUnspec, avahi.ProtoUnspec, "_atvloadly-test._tcp", "local", 0)
	if err != nil {
		t.Fatalf("replacement browser: %v", err)
	}
	if browser == nil {
		t.Fatal("replacement browser is nil")
	}
}
