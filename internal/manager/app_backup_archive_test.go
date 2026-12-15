package manager

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestPackAndExtractBackupArchive(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "Library", "Caches"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "Library", "Caches", "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(src, "Documents"), 0o755); err != nil {
		t.Fatal(err)
	}

	zipPath := filepath.Join(t.TempDir(), "backup.zip")
	if err := PackBackupDir(context.Background(), src, zipPath); err != nil {
		t.Fatalf("PackBackupDir: %v", err)
	}
	if _, err := zip.OpenReader(zipPath); err != nil {
		t.Fatalf("created archive is not a zip: %v", err)
	}

	dst := t.TempDir()
	if err := ExtractBackupArchive(context.Background(), zipPath, dst); err != nil {
		t.Fatalf("ExtractBackupArchive: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "Library", "Caches", "a.txt"))
	if err != nil || string(got) != "hello" {
		t.Fatalf("extracted file = %q err=%v", got, err)
	}
	if fi, err := os.Stat(filepath.Join(dst, "Documents")); err != nil || !fi.IsDir() {
		t.Fatalf("empty directory not restored: %v", err)
	}
}

func TestNewBackupArchiveNameAvoidsCollision(t *testing.T) {
	dir := t.TempDir()
	first := NewBackupArchiveName(dir)
	if filepath.Ext(first) != ".zip" {
		t.Fatalf("name = %q, want .zip", first)
	}
	if err := os.WriteFile(filepath.Join(dir, first), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	second := NewBackupArchiveName(dir)
	if second == first {
		t.Fatalf("second name = %q, same as first", second)
	}
}
