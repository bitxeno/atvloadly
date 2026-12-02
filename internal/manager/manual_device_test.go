package manager

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/bitxeno/atvloadly/internal/utils"
)

// setSideloadDataDir points the PlumeImpactor data directory at a temp dir for
// the current OS and returns its pairing_files directory. It mirrors the
// engine's own resolution (%APPDATA% on Windows, $XDG_CONFIG_HOME elsewhere),
// so the tests do not depend on the developer's real config directory.
func setSideloadDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	if runtime.GOOS == "windows" {
		t.Setenv("APPDATA", filepath.Join(dir, "AppData", "Roaming"))
		return filepath.Join(dir, "AppData", "Roaming", "PlumeImpactor", "pairing_files")
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	return filepath.Join(dir, ".config", "PlumeImpactor", "pairing_files")
}

func writeJSON(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadManualDevicesFromDir(t *testing.T) {
	dir := t.TempDir()
	// A manual device (pairing file has manual + remotepairing_ip).
	writeJSON(t, dir, "AAA.json", `{"manual":true,"model":"iPhone14,4","name":"Phone","remotepairing_ip":"100.65.100.37","remotepairing_udid":"AAA"}`)
	// An mDNS-discovered device's record (no manual / no ip): must be skipped.
	writeJSON(t, dir, "BBB.json", `{"model":"AppleTV11,1","name":"AppleTV","remotepairing_udid":"BBB"}`)

	dm := newDeviceManager()
	dm.loadManualDevicesFromDir(dir)

	devices := dm.GetDevices()
	if len(devices) != 1 {
		t.Fatalf("want 1 manual device, got %d: %+v", len(devices), devices)
	}
	d := devices[0]
	if !d.Manual || d.IP != "100.65.100.37" || d.UDID != "AAA" || d.Name != "Phone" {
		t.Fatalf("unexpected manual device: %+v", d)
	}
	if d.DeviceClass != string(model.DeviceClassiPhone) {
		t.Fatalf("device class = %q", d.DeviceClass)
	}
}

func TestLoadManualDevicesConcurrentReaders(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, dir, "AAA.json", `{"manual":true,"model":"iPhone14,4","name":"Phone","remotepairing_ip":"100.65.100.37","remotepairing_udid":"AAA"}`)

	dm := newDeviceManager()
	dm.loadManualDevicesFromDir(dir)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			dm.loadManualDevicesFromDir(dir)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			_ = dm.GetDevices()
		}
	}()
	wg.Wait()
	if got := dm.GetDevices(); len(got) != 1 {
		t.Fatalf("want 1 manual device after reload, got %d", len(got))
	}
}

func TestManualDeviceDedupedByDiscovered(t *testing.T) {
	dir := t.TempDir()
	writeJSON(t, dir, "AAA.json", `{"manual":true,"model":"iPhone14,4","name":"Phone","remotepairing_ip":"100.65.100.37","remotepairing_udid":"AAA"}`)

	dm := newDeviceManager()
	dm.loadManualDevicesFromDir(dir)
	// Simulate mDNS discovering the same UDID with a fresher IP.
	dm.devices.Store("AAA", model.Device{ID: "AAA", UDID: "AAA", Name: "Phone", IP: "192.168.1.9", Status: model.Paired})

	devices := dm.GetDevices()
	if len(devices) != 1 {
		t.Fatalf("want deduped to 1 device, got %d", len(devices))
	}
	if devices[0].IP != "192.168.1.9" {
		t.Fatalf("discovered device must win, got IP %q", devices[0].IP)
	}
}

