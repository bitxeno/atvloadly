package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
)

func TestCleanTempFilesKeepsOtherPlumeStageFiles(t *testing.T) {
	dataDir := t.TempDir()
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = dataDir

	tempDir := filepath.Join(dataDir, "tmp")
	if err := os.MkdirAll(tempDir, 0o755); err != nil {
		t.Fatalf("mkdir tmp dir: %v", err)
	}
	uploaded := filepath.Join(tempDir, "app.ipa")
	if err := os.WriteFile(uploaded, []byte("ipa"), 0o644); err != nil {
		t.Fatalf("write %s: %v", uploaded, err)
	}

	// This directory represents a different plumesign process that is still
	// running. CleanTempFiles must never remove staging it does not own.
	stageDir := filepath.Join(tempDir, "plumesign", "signing-work", "ws-other", "tmp")
	if err := os.MkdirAll(stageDir, 0o700); err != nil {
		t.Fatalf("mkdir plume stage dir: %v", err)
	}
	stage := filepath.Join(stageDir, "plume_stage_atvloadly_concurrent")
	if err := os.WriteFile(stage, []byte("stage"), 0o600); err != nil {
		t.Fatalf("write plume stage: %v", err)
	}

	ins := &InstallManager{}
	ins.CleanTempFiles(uploaded)

	if _, err := os.Stat(uploaded); !os.IsNotExist(err) {
		t.Fatalf("uploaded file still exists: %v", err)
	}
	if _, err := os.Stat(stage); err != nil {
		t.Fatalf("another install's stage dir was removed: %v", err)
	}
}

func TestAppleIDRunEnvUsesPrivateTempDir(t *testing.T) {
	base := []string{
		"HOME=/shared-home",
		"TMPDIR=/shared-tmp",
		"TMP=/shared-tmp",
		"TEMP=/shared-tmp",
		"PATH=/usr/bin",
	}
	tempRoot := filepath.Join(t.TempDir(), "tmp", "plumesign")

	env, tempDir, err := appleIDRunEnv(base, tempRoot)
	if err != nil {
		t.Fatalf("appleIDRunEnv: %v", err)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	info, err := os.Stat(tempDir)
	if err != nil {
		t.Fatalf("private temp dir missing: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("private temp path is not a directory: %s", tempDir)
	}
	if filepath.Dir(tempDir) != tempRoot {
		t.Fatalf("private temp dir = %s, want a child of %s", tempDir, tempRoot)
	}
	if !strings.HasPrefix(filepath.Base(tempDir), appleIDTempPrefix) {
		t.Fatalf("private temp dir name = %q, want prefix %q", filepath.Base(tempDir), appleIDTempPrefix)
	}

	values := make(map[string][]string)
	for _, kv := range env {
		key, value, ok := strings.Cut(kv, "=")
		if ok {
			values[key] = append(values[key], value)
		}
	}

	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		if got := values[key]; len(got) != 1 || got[0] != tempDir {
			t.Fatalf("%s = %v, want only %q", key, got, tempDir)
		}
	}
	if got := values["HOME"]; len(got) != 1 || got[0] != "/shared-home" {
		t.Fatalf("HOME = %v, want shared Apple ID home", got)
	}
}

func TestAppleIDRunEnvRejectsMissingTempRoot(t *testing.T) {
	if _, _, err := appleIDRunEnv(nil, ""); err == nil {
		t.Fatal("appleIDRunEnv accepted an empty temporary root")
	}
}

func TestRecoverAppleIDTempDirsRemovesOnlyStaleRuns(t *testing.T) {
	previous := app.Config
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	t.Cleanup(func() { app.Config = previous })

	root := app.PlumesignTempDir()
	stale := filepath.Join(root, "appleid-stale")
	if err := os.MkdirAll(stale, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stale, "private-key.pem"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(root, "signing-work", "ws-live")
	if err := os.MkdirAll(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(root, "other")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep")
	if err := os.WriteFile(keep, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "appleid-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}

	removed, err := RecoverAppleIDTempDirs()
	if err != nil {
		t.Fatalf("RecoverAppleIDTempDirs: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale Apple ID temp directory still exists: %v", err)
	}
	for _, path := range []string{workspace, other, keep, link} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("%s was removed: %v", path, err)
		}
	}
}

func TestRecoverAppleIDTempDirsWithoutRoot(t *testing.T) {
	previous := app.Config
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	t.Cleanup(func() { app.Config = previous })

	removed, err := RecoverAppleIDTempDirs()
	if err != nil || removed != 0 {
		t.Fatalf("RecoverAppleIDTempDirs = %d, %v; want 0, nil", removed, err)
	}
}
