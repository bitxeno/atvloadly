package bootstrap

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestListenTarget(t *testing.T) {
	cases := []struct {
		listenAddr string
		port       int
		network    string
		address    string
	}{
		{"0.0.0.0", 9000, "tcp", "0.0.0.0:9000"},
		{"127.0.0.1", 80, "tcp", "127.0.0.1:80"},
		{"unix:/run/atvloadly/atvloadly.sock", 9000, "unix", "/run/atvloadly/atvloadly.sock"},
	}
	for _, tc := range cases {
		network, address := listenTarget(tc.listenAddr, tc.port)
		if network != tc.network || address != tc.address {
			t.Errorf("listenTarget(%q, %d) = %q, %q; want %q, %q",
				tc.listenAddr, tc.port, network, address, tc.network, tc.address)
		}
	}
}

func skipWithoutUnixSockets(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket file modes are not portable to Windows")
	}
}

// shortTempDir keeps socket paths under the ~104-byte sun_path limit, which
// t.TempDir() can exceed on macOS.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "atv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// A Unix socket listener accepts connections and is group-accessible.
func TestListenUnixSocket(t *testing.T) {
	skipWithoutUnixSockets(t)
	path := filepath.Join(shortTempDir(t), "s.sock")

	ln, err := listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != unixSocketMode {
		t.Fatalf("socket mode = %v, want socket with %v", info.Mode(), unixSocketMode)
	}

	accepted := make(chan error, 1)
	go func() {
		conn, err := ln.Accept()
		if err == nil {
			_ = conn.Close()
		}
		accepted <- err
	}()
	conn, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if err := <-accepted; err != nil {
		t.Fatal(err)
	}
}

// A socket left behind by an unclean exit is replaced.
func TestListenReplacesStaleSocket(t *testing.T) {
	skipWithoutUnixSockets(t)
	path := filepath.Join(shortTempDir(t), "s.sock")

	stale, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	// Leave the socket file behind, as a crash would.
	stale.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = stale.Close()
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("stale socket file missing: %v", err)
	}

	ln, err := listen("unix", path)
	if err != nil {
		t.Fatalf("listen over a stale socket: %v", err)
	}
	_ = ln.Close()
}

// A socket that another process still serves is never taken over.
func TestListenRefusesLiveSocket(t *testing.T) {
	skipWithoutUnixSockets(t)
	path := filepath.Join(shortTempDir(t), "s.sock")

	live, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = live.Close() }()

	if ln, err := listen("unix", path); err == nil {
		_ = ln.Close()
		t.Fatal("listen took over a socket that is still in use")
	}
}

// A regular file at the socket path is left untouched.
func TestListenRefusesRegularFile(t *testing.T) {
	skipWithoutUnixSockets(t)
	path := filepath.Join(shortTempDir(t), "not-a-socket")
	if err := os.WriteFile(path, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}

	if ln, err := listen("unix", path); err == nil {
		_ = ln.Close()
		t.Fatal("listen replaced a regular file")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "data" {
		t.Fatalf("regular file changed: %q, %v", data, err)
	}
}

func TestListenRefusesEmptyUnixPath(t *testing.T) {
	if ln, err := listen("unix", ""); err == nil {
		_ = ln.Close()
		t.Fatal("listen accepted an empty socket path")
	}
}
