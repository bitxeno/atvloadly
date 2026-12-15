package manager

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
)

// exportEngine puts a plumesign on PATH that writes a P12 to the -o path and
// records that path. With fail set it writes the file and then fails.
func exportEngine(t *testing.T, fail bool) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "paths")
	exit := "0"
	if fail {
		exit = "1"
	}
	script := "#!/bin/sh\n" +
		"while [ $# -gt 0 ]; do [ \"$1\" = -o ] && out=\"$2\"; shift; done\n" +
		"printf 'p12 data' > \"$out\"\n" +
		"echo \"$out\" >> " + record + "\n" +
		"exit " + exit + "\n"
	if err := os.WriteFile(filepath.Join(dir, "plumesign"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return record
}

func setupExportTest(t *testing.T) string {
	t.Helper()
	previous, previousSettings := app.Config, app.Settings
	app.Config = &app.Configuration{}
	app.Config.Server.DataDir = t.TempDir()
	app.Settings = &app.SettingsConfiguration{}
	t.Cleanup(func() { app.Config, app.Settings = previous, previousSettings })
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	return tmp
}

func TestExportCertificateUsesPrivateTempFolderAndCleansUp(t *testing.T) {
	tmp := setupExportTest(t)
	record := exportEngine(t, false)

	for i := 0; i < 2; i++ {
		content, err := ExportCertificate("user@example.com", "secret")
		if err != nil || string(content) != "p12 data" {
			t.Fatalf("ExportCertificate() = (%q, %v), want the exported file", content, err)
		}
	}
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	paths := strings.Fields(string(data))
	if len(paths) != 2 || paths[0] == paths[1] {
		t.Fatalf("export paths = %q, want a separate file per export", paths)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Fatalf("temp folder holds %d entries after export, want none", len(left))
	}
}

func TestExportCertificateRemovesFileWhenEngineFails(t *testing.T) {
	tmp := setupExportTest(t)
	exportEngine(t, true)

	if _, err := ExportCertificate("user@example.com", "secret"); err == nil {
		t.Fatal("ExportCertificate() succeeded, want the engine error")
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Fatalf("temp folder holds %d entries after a failed export, want none", len(left))
	}
}
