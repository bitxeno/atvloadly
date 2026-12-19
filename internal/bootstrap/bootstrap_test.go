package bootstrap

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/signing"
)

func TestInitSigningUsesUnifiedTempDirectory(t *testing.T) {
	previous := app.Config
	dataDir := t.TempDir()
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = dataDir
	app.Config.Signing.KeyFile = filepath.Join(dataDir, "keys", "signing-identity.key")
	t.Cleanup(func() {
		signing.Configure("", "")
		app.Config = previous
	})

	legacy := filepath.Join(dataDir, "signing-work", "ws-old")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "private-key.pem"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	staleAppleID := filepath.Join(dataDir, "tmp", "plumesign", "appleid-old")
	if err := os.MkdirAll(staleAppleID, 0o700); err != nil {
		t.Fatal(err)
	}

	initSigning(app.Config)

	for _, path := range []string{filepath.Dir(legacy), staleAppleID} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Errorf("stale directory %s still exists: %v", path, err)
		}
	}

	ws, err := signing.NewWorkspace()
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	defer func() {
		if err := ws.Close(); err != nil {
			t.Errorf("Close workspace: %v", err)
		}
	}()

	wantRoot := filepath.Join(dataDir, "tmp", "plumesign", "signing-work")
	if filepath.Dir(ws.Dir) != wantRoot {
		t.Fatalf("workspace %s is not directly below %s", ws.Dir, wantRoot)
	}
	if want := filepath.Join(ws.Dir, "tmp"); ws.TempDir != want {
		t.Fatalf("workspace temp dir = %s, want %s", ws.TempDir, want)
	}
}