func TestForgetDeviceRemovesPairingFilesAndEntry(t *testing.T) {
	pdir := setSideloadDataDir(t)
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, pdir, "AAA.json", `{"manual":true,"remotepairing_ip":"100.65.100.37","remotepairing_udid":"AAA"}`)
	writeJSON(t, pdir, "AAA.plist", "plist")

	dm := newDeviceManager()
	dm.loadManualDevicesFromDir(pdir)
	id := utils.Md5("AAA")
	if _, ok := dm.GetDeviceByID(id); !ok {
		t.Fatalf("manual device not loaded")
	}

	if err := dm.ForgetDevice(id, "AAA"); err != nil {
		t.Fatalf("forget: %v", err)
	}
	for _, ext := range []string{".json", ".plist"} {
		if _, err := os.Stat(filepath.Join(pdir, "AAA"+ext)); !os.IsNotExist(err) {
			t.Fatalf("%s should be deleted", ext)
		}
	}
	if _, ok := dm.GetDeviceByID(id); ok {
		t.Fatalf("device still listed after forget")
	}
}

// A discovered (non-manual) device must be removable too: forgetting clears its
// pairing file and drops its in-memory entry.
func TestForgetDeviceRemovesDiscoveredEntry(t *testing.T) {
	pdir := setSideloadDataDir(t)
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, pdir, "BBB.json", `{"model":"AppleTV11,1","name":"AppleTV","remotepairing_udid":"BBB"}`)

	dm := newDeviceManager()
	id := utils.Md5("BBB")
	dm.devices.Store(id, model.Device{ID: id, UDID: "BBB", Name: "AppleTV", Status: model.Paired, Connection: model.DeviceConnectionRemote})
	if _, ok := dm.GetDeviceByID(id); !ok {
		t.Fatalf("device not stored")
	}

	if err := dm.ForgetDevice(id, "BBB"); err != nil {
		t.Fatalf("forget: %v", err)
	}
	if _, ok := dm.GetDeviceByID(id); ok {
		t.Fatalf("device still listed after forget")
	}
	if _, err := os.Stat(filepath.Join(pdir, "BBB.json")); !os.IsNotExist(err) {
		t.Fatalf("pairing json should be deleted")
	}
}

func withTunnelProbe(t *testing.T, fn func(context.Context, string, DiscoveryProgress) (uint16, *PairingServiceInfo, error)) {
	t.Helper()
	previous := discoverTunnelPortFunc
	discoverTunnelPortFunc = fn
	t.Cleanup(func() { discoverTunnelPortFunc = previous })
}

func withRememberedPortProbe(t *testing.T, fn func(context.Context, string, uint16) (*PairingServiceInfo, error)) {
	t.Helper()
	previous := probeRememberedPortFunc
	probeRememberedPortFunc = fn
	t.Cleanup(func() { probeRememberedPortFunc = previous })
}

func TestPrepareManualDeviceResolvesPort(t *testing.T) {
	calls := 0
	withTunnelProbe(t, func(ctx context.Context, ip string, _ DiscoveryProgress) (uint16, *PairingServiceInfo, error) {
		calls++
		if ip != "100.65.100.37" {
			t.Fatalf("unexpected ip: %s", ip)
		}
		return 49152, &PairingServiceInfo{Port: 49152, Tunnel: true}, nil
	})

	dm := newDeviceManager()
	dev := model.Device{ID: "id", IP: "100.65.100.37", UDID: "AAA", Manual: true}
	if err := dm.PrepareManualDevice(context.Background(), &dev); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if dev.Port != 49152 {
		t.Fatalf("port = %d, want 49152", dev.Port)
	}
	if calls != 1 {
		t.Fatalf("probe calls = %d, want 1", calls)
	}
}

func TestPrepareManualDeviceNoopForDiscovered(t *testing.T) {
	calls := 0
	withTunnelProbe(t, func(context.Context, string, DiscoveryProgress) (uint16, *PairingServiceInfo, error) {
		calls++
		return 1, nil, nil
	})
	dm := newDeviceManager()
	dev := model.Device{IP: "192.168.1.9", UDID: "BBB", Manual: false}
	if err := dm.PrepareManualDevice(context.Background(), &dev); err != nil {
		t.Fatal(err)
	}
	if calls != 0 || dev.Port != 0 {
		t.Fatalf("discovered device must not be probed: calls=%d port=%d", calls, dev.Port)
	}
}

