//go:build linux

package manager

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestAvahiWirelessScanAlreadyCancelled(t *testing.T) {
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", "unix:path=/nonexistent-atvloadly-test-bus")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	devices, err := newDeviceManager().ScanWirelessDevices(ctx, time.Second)
	if err != nil || len(devices) != 0 {
		t.Fatalf("cancelled scan: got %d devices, error %v", len(devices), err)
	}
}

func TestAvahiServicesScanAlreadyCancelled(t *testing.T) {
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", "unix:path=/nonexistent-atvloadly-test-bus")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := newDeviceManager().ScanServices(ctx, nil); err != nil {
		t.Fatalf("cancelled service scan: %v", err)
	}
}

// Exercise the real go-avahi and godbus libraries against an isolated session
// bus. The fake daemon deliberately withholds a reply until the test ends.
func TestAvahiDBusScanCancellation(t *testing.T) {
	if os.Getenv("ATVLOADLY_DBUS_TEST") != "1" {
		t.Skip("requires an isolated dbus-run-session")
	}
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if address == "" {
		t.Fatal("DBUS_SESSION_BUS_ADDRESS is missing")
	}
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", address)

	for _, stage := range []string{"browser", "resolver", "type-browser", "continuous-browser", "continuous-resolver"} {
		t.Run(stage, func(t *testing.T) {
			daemon, err := dbus.ConnectSessionBus()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = daemon.Close() })

			const name = "org.freedesktop.Avahi"
			const browserPath dbus.ObjectPath = "/test/browser"
			const typePath dbus.ObjectPath = "/test/types"
			continuous := stage != "browser" && stage != "resolver"
			reply, err := daemon.RequestName(name, dbus.NameFlagDoNotQueue)
			if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
				t.Fatalf("request Avahi name: %v, %v", reply, err)
			}
			t.Cleanup(func() { _, _ = daemon.ReleaseName(name) })

			provider := newAvahiServerProvider()
			previous := avahiDaemon
			avahiDaemon = provider
			t.Cleanup(func() {
				if provider.conn != nil {
					_ = provider.conn.Close()
				}
				avahiDaemon = previous
			})
			if _, err := provider.get(); err != nil {
				t.Fatal(err)
			}

			entered := make(chan struct{})
			release := make(chan struct{})
			sender := make(chan string, 1)
			methods := map[string]any{
				"ServiceTypeBrowserNew": func(client dbus.Sender, iface, protocol int32, domain string, flags uint32) (dbus.ObjectPath, *dbus.Error) {
					sender <- string(client)
					if stage == "type-browser" {
						close(entered)
						<-release
					} else {
						body := []any{iface, protocol, "_test._tcp", domain, flags}
						msg := &dbus.Message{
							Type: dbus.TypeSignal,
							Headers: map[dbus.HeaderField]dbus.Variant{
								dbus.FieldPath:        dbus.MakeVariant(typePath),
								dbus.FieldInterface:   dbus.MakeVariant("org.freedesktop.Avahi.ServiceTypeBrowser"),
								dbus.FieldMember:      dbus.MakeVariant("ItemNew"),
								dbus.FieldDestination: dbus.MakeVariant(string(client)),
								dbus.FieldSignature:   dbus.MakeVariant(dbus.SignatureOf(body...)),
							},
							Body: body,
						}
						if err := daemon.Send(msg, nil).Err; err != nil {
							return "/", dbus.MakeFailedError(err)
						}
					}
					return typePath, nil
				},
				"ServiceBrowserNew": func(client dbus.Sender, iface, protocol int32, serviceType, domain string, flags uint32) (dbus.ObjectPath, *dbus.Error) {
					if !continuous {
						sender <- string(client)
					}
					if stage == "browser" || stage == "continuous-browser" {
						close(entered)
						<-release
					} else {
						body := []any{iface, protocol, "test-device", serviceType, domain, flags}
						msg := &dbus.Message{
							Type: dbus.TypeSignal,
							Headers: map[dbus.HeaderField]dbus.Variant{
								dbus.FieldPath:        dbus.MakeVariant(browserPath),
								dbus.FieldInterface:   dbus.MakeVariant("org.freedesktop.Avahi.ServiceBrowser"),
								dbus.FieldMember:      dbus.MakeVariant("ItemNew"),
								dbus.FieldDestination: dbus.MakeVariant(string(client)),
								dbus.FieldSignature:   dbus.MakeVariant(dbus.SignatureOf(body...)),
							},
							Body: body,
						}
						if err := daemon.Send(msg, nil).Err; err != nil {
							return "/", dbus.MakeFailedError(err)
						}
					}
					return browserPath, nil
				},
				"ResolveService": func(int32, int32, string, string, string, int32, uint32) *dbus.Error {
					close(entered)
					<-release
					return dbus.NewError("org.freedesktop.Avahi.Failure", nil)
				},
			}
			if err := daemon.ExportMethodTable(methods, "/", "org.freedesktop.Avahi.Server"); err != nil {
				t.Fatal(err)
			}

			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			var scanErr error
			var count int
			dm := newDeviceManager()
			go func() {
				defer close(done)
				if continuous {
					scanErr = dm.ScanServices(ctx, func(string, string, string, string, uint16, [][]byte) {
						t.Error("unexpected service callback")
					})
				} else {
					devices, err := dm.ScanWirelessDevices(ctx, 10*time.Second)
					scanErr, count = err, len(devices)
				}
			}()
			t.Cleanup(func() {
				cancel()
				close(release)
				select {
				case <-done:
				case <-time.After(3 * time.Second):
					t.Error("scan did not terminate after releasing fake daemon")
				}
			})

			select {
			case <-entered:
			case <-done:
				t.Fatalf("scan returned before reaching blocked %s: %v", stage, scanErr)
			case <-time.After(3 * time.Second):
				t.Fatalf("scan did not reach blocked %s", stage)
			}
			client := <-sender
			cancel()

			select {
			case <-done:
				if scanErr != nil || count != 0 {
					t.Fatalf("cancelled scan: got %d devices, error %v", count, scanErr)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("scan did not cancel while %s was blocked", stage)
			}

			// Cancellation must not disconnect the long-lived discovery client.
			checkCtx, checkCancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer checkCancel()
			if err := provider.conn.BusObject().CallWithContext(checkCtx, "org.freedesktop.DBus.ListNames", 0).Err; err != nil {
				t.Fatalf("shared discovery connection was lost: %v", err)
			}

			// The scan client must disappear from the bus, allowing Avahi to
			// reclaim its resources without a synchronous Free call.
			for {
				var owned bool
				err := daemon.BusObject().CallWithContext(checkCtx, "org.freedesktop.DBus.NameHasOwner", 0, client).Store(&owned)
				if err != nil {
					t.Fatal(err)
				}
				if !owned {
					break
				}
				select {
				case <-checkCtx.Done():
					t.Fatal("cancelled scan still owns its D-Bus connection")
				case <-time.After(10 * time.Millisecond):
				}
			}
		})
	}
}

