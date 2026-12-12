//go:build linux

package manager

import (
	"context"
	"errors"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func TestAvahiHandshakeCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bus.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", "unix:path="+path)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	provider := newAvahiServerProvider()
	done := make(chan error, 1)
	go func() {
		_, err := provider.getContext(ctx)
		done <- err
	}()
	if err := listener.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	// Wait for the initial authentication byte before cancelling.
	// Accept alone does not establish that authentication has started.
	if err := conn.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var initial [1]byte
	if _, err := io.ReadFull(conn, initial[:]); err != nil {
		t.Fatalf("authentication did not start: %v", err)
	}
	if initial[0] != 0 {
		t.Fatalf("unexpected initial D-Bus authentication byte: %x", initial[0])
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled connection unexpectedly succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("D-Bus authentication blocked despite cancellation")
	}
	if _, err := provider.getContext(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
