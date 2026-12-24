package ipa

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestParseFile(t *testing.T) {
	ipaPath := filepath.Join(t.TempDir(), "fixture.ipa")
	writeFixtureIPA(t, ipaPath)

	parsed, err := ParseFile(ipaPath)
	if err != nil {
		t.Fatalf("ParseFile returned error: %v", err)
	}
	if parsed.Name() != "Fixture TV" {
		t.Fatalf("Name() = %q, want %q", parsed.Name(), "Fixture TV")
	}
	if parsed.Identifier() != "com.example.fixture" {
		t.Fatalf("Identifier() = %q, want %q", parsed.Identifier(), "com.example.fixture")
	}
	if parsed.Version() != "1.2.3" {
		t.Fatalf("Version() = %q, want %q", parsed.Version(), "1.2.3")
	}
	if got := parsed.Platforms(); !reflect.DeepEqual(got, []string{"AppleTVOS"}) {
		t.Fatalf("Platforms() = %v, want [AppleTVOS]", got)
	}

	icon := parsed.Icon()
	if icon == nil {
		t.Fatal("Icon() returned nil")
	}
	if got := icon.Bounds(); got.Dx() != 120 || got.Dy() != 120 {
		t.Fatalf("icon bounds = %v, want 120x120", got)
	}
}

func TestParseFileReturnsErrorForMissingFile(t *testing.T) {
	_, err := ParseFile(filepath.Join(t.TempDir(), "missing.ipa"))
	if err == nil {
		t.Fatal("ParseFile returned nil error for a missing file")
	}
}

func TestParseFileIgnoresNestedApp(t *testing.T) {
	ipaPath := filepath.Join(t.TempDir(), "fixture.ipa")
	writeFixtureIPA(t, ipaPath, "Payload/Fixture.app/Watch/Companion.app")

	parsed, err := ParseFile(ipaPath)
	if err != nil {
		t.Fatalf("ParseFile returned error: %v", err)
	}
	if parsed.Identifier() != "com.example.fixture" {
		t.Fatalf("Identifier() = %q, want %q", parsed.Identifier(), "com.example.fixture")
	}
	if got := parsed.Icon().Bounds().Dx(); got != 120 {
		t.Fatalf("icon width = %d, want 120", got)
	}
}

// writeFixtureIPA writes an IPA with one app. Each of nestedDirs gets another
// app with its own identifier and a larger icon.
func writeFixtureIPA(t *testing.T, ipaPath string, nestedDirs ...string) {
	t.Helper()

	file, err := os.Create(ipaPath)
	if err != nil {
		t.Fatalf("create fixture IPA: %v", err)
	}

	archive := zip.NewWriter(file)
	writeFixtureApp(t, archive, "Payload/Fixture.app/", fixtureInfoPlist, "AppIcon60x60@2x.png", 120)
	for _, dir := range nestedDirs {
		plist := strings.Replace(fixtureInfoPlist, "com.example.fixture", "com.example.fixture.nested", 1)
		writeFixtureApp(t, archive, dir+"/", plist, "AppIcon100x100@2x.png", 200)
	}

	if err := archive.Close(); err != nil {
		t.Fatalf("close IPA archive: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close IPA file: %v", err)
	}
}

func writeFixtureApp(t *testing.T, archive *zip.Writer, dir, infoPlist, iconName string, iconSize int) {
	t.Helper()

	plistFile, err := archive.Create(dir + "Info.plist")
	if err != nil {
		t.Fatalf("create Info.plist: %v", err)
	}
	if _, err := io.WriteString(plistFile, infoPlist); err != nil {
		t.Fatalf("write Info.plist: %v", err)
	}

	iconFile, err := archive.Create(dir + iconName)
	if err != nil {
		t.Fatalf("create icon: %v", err)
	}
	if err := png.Encode(iconFile, image.NewRGBA(image.Rect(0, 0, iconSize, iconSize))); err != nil {
		t.Fatalf("write icon: %v", err)
	}
}

const fixtureInfoPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>CFBundleDisplayName</key><string>Fixture TV</string>
  <key>CFBundleIdentifier</key><string>com.example.fixture</string>
  <key>CFBundleShortVersionString</key><string>1.2.3</string>
  <key>CFBundleVersion</key><string>123</string>
  <key>CFBundleSupportedPlatforms</key><array><string>AppleTVOS</string></array>
</dict></plist>`

func TestParseIconAssetsDoesNotCacheCatalogInMemory(t *testing.T) {
	const indexOffset = 16 << 20
	catalog := make([]byte, indexOffset+12)
	copy(catalog, "BOMStore")
	binary.BigEndian.PutUint32(catalog[8:12], 1)
	binary.BigEndian.PutUint32(catalog[16:20], indexOffset)
	binary.BigEndian.PutUint32(catalog[20:24], 12)
	binary.BigEndian.PutUint32(catalog[24:28], 512)
	binary.BigEndian.PutUint32(catalog[28:32], 4)
	binary.BigEndian.PutUint32(catalog[indexOffset:indexOffset+4], 1)

	var compressed bytes.Buffer
	archive := zip.NewWriter(&compressed)
	entry, err := archive.Create("Payload/Fixture.app/Assets.car")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(catalog); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(compressed.Bytes()), int64(compressed.Len()))
	if err != nil {
		t.Fatal(err)
	}

	// This empty catalog forces a seek to the late BOM index without decoding pixels.
	tempDir := t.TempDir()
	t.Setenv("TMPDIR", tempDir)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, err = parseIconAssets(reader.File[0])
	runtime.ReadMemStats(&after)
	if err == nil || err.Error() != "icon not found" {
		t.Fatalf("parseIconAssets() error = %v, want icon not found", err)
	}
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > indexOffset/2 {
		t.Fatalf("allocated %d bytes reading a %d-byte catalog prefix", allocated, indexOffset)
	}
	files, err := os.ReadDir(tempDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Fatalf("catalog cache was not removed: %v", files)
	}
}
