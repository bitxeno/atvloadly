package service

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/bitxeno/atvloadly/internal/app"
)

// resolveUploadFile returns the symlink-free path of a regular file directly
// inside the upload directory <work_dir>/tmp. Nested paths, including the
// plumesign namespace, are rejected.
func resolveUploadFile(path string) (string, error) {
	tempDir := app.TempDir()
	if tempDir == "" {
		return "", errors.New("the temporary directory root is not configured")
	}
	resolved, err := resolvePathWithin(path, tempDir)
	if err != nil {
		return "", err
	}
	root, err := filepath.EvalSymlinks(tempDir)
	if err != nil {
		return "", err
	}
	if filepath.Dir(resolved) != root {
		return "", errors.New("the file is not directly inside the upload directory")
	}
	return resolved, nil
}

// resolveUploadOrInstalledFile returns the symlink-free path of a regular file
// that is either directly inside the upload directory <work_dir>/tmp or
// anywhere inside the installed apps directory <work_dir>/ipa. Other paths
// below tmp, such as signing workspaces, are rejected.
func resolveUploadOrInstalledFile(path string) (string, error) {
	if app.Config == nil || app.Config.Server.DataDir == "" {
		return "", errors.New("the data directory is not configured")
	}
	dataDir := app.Config.Server.DataDir
	tempDir := filepath.Join(dataDir, "tmp")
	ipaDir := filepath.Join(dataDir, "ipa")
	resolved, err := resolvePathWithin(path, tempDir, ipaDir)
	if err != nil {
		return "", err
	}
	if root, err := filepath.EvalSymlinks(tempDir); err == nil && filepath.Dir(resolved) == root {
		return resolved, nil
	}
	if root, err := filepath.EvalSymlinks(ipaDir); err == nil && pathWithinRoot(root, resolved) {
		return resolved, nil
	}
	return "", errors.New("the file is outside the upload and installed app directories")
}

// pathWithinRoot reports whether path is strictly inside root. Both paths must
// already be absolute and symlink-free.
func pathWithinRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}