func TestPrepareManualDeviceReusesFreshPort(t *testing.T) {
	calls := 0
	withTunnelProbe(t, func(context.Context, string, DiscoveryProgress) (uint16, *PairingServiceInfo, error) {
		calls++
		return 1, nil, nil
	})
	dm := newDeviceManager()
	dev := model.Device{IP: "100.65.100.37", UDID: "AAA", Manual: true, Port: 49152, PortResolvedAt: time.Now()}
	if err := dm.PrepareManualDevice(context.Background(), &dev); err != nil {
		t.Fatal(err)
	}
	if calls != 0 {
		t.Fatalf("fresh cached port must not be re-probed, calls=%d", calls)
	}
}

func TestPrepareManualDeviceReprobesExpiredPort(t *testing.T) {
	calls := 0
	withTunnelProbe(t, func(context.Context, string, DiscoveryProgress) (uint16, *PairingServiceInfo, error) {
		calls++
		return 50000, nil, nil
	})
	// The remembered port is dead: the single-port re-check must fail so the
	// full discovery runs.
	withRememberedPortProbe(t, func(context.Context, string, uint16) (*PairingServiceInfo, error) {
		return nil, errors.New("stale port")
	})
	dm := newDeviceManager()
	dev := model.Device{IP: "100.65.100.37", UDID: "AAA", Manual: true, Port: 49152, PortResolvedAt: time.Now().Add(-2 * manualPortTTL)}
	if err := dm.PrepareManualDevice(context.Background(), &dev); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || dev.Port != 50000 {
		t.Fatalf("expired port must be re-probed: calls=%d port=%d", calls, dev.Port)
	}
}

func TestPrepareManualDeviceReusesAliveRememberedPort(t *testing.T) {
	// An expired port that still answers the handshake is reused without a
	// full-range scan.
	withTunnelProbe(t, func(context.Context, string, DiscoveryProgress) (uint16, *PairingServiceInfo, error) {
		t.Fatal("full discovery must not run when the remembered port is alive")
		return 0, nil, nil
	})
	withRememberedPortProbe(t, func(_ context.Context, _ string, port uint16) (*PairingServiceInfo, error) {
		if port != 49152 {
			t.Fatalf("unexpected remembered port %d", port)
		}
		return &PairingServiceInfo{Port: port, Tunnel: true}, nil
	})
	dm := newDeviceManager()
	dev := model.Device{IP: "100.65.100.37", UDID: "AAA", Manual: true, Port: 49152, PortResolvedAt: time.Now().Add(-2 * manualPortTTL)}
	if err := dm.PrepareManualDevice(context.Background(), &dev); err != nil {
		t.Fatal(err)
	}
	if dev.Port != 49152 || time.Since(dev.PortResolvedAt) >= manualPortTTL {
		t.Fatalf("alive remembered port must be refreshed: port=%d resolvedAt=%v", dev.Port, dev.PortResolvedAt)
	}
}

// When the remembered port does not answer and the address itself is
// unreachable (Tailscale client not connected), the full scan reports
// ErrDeviceUnreachable and PrepareManualDevice surfaces it, rather than
// swallowing it into a generic "port not found".
func TestPrepareManualDeviceReportsUnreachable(t *testing.T) {
	withTunnelProbe(t, func(context.Context, string, DiscoveryProgress) (uint16, *PairingServiceInfo, error) {
		return 0, nil, ErrDeviceUnreachable
	})
	withRememberedPortProbe(t, func(context.Context, string, uint16) (*PairingServiceInfo, error) {
		return nil, errors.New("no answer")
	})

	dm := newDeviceManager()
	dev := model.Device{IP: "100.65.100.37", UDID: "AAA", Manual: true, Port: 49152, PortResolvedAt: time.Now().Add(-2 * manualPortTTL)}
	err := dm.PrepareManualDevice(context.Background(), &dev)
	if !errors.Is(err, ErrDeviceUnreachable) {
		t.Fatalf("want ErrDeviceUnreachable, got %v", err)
	}
}

