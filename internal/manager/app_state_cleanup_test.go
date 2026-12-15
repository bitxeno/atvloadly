package manager

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCleanupBackupStaging removes only the staging directories of the
// canceled app's bundle identifier.
func TestCleanupBackupStaging(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)

	staging := filepath.Join(xdg, "PlumeImpactor", "backups", ".staging")
	ours := filepath.Join(staging, "com.example.app-1234")
	other := filepath.Join(staging, "com.example.other-5678")
	if err := os.MkdirAll(ours, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ours, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}

	CleanupBackupStaging("com.example.app")

	if _, err := os.Stat(ours); !os.IsNotExist(err) {
		t.Fatalf("our staging dir still exists: %v", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("other app staging dir was removed: %v", err)
	}
}
