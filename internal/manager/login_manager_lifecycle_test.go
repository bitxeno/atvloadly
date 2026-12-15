package manager

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
)

func TestLoginWriteWithoutActiveProcess(t *testing.T) {
	mgr := &LoginManager{}
	mgr.Write([]byte("123456\n"))
}

func TestLoginWriteToActivePipe(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	defer func() { _ = writer.Close() }()

	mgr := &LoginManager{stdin: writer}
	mgr.Write([]byte("123456\n"))
	buf := make([]byte, len("123456\n"))
	if _, err := io.ReadFull(reader, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "123456\n" {
		t.Fatalf("wrong input: %q", buf)
	}
}

func TestLoginWriteConcurrentShutdown(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	mgr := &LoginManager{stdin: writer}

	var wg sync.WaitGroup
	for n := 0; n < 8; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				mgr.Write([]byte("x"))
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		mgr.stateMu.Lock()
		mgr.stdin = nil
		mgr.stateMu.Unlock()
		_ = writer.Close()
	}()
	wg.Wait()
	mgr.Write([]byte("late 2FA"))
}

func TestLoginConcurrentStartIsRejected(t *testing.T) {
	mgr := &LoginManager{}
	mgr.runMu.Lock()
	defer mgr.runMu.Unlock()
	err := mgr.Start(context.Background(), "user", "password")
	if err == nil || !strings.Contains(err.Error(), "already in progress") {
		t.Fatalf("expected busy error, got %v", err)
	}
}

// The login <MASKED_SECRET_001> is the first line on stdin, ahead of the 2FA code, and
// never reaches the command line. The fake engine reads one line for the
// <MASKED_SECRET_001> prompt and a second line for the 2FA prompt, mirroring plumesign.
func TestLoginSendsPasswordBeforeTwoFactorCode(t *testing.T) {
	previousConfig, previousSettings := app.Config, app.Settings
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	app.Settings = &app.SettingsConfiguration{}
	t.Cleanup(func() { app.Config, app.Settings = previousConfig, previousSettings })

	dir := t.TempDir()
	record := filepath.Join(dir, "args")
	stdinRecord := filepath.Join(dir, "stdin")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + record + "\n" +
		"IFS= read -r first\n" +
		"IFS= read -r second\n" +
		"printf '%s\\n%s\\n' \"$first\" \"$second\" > " + stdinRecord + "\n"
	if err := os.WriteFile(filepath.Join(dir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	mgr := NewLoginManager()
	done := make(chan error, 1)
	go func() {
		done <- mgr.Start(context.Background(), "user@example.com", "s3cret!")
	}()
	// The 2FA code arrives after the <MASKED_SECRET_001> line, like a user typing it in.
	deadline := time.Now().Add(5 * time.Second)
	for {
		mgr.stateMu.Lock()
		ready := mgr.stdin != nil
		mgr.stateMu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("login never opened its stdin pipe")
		}
		time.Sleep(10 * time.Millisecond)
	}
	mgr.Write([]byte("123456\n"))
	if err := <-done; err != nil {
		t.Fatalf("Start: %v", err)
	}

	argsData, err := os.ReadFile(record)
	if err != nil {
		t.Fatalf("the engine recorded no arguments: %v", err)
	}
	args := strings.Split(strings.TrimRight(string(argsData), "\n"), "\n")
	for _, arg := range args {
		if arg == "-p" || arg == "s3cret!" {
			t.Fatalf("the <MASKED_SECRET_001> reached the command line: %q", args)
		}
	}
	stdinData, err := os.ReadFile(stdinRecord)
	if err != nil {
		t.Fatalf("the engine read no stdin: %v", err)
	}
	if string(stdinData) != "s3cret!\n123456\n" {
		t.Fatalf("stdin lines = %q, want the <MASKED_SECRET_001> first, then the 2FA code", stdinData)
	}
}

func TestLoginCloseCancelsActiveAttempt(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	mgr := &LoginManager{cancel: cancel}
	mgr.Close()
	if ctx.Err() != context.Canceled {
		t.Fatalf("Close did not cancel active attempt: %v", ctx.Err())
	}
	mgr.Close()
}