// A transient failure on the remembered-port re-check must be retried before
// escalating to a full-range scan, so one dropped handshake on a slow relay
// does not cost a multi-second sweep.
func TestProbeRememberedPortRetriesTransientFailure(t *testing.T) {
	attempts := 0
	withRememberedPortProbe(t, func(context.Context, string, uint16) (*PairingServiceInfo, error) {
		attempts++
		if attempts < rememberedProbeAttempts {
			return nil, errors.New("transient handshake timeout")
		}
		return &PairingServiceInfo{Port: 49152, Tunnel: true}, nil
	})

	si, err := probeRememberedPort(context.Background(), "100.65.100.37", 49152)
	if err != nil {
		t.Fatalf("expected success after retries, got %v", err)
	}
	if si == nil || !si.Tunnel {
		t.Fatalf("unexpected info: %+v", si)
	}
	if attempts != rememberedProbeAttempts {
		t.Fatalf("attempts = %d, want %d", attempts, rememberedProbeAttempts)
	}
}

// A remembered port that answers but is not a tunnel service must exhaust the
// retries and report failure, letting the caller fall back to a scan.
func TestProbeRememberedPortFailsWhenNotTunnel(t *testing.T) {
	attempts := 0
	withRememberedPortProbe(t, func(context.Context, string, uint16) (*PairingServiceInfo, error) {
		attempts++
		return &PairingServiceInfo{Port: 49152, Tunnel: false}, nil
	})

	if _, err := probeRememberedPort(context.Background(), "100.65.100.37", 49152); err == nil {
		t.Fatal("expected failure when the port is not a tunnel service")
	}
	if attempts != rememberedProbeAttempts {
		t.Fatalf("attempts = %d, want %d", attempts, rememberedProbeAttempts)
	}
}

// An already-cancelled context must not keep retrying.
func TestProbeRememberedPortHonorsContext(t *testing.T) {
	attempts := 0
	withRememberedPortProbe(t, func(context.Context, string, uint16) (*PairingServiceInfo, error) {
		attempts++
		return nil, errors.New("timeout")
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := probeRememberedPort(ctx, "100.65.100.37", 49152); err == nil {
		t.Fatal("expected error on cancelled context")
	}
	if attempts > 1 {
		t.Fatalf("cancelled context retried: attempts=%d", attempts)
	}
}

func TestPrepareManualDeviceErrorKeepsPortZero(t *testing.T) {
	withTunnelProbe(t, func(context.Context, string, DiscoveryProgress) (uint16, *PairingServiceInfo, error) {
		return 0, nil, ErrTunnelPortNotFound
	})
	dm := newDeviceManager()
	dev := model.Device{IP: "100.65.100.37", UDID: "AAA", Manual: true}
	if err := dm.PrepareManualDevice(context.Background(), &dev); err == nil {
		t.Fatal("expected error")
	}
	if dev.Port != 0 {
		t.Fatalf("port must stay 0 on error, got %d", dev.Port)
	}
}

func TestPrepareManualDeviceConcurrentSingleProbe(t *testing.T) {
	var calls int32
	withTunnelProbe(t, func(context.Context, string, DiscoveryProgress) (uint16, *PairingServiceInfo, error) {
		atomic.AddInt32(&calls, 1)
		time.Sleep(20 * time.Millisecond)
		return 49152, nil, nil
	})
	dm := newDeviceManager()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			dev := model.Device{IP: "100.65.100.37", UDID: "AAA", Manual: true}
			_ = dm.PrepareManualDevice(context.Background(), &dev)
		}()
	}
	wg.Wait()
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("concurrent prepare probed %d times, want 1", got)
	}
}

// withLocalPrefixes replaces the host's on-link prefix lookup and resets the
// cache for the duration of the test, so address classification does not
// depend on the machine the tests run on.
func withLocalPrefixes(t *testing.T, prefixes ...string) {
	t.Helper()
	parsed := make([]netip.Prefix, 0, len(prefixes))
	for _, p := range prefixes {
		parsed = append(parsed, netip.MustParsePrefix(p))
	}
	orig := localPrefixesFunc
	localPrefixesFunc = func() []netip.Prefix { return parsed }
	resetLocalPrefixCache()
	t.Cleanup(func() {
		localPrefixesFunc = orig
		resetLocalPrefixCache()
	})
}

