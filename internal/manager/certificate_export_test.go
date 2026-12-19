package manager

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
)

// exportEngine puts a plumesign on PATH that writes a P12 to the -o path and
// records that path. With fail set it writes the file and then fails. It also
// records its arguments and stdin beside the path file.
func exportEngine(t *testing.T, fail bool) string {
	t.Helper()
	dir := t.TempDir()
	record := filepath.Join(dir, "paths")
	exit := "0"
	if fail {
		exit = "1"
	}
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > " + filepath.Join(dir, "args") + "\n" +
		"cat > " + filepath.Join(dir, "stdin") + "\n" +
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
	dataDir := t.TempDir()
	app.Config.Server.DataDir = dataDir
	app.Settings = &app.SettingsConfiguration{}
	t.Cleanup(func() { app.Config, app.Settings = previous, previousSettings })
	return filepath.Join(dataDir, "tmp", "internal")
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
	for _, path := range paths {
		if !strings.HasPrefix(path, tmp+string(os.PathSeparator)) {
			t.Fatalf("export path %q is outside %s", path, tmp)
		}
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Fatalf("temp folder holds %d entries after export, want none", len(left))
	}
}

// The P12 <MASKED_SECRET_001> travels on stdin and never reaches the command line.
func TestExportCertificateSendsPasswordOnStdin(t *testing.T) {
	setupExportTest(t)
	record := exportEngine(t, false)
	dir := filepath.Dir(record)

	if _, err := ExportCertificate("user@example.com", "secret"); err != nil {
		t.Fatalf("ExportCertificate: %v", err)
	}

	argsData, err := os.ReadFile(filepath.Join(dir, "args"))
	if err != nil {
		t.Fatalf("the engine recorded no arguments: %v", err)
	}
	args := strings.Split(strings.TrimRight(string(argsData), "\n"), "\n")
	if slices.Contains(args, "-p") || slices.Contains(args, "secret") {
		t.Fatalf("the <MASKED_SECRET_001> reached the command line: %q", args)
	}
	stdinData, err := os.ReadFile(filepath.Join(dir, "stdin"))
	if err != nil {
		t.Fatalf("the engine read no stdin: %v", err)
	}
	if string(stdinData) != "secret\n" {
		t.Fatalf("stdin = %q, want the P12 <MASKED_SECRET_001> and a newline", stdinData)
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
