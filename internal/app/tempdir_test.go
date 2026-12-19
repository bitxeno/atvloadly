package app

import (
	"os"
	"path/filepath"
	"testing"
)

func setupTempDirConfig(t *testing.T) string {
	t.Helper()
	previous := Config
	dataDir := t.TempDir()
	Config = &Configuration{}
	Config.Server.DataDir = dataDir
	t.Cleanup(func() { Config = previous })
	return dataDir
}

func TestTempDirectoryLayout(t *testing.T) {
	dataDir := setupTempDirConfig(t)
	tmp := filepath.Join(dataDir, "tmp")
	plumesign := filepath.Join(tmp, "plumesign")

	if got := TempDir(); got != tmp {
		t.Fatalf("TempDir() = %q, want %q", got, tmp)
	}
	if got := PlumesignTempDir(); got != plumesign {
		t.Fatalf("PlumesignTempDir() = %q, want %q", got, plumesign)
	}
	if got, want := SigningWorkspaceRoot(), filepath.Join(plumesign, "signing-work"); got != want {
		t.Fatalf("SigningWorkspaceRoot() = %q, want %q", got, want)
	}
	if got, want := InternalTempDir(), filepath.Join(tmp, "internal"); got != want {
		t.Fatalf("InternalTempDir() = %q, want %q", got, want)
	}
}

func TestTempDirectoryPathsWithoutConfig(t *testing.T) {
	previous := Config
	Config = nil
	t.Cleanup(func() { Config = previous })

	if got := TempDir(); got != "" {
		t.Fatalf("TempDir() = %q, want empty", got)
	}
	if got := PlumesignTempDir(); got != "" {
		t.Fatalf("PlumesignTempDir() = %q, want empty", got)
	}
	if got := SigningWorkspaceRoot(); got != "" {
		t.Fatalf("SigningWorkspaceRoot() = %q, want empty", got)
	}
	if got := InternalTempDir(); got != "" {
		t.Fatalf("InternalTempDir() = %q, want empty", got)
	}
	if _, err := EnsureTempDir(); err == nil {
		t.Fatal("EnsureTempDir() succeeded without configuration")
	}
}

func TestEnsureTempDirCreatesPrivateRoot(t *testing.T) {
	dataDir := setupTempDirConfig(t)
	dir, err := EnsureTempDir()
	if err != nil {
		t.Fatalf("EnsureTempDir: %v", err)
	}
	if want := filepath.Join(dataDir, "tmp"); dir != want {
		t.Fatalf("EnsureTempDir() = %q, want %q", dir, want)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		t.Fatalf("%s mode = %v, want a 0700 directory", dir, info.Mode())
	}
	if _, err := EnsureTempDir(); err != nil {
		t.Fatalf("second EnsureTempDir: %v", err)
	}
	internal, err := EnsureInternalTempDir()
	if err != nil {
		t.Fatalf("EnsureInternalTempDir: %v", err)
	}
	if want := filepath.Join(dir, "internal"); internal != want {
		t.Fatalf("EnsureInternalTempDir() = %q, want %q", internal, want)
	}
	internalInfo, err := os.Stat(internal)
	if err != nil {
		t.Fatal(err)
	}
	if !internalInfo.IsDir() || internalInfo.Mode().Perm() != 0o700 {
		t.Fatalf("%s mode = %v, want a 0700 directory", internal, internalInfo.Mode())
	}
}

func TestConfigureProcessTempDirSetsAllVariables(t *testing.T) {
	dataDir := setupTempDirConfig(t)
	t.Setenv("TMPDIR", "/shared-tmp")
	t.Setenv("TMP", "/shared-tmp")
	t.Setenv("TEMP", "/shared-tmp")

	dir, err := ConfigureProcessTempDir()
	if err != nil {
		t.Fatalf("ConfigureProcessTempDir: %v", err)
	}
	want := filepath.Join(dataDir, "tmp")
	if dir != want {
		t.Fatalf("ConfigureProcessTempDir() = %q, want %q", dir, want)
	}
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}