func TestIsManualDeviceAddr(t *testing.T) {
	// Inject a fixed on-link subnet (172.15.0.0/24, the macvlan from issue
	// #289) so the on-link classification is deterministic regardless of where
	// the tests run. TestIsManualDeviceAddrRejectsLoopback covers the unmocked
	// production lookup.
	withLocalPrefixes(t, "172.15.0.0/24")

	cases := []struct {
		ip string
		ok bool
	}{
		{"192.168.1.9", true},     // RFC 1918
		{"10.0.0.5", true},        // RFC 1918
		{"172.16.4.4", true},      // RFC 1918
		{"100.64.0.1", true},      // CGNAT (Tailscale)
		{"100.65.100.37", true},   // CGNAT (Tailscale)
		{"100.127.255.254", true}, // CGNAT upper bound
		{"172.15.0.19", true},     // on-link, outside RFC 1918 (issue #289)
		{"172.15.0.249", true},    // host's own on-link address
		{"172.16.5.5", true},      // RFC 1918 even if not on-link
		{"8.8.8.8", false},        // public
		{"172.15.1.183", false},   // outside the /24 on-link prefix, non-RFC1918
		{"100.128.0.1", false},    // just outside CGNAT
		{"127.0.0.1", false},      // loopback
		{"::1", false},            // IPv6
		{"not-an-ip", false},      // garbage
		{"", false},               // empty
	}
	for _, c := range cases {
		if got := IsManualDeviceAddr(c.ip); got != c.ok {
			t.Errorf("IsManualDeviceAddr(%q) = %v, want %v", c.ip, got, c.ok)
		}
	}
}

func TestIsLanAddrOnLinkDegenerateMask(t *testing.T) {
	// A /0 on-link prefix must not admit arbitrary public addresses.
	withLocalPrefixes(t, "0.0.0.0/0")
	if IsManualDeviceAddr("8.8.8.8") {
		t.Fatal("public address accepted because of a /0 on-link prefix")
	}
}

func TestLocalPrefixesIgnoreDegenerateMasks(t *testing.T) {
	// hostLocalPrefixes must drop /0 and other very wide masks so that only
	// genuinely scoped, non-routable ranges are trusted.
	prefixes := hostLocalPrefixes()
	for _, p := range prefixes {
		if p.Bits() < 8 {
			t.Fatalf("hostLocalPrefixes returned degenerate prefix %s", p)
		}
	}
}

