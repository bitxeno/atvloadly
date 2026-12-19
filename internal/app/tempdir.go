package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	tempDirName          = "tmp"
	plumesignTempDirName = "plumesign"
	signingWorkDirName   = "signing-work"
	internalTempDirName  = "internal"
)

// TempDir returns the application temporary root, <work_dir>/tmp. It returns
// an empty string before the configuration is loaded.
func TempDir() string {
	if Config == nil || Config.Server.DataDir == "" {
		return ""
	}
	return filepath.Join(Config.Server.DataDir, tempDirName)
}

// PlumesignTempDir returns <work_dir>/tmp/plumesign, the namespace of the
// signing engine temporary directories. It returns an empty string before the
// configuration is loaded.
func PlumesignTempDir() string {
	root := TempDir()
	if root == "" {
		return ""
	}
	return filepath.Join(root, plumesignTempDirName)
}

// SigningWorkspaceRoot returns <work_dir>/tmp/plumesign/signing-work, the
// private root of external certificate signing workspaces. It returns an empty
// string before the configuration is loaded.
func SigningWorkspaceRoot() string {
	root := PlumesignTempDir()
	if root == "" {
		return ""
	}
	return filepath.Join(root, signingWorkDirName)
}

// InternalTempDir returns <work_dir>/tmp/internal, the private namespace for
// temporary files created by atvloadly itself rather than uploads or the
// signing engine. It returns an empty string before the configuration is
// loaded.
func InternalTempDir() string {
	root := TempDir()
	if root == "" {
		return ""
	}
	return filepath.Join(root, internalTempDirName)
}

// EnsureTempDir creates <work_dir>/tmp when missing and verifies that the path
// is a directory.
func EnsureTempDir() (string, error) {
	dir := TempDir()
	if dir == "" {
		return "", errors.New("the temporary directory root is not configured")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create temporary directory root %s: %w", dir, err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("inspect temporary directory root %s: %w", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("temporary directory root %s is not a directory", dir)
	}
	return dir, nil
}

// EnsureInternalTempDir creates <work_dir>/tmp/internal when missing and
// verifies that the path is a directory.
func EnsureInternalTempDir() (string, error) {
	root, err := EnsureTempDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, internalTempDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create internal temporary directory %s: %w", dir, err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("inspect internal temporary directory %s: %w", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("internal temporary directory %s is not a directory", dir)
	}
	return dir, nil
}

// ConfigureProcessTempDir creates the temporary root and points TMPDIR, TMP
// and TEMP at it. Go reads TMPDIR on Unix and TMP then TEMP on Windows, while
// Rust also reads TMPDIR on Unix and TMP then TEMP on Windows.
func ConfigureProcessTempDir() (string, error) {
	dir, err := EnsureTempDir()
	if err != nil {
		return "", err
	}
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		if err := os.Setenv(key, dir); err != nil {
			return "", fmt.Errorf("set %s to temporary directory root %s: %w", key, dir, err)
		}
	}
	return dir, nil
}
