package bootstrap

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strings"
	"time"
)

// A listen address of "unix:/path/to.sock" serves on a Unix socket, so a
// reverse proxy on the same host needs no TCP port.
const unixSocketPrefix = "unix:"

// Owner and group can connect.
const unixSocketMode fs.FileMode = 0o660

// listenTarget returns the net.Listen network and address for the configured
// listen address and port.
func listenTarget(listenAddr string, port int) (network, address string) {
	if path, ok := strings.CutPrefix(listenAddr, unixSocketPrefix); ok {
		return "unix", path
	}
	return "tcp", fmt.Sprintf("%s:%d", listenAddr, port)
}

// listen opens the web listener. For a Unix socket it removes a stale socket
// left by a crash first, but never a socket that is still in use or a file
// that isn't a socket.
func listen(network, address string) (net.Listener, error) {
	if network != "unix" {
		return net.Listen(network, address)
	}
	if address == "" {
		return nil, errors.New("listen address unix: needs a socket path")
	}
	if err := removeStaleSocket(address); err != nil {
		return nil, err
	}
	listener, err := net.Listen("unix", address)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(address, unixSocketMode); err != nil {
		_ = listener.Close()
		return nil, err
	}
	return listener, nil
}

func removeStaleSocket(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSocket == 0 {
		return fmt.Errorf("refusing to replace %s: it exists and is not a socket", path)
	}
	if conn, err := net.DialTimeout("unix", path, 500*time.Millisecond); err == nil {
		_ = conn.Close()
		return fmt.Errorf("%s is in use by another process", path)
	}
	return os.Remove(path)
}