// TestLocalPrefixesCachesEmptyResult guards against rescanning interfaces on
// every avahi event when the host has no eligible on-link prefixes: a nil
// result must be cached (and reused until the TTL expires) just like a
// non-empty one.
func TestLocalPrefixesCachesEmptyResult(t *testing.T) {
	orig := localPrefixesFunc
	var calls int32
	localPrefixesFunc = func() []netip.Prefix {
		atomic.AddInt32(&calls, 1)
		return nil
	}
	resetLocalPrefixCache()
	t.Cleanup(func() {
		localPrefixesFunc = orig
		resetLocalPrefixCache()
	})

	for i := 0; i < 100; i++ {
		if got := localPrefixes(); got != nil {
			t.Fatalf("localPrefixes() = %v, want nil", got)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("localPrefixesFunc called %d times for an empty result, want 1", got)
	}
}

// TestHostLocalPrefixesSkipLoopback verifies the unmocked production lookup
// never exposes the loopback interface's 127.0.0.0/8 prefix, which would
// otherwise be treated as an on-link LAN segment.
func TestHostLocalPrefixesSkipLoopback(t *testing.T) {
	loopback := netip.MustParseAddr("127.0.0.1")
	for _, p := range hostLocalPrefixes() {
		if p.Addr().IsLoopback() || p.Contains(loopback) {
			t.Fatalf("hostLocalPrefixes returned loopback prefix %s", p)
		}
	}
}

// TestIsManualDeviceAddrRejectsLoopback is the unmocked regression test for the
// review finding: the production prefix lookup includes 127.0.0.0/8 from the
// loopback interface, so 127.0.0.1 must still be rejected. It deliberately does
// not use withLocalPrefixes.
func TestIsManualDeviceAddrRejectsLoopback(t *testing.T) {
	if IsManualDeviceAddr("127.0.0.1") {
		t.Fatal("IsManualDeviceAddr(127.0.0.1) = true, want false")
	}
	if IsManualDeviceAddr("127.0.0.2") {
		t.Fatal("IsManualDeviceAddr(127.0.0.2) = true, want false")
	}
}

// TestIsManualDeviceAddrIgnoresStaleCache is the regression test for the
// stale-cache review finding. A prefix that was cached while its interface was
// up must not keep authorizing the full-range scan (via IsManualDeviceAddr) once
// the interface is gone; the scan-authorization path rescans interfaces instead
// of trusting the snapshot. The mDNS hot path may still use the cached set.
func TestIsManualDeviceAddrIgnoresStaleCache(t *testing.T) {
	// Simulate a prefix that was cached while the interface was up.
	parsed := []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")}
	orig := localPrefixesFunc
	localPrefixesFunc = func() []netip.Prefix { return parsed }
	resetLocalPrefixCache()
	t.Cleanup(func() {
		localPrefixesFunc = orig
		resetLocalPrefixCache()
	})

	// Prime the cache with the (now stale) prefix.
	if !isOnLinkAddr(netip.MustParseAddr("203.0.113.50")) {
		t.Fatal("precondition: stale prefix should be cached and match")
	}

	// The interface is now gone, so a fresh scan returns nothing...
	localPrefixesFunc = func() []netip.Prefix { return nil }

	// ...but the cache still holds the old prefix for the mDNS hot path.
	if !isOnLinkAddr(netip.MustParseAddr("203.0.113.50")) {
		t.Fatal("cache unexpectedly refreshed; test cannot observe staleness")
	}

	// The scan-authorization path must NOT trust the stale cache.
	if IsManualDeviceAddr("203.0.113.50") {
		t.Fatal("IsManualDeviceAddr accepted an address from a stale cached prefix")
	}
}

// TestOnLinkInterfaceEligible verifies that a down interface's retained address
// is never trusted as on-link. On Linux a link keeps its IPv4 address after
// `ip link set dev X down`, so a stale public CIDR on a down interface would
// otherwise be accepted and reachable by the TCP scan. This is the regression
// test for the down-interface review finding.
func TestOnLinkInterfaceEligible(t *testing.T) {
	cases := []struct {
		name  string
		iface net.Interface
		want  bool
	}{
		{"up ethernet", net.Interface{Flags: net.FlagUp | net.FlagBroadcast}, true},
		{"down ethernet retaining an address", net.Interface{Flags: net.FlagBroadcast}, false},
		{"up loopback", net.Interface{Flags: net.FlagUp | net.FlagLoopback}, false},
		{"down loopback", net.Interface{Flags: net.FlagLoopback}, false},
	}
	for _, c := range cases {
		if got := onLinkInterfaceEligible(c.iface); got != c.want {
			t.Errorf("%s: onLinkInterfaceEligible = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestPrefixesFromAddrsFilters verifies the per-address filtering: loopback,
// degenerate/wide masks, IPv6, and non-LAN addresses are dropped while a normal
// IPv4 network is kept.
func TestPrefixesFromAddrsFilters(t *testing.T) {
	mk := func(cidr string) net.Addr {
		ip, ipnet, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatalf("ParseCIDR(%q): %v", cidr, err)
		}
		ipnet.IP = ip
		return ipnet
	}
	got := prefixesFromAddrs([]net.Addr{
		mk("192.168.1.10/24"),               // kept
		mk("127.0.0.1/8"),                   // loopback, dropped
		mk("0.0.0.0/0"),                     // degenerate, dropped
		mk("10.0.0.5/4"),                    // too wide (ones < 8), dropped
		&net.IPAddr{IP: net.ParseIP("::1")}, // IPv6, dropped
	})
	want := []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	if len(got) != len(want) || (len(got) == 1 && got[0] != want[0]) {
		t.Fatalf("prefixesFromAddrs = %v, want %v", got, want)
	}
}

// TestLocalPrefixesConcurrentRefreshOnce verifies that a burst of concurrent
// readers on a cold cache triggers a single interface scan (the double-checked
// refresh under localPrefixRefreshMu), not one scan per reader.
func TestLocalPrefixesConcurrentRefreshOnce(t *testing.T) {
	orig := localPrefixesFunc
	var calls int32
	localPrefixesFunc = func() []netip.Prefix {
		atomic.AddInt32(&calls, 1)
		time.Sleep(5 * time.Millisecond) // widen the race window
		return []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	}
	resetLocalPrefixCache()
	t.Cleanup(func() {
		localPrefixesFunc = orig
		resetLocalPrefixCache()
	})

	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := localPrefixes(); len(got) != 1 {
				t.Errorf("localPrefixes() = %v, want one prefix", got)
			}
		}()
	}
	wg.Wait()
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("localPrefixesFunc called %d times under concurrency, want 1", got)
	}
}

func TestWarmManualDevicePortResolves(t *testing.T) {
	pdir := setSideloadDataDir(t)
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, pdir, "AAA.json", `{"manual":true,"model":"AppleTV11,1","name":"AppleTV","remotepairing_ip":"100.65.100.37","remotepairing_udid":"AAA"}`)

	calls := 0
	withTunnelProbe(t, func(context.Context, string, DiscoveryProgress) (uint16, *PairingServiceInfo, error) {
		calls++
		return 60001, &PairingServiceInfo{Port: 60001, Tunnel: true}, nil
	})

	dm := newDeviceManager()
	dm.WarmManualDevicePort("100.65.100.37")

	if calls != 1 {
		t.Fatalf("warm-up probed %d times, want 1", calls)
	}
	devices := dm.GetDevices()
	if len(devices) != 1 || devices[0].Port != 60001 {
		t.Fatalf("warm-up did not record the port: %+v", devices)
	}
}