func TestAvahiDBusProviderReconnect(t *testing.T) {
	if os.Getenv("ATVLOADLY_DBUS_TEST") != "1" {
		t.Skip("requires an isolated dbus-run-session")
	}
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if address == "" {
		t.Fatal("DBUS_SESSION_BUS_ADDRESS is missing")
	}
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", address)

	provider := newAvahiServerProvider()
	first, err := provider.get()
	if err != nil {
		t.Fatal(err)
	}
	oldConn := provider.conn
	t.Cleanup(func() { _ = oldConn.Close() })
	if err := oldConn.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := provider.get()
	if err != nil {
		t.Fatal(err)
	}
	newConn := provider.conn
	t.Cleanup(func() { _ = newConn.Close() })
	if first == second || oldConn == newConn {
		t.Fatal("provider reused a disconnected server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := newConn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.ListNames", 0).Err; err != nil {
		t.Fatalf("replacement connection is unusable: %v", err)
	}
	// A delayed cancellation from the previous generation must not
	// disconnect the replacement.
	provider.retire(first)
	if !newConn.Connected() {
		t.Fatal("retiring the old server disconnected its replacement")
	}
	third, err := provider.get()
	if err != nil || third != second {
		t.Fatalf("provider did not reuse the healthy replacement: %v", err)
	}
}

func TestAvahiDBusDaemonRestart(t *testing.T) {
	if os.Getenv("ATVLOADLY_DBUS_TEST") != "1" {
		t.Skip("requires an isolated dbus-run-session")
	}
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if address == "" {
		t.Fatal("DBUS_SESSION_BUS_ADDRESS is missing")
	}
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", address)
	daemon, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = daemon.Close() })
	const name = "org.freedesktop.Avahi"
	reply, err := daemon.RequestName(name, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("request Avahi name: %v, %v", reply, err)
	}

	provider := newAvahiServerProvider()
	first, err := provider.get()
	if err != nil {
		t.Fatal(err)
	}
	oldConn := provider.conn
	t.Cleanup(func() { _ = oldConn.Close() })
	if _, err := daemon.ReleaseName(name); err != nil {
		t.Fatal(err)
	}
	select {
	case <-oldConn.Context().Done():
	case <-time.After(3 * time.Second):
		t.Fatal("Avahi name loss did not retire the discovery connection")
	}
	reply, err = daemon.RequestName(name, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("reacquire Avahi name: %v, %v", reply, err)
	}
	second, err := provider.get()
	if err != nil {
		t.Fatal(err)
	}
	newConn := provider.conn
	t.Cleanup(func() { _ = newConn.Close() })
	if first == second || oldConn == newConn {
		t.Fatal("provider reused the retired server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := newConn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.ListNames", 0).Err; err != nil {
		t.Fatal(err)
	}
}