func TestWarmManualDevicePortSkipsUnknownIP(t *testing.T) {
	withTunnelProbe(t, func(context.Context, string, DiscoveryProgress) (uint16, *PairingServiceInfo, error) {
		t.Fatal("must not probe an unknown device")
		return 0, nil, nil
	})
	dm := newDeviceManager()
	dm.WarmManualDevicePort("100.65.100.99") // no pairing file for this IP
}

// TestStartDeviceManagerLoadsManualDevicesWithZeroconfDisabled reproduces
// issue #261: with discovery off, saved manual-IP devices must be loaded at
// startup, not only after an explicit reload (Devices page or /api/reload).
func TestStartDeviceManagerLoadsManualDevicesWithZeroconfDisabled(t *testing.T) {
	pdir := setSideloadDataDir(t)
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, pdir, "AAA.json", `{"manual":true,"model":"AppleTV11,1","name":"AppleTV","remotepairing_ip":"100.65.100.37","remotepairing_udid":"AAA"}`)

	// Isolate the global manager and force discovery off for this test.
	previousConfig := app.Config
	app.Config = &app.Configuration{}
	app.Config.Zeroconf = false
	previousManager := deviceManager
	deviceManager = newDeviceManager()
	t.Cleanup(func() {
		deviceManager.Stop()
		deviceManager = previousManager
		app.Config = previousConfig
	})

	StartDeviceManager()

	dev, ok := deviceManager.GetDeviceByUDID("AAA")
	if !ok {
		t.Fatal("manual device not loaded at startup with zeroconf disabled")
	}
	if dev.IP != "100.65.100.37" || !dev.Manual {
		t.Fatalf("unexpected manual device: %+v", dev)
	}
}