func TestAvahiDBusDiscoveryRestart(t *testing.T) {
	if os.Getenv("ATVLOADLY_DBUS_TEST") != "1" {
		t.Skip("requires an isolated dbus-run-session")
	}
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", os.Getenv("DBUS_SESSION_BUS_ADDRESS"))
	const name = "org.freedesktop.Avahi"
	provider := newAvahiServerProvider()
	dm := newDeviceManager()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	for generation := 0; generation < 2; generation++ {
		daemon, err := dbus.ConnectSessionBus()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = daemon.Close() })
		reply, err := daemon.RequestName(name, dbus.NameFlagDoNotQueue)
		if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
			t.Fatalf("request Avahi name: %v, %v", reply, err)
		}
		created := make(chan string, 3)
		methods := map[string]any{
			"GetHostName":            func() (string, *dbus.Error) { return "test", nil },
			"GetHostNameFqdn":        func() (string, *dbus.Error) { return "test.local", nil },
			"GetAlternativeHostName": func(string) (string, *dbus.Error) { return "test2", nil },
			"GetAPIVersion":          func() (uint32, *dbus.Error) { return 512, nil },
			"ResolveHostName": func(int32, int32, string, int32, uint32) *dbus.Error {
				return dbus.NewError("org.freedesktop.Avahi.Failure", nil)
			},
			"ServiceBrowserNew": func(_ int32, _ int32, serviceType, _ string, _ uint32) (dbus.ObjectPath, *dbus.Error) {
				paths := map[string]dbus.ObjectPath{
					mdnsServiceAppleMobdev2:        "/test/apple",
					mdnsServiceRemotePairing:       "/test/remote",
					mdnsServiceRemoteManualPairing: "/test/manual",
				}
				created <- serviceType
				return paths[serviceType], nil
			},
		}
		if err := daemon.ExportMethodTable(methods, "/", "org.freedesktop.Avahi.Server"); err != nil {
			t.Fatal(err)
		}
		server, err := provider.get()
		if err != nil {
			t.Fatal(err)
		}
		conn := provider.conn
		t.Cleanup(func() { _ = conn.Close() })
		done := make(chan error, 1)
		go func() { done <- dm.runDiscovery(ctx, server) }()
		seen := make(map[string]bool)
		deadline := time.After(3 * time.Second)
		for len(seen) < 3 {
			select {
			case serviceType := <-created:
				seen[serviceType] = true
			case err := <-done:
				t.Fatalf("discovery stopped before browser creation: %v", err)
			case <-deadline:
				t.Fatalf("generation %d: missing browsers: %v", generation, seen)
			}
		}
		if !seen[mdnsServiceAppleMobdev2] || !seen[mdnsServiceRemotePairing] || !seen[mdnsServiceRemoteManualPairing] {
			t.Fatalf("unexpected browsers: %v", seen)
		}
		if err := daemon.Close(); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			// The daemon can disappear before the final browser reply arrives.
			// Both allocation failure and a freed browser require a restart.
			if err != errAvahiBrowserFreed && (err == nil || err.Error() != "remote manual pairing browser unavailable") {
				t.Fatalf("generation %d: unexpected discovery result: %v", generation, err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("discovery did not stop after daemon loss")
		}
	}
}

func TestAvahiDBusAvailabilityCancellation(t *testing.T) {
	if os.Getenv("ATVLOADLY_DBUS_TEST") != "1" {
		t.Skip("requires an isolated dbus-run-session")
	}
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if address == "" {
		t.Fatal("DBUS_SESSION_BUS_ADDRESS is missing")
	}
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", address)

	daemon, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := daemon.Close(); err != nil {
			t.Errorf("close daemon: %v", err)
		}
	}()

	reply, err := daemon.RequestName(
		"org.freedesktop.Avahi",
		dbus.NameFlagDoNotQueue,
	)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("request Avahi name: %v, %v", reply, err)
	}

	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	defer close(release)

	methods := map[string]any{
		"GetAPIVersion": func() (uint32, *dbus.Error) {
			entered <- struct{}{}
			<-release
			return 512, nil
		},
	}
	if err := daemon.ExportMethodTable(
		methods, "/", "org.freedesktop.Avahi.Server",
	); err != nil {
		t.Fatal(err)
	}

	provider := newAvahiServerProvider()
	previous := avahiDaemon
	avahiDaemon = provider

	dm := newDeviceManager()
	done := make(chan struct{})
	go func() {
		defer close(done)
		dm.Start()
	}()

	defer func() {
		dm.Stop()
		provider.mu.Lock()
		if provider.conn != nil {
			_ = provider.conn.Close()
		}
		provider.mu.Unlock()
		select {
		case <-done:
			avahiDaemon = previous
		case <-time.After(3 * time.Second):
			t.Error("discovery cleanup timed out")
		}
	}()

	select {
	case <-entered:
	case <-done:
		t.Fatal("discovery exited before availability probe")
	case <-time.After(3 * time.Second):
		t.Fatal("availability probe was not reached")
	}

	dm.Stop()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("discovery did not stop during blocked availability probe")
	}

	provider.mu.Lock()
	conn := provider.conn
	provider.mu.Unlock()

	if conn == nil {
		t.Fatal("expected a discovery connection")
	}

	select {
	case <-conn.Context().Done():
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled discovery connection remained open")
	}
}

func TestCancelledPairingWorkerPreservesActiveCheck(t *testing.T) {
	dm := newDeviceManager()
	activeCtx, activeCancel := context.WithCancel(context.Background())
	defer activeCancel()
	active := &pairingCheck{cancel: activeCancel}
	dm.pairingCancel["device"] = active

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dm.checkRemotePairingAsync(ctx, "device", "", "", "", "", 0)

	if activeCtx.Err() != nil {
		t.Fatal("cancelled worker interrupted the active pairing check")
	}
	if dm.pairingCancel["device"] != active {
		t.Fatal("cancelled worker replaced the active pairing check")
	}
}

func TestDiscoveryPairingThrottleReset(t *testing.T) {
	dm := newDeviceManager()
	const identifier = "test-device"
	if dm.checkPairingThrottle(identifier) {
		t.Fatal("first announcement was throttled")
	}
	if !dm.checkPairingThrottle(identifier) {
		t.Fatal("duplicate announcement was not throttled")
	}
	dm.resetDiscoveryPairingThrottle()
	if dm.checkPairingThrottle(identifier) {
		t.Fatal("new discovery generation inherited stale throttle")
	}
	if !dm.checkPairingThrottle(identifier) {
		t.Fatal("throttling was not restored in the new generation")
	}
}
