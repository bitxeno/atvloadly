package manager

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// NewBackupArchiveName returns an unused archive file name in dir. Backup
// names are derived from the current time so several backups of the same app
// can coexist in its backup directory.
func NewBackupArchiveName(dir string) string {
	stamp := time.Now().Format("20060102-150405")
	name := "backup-" + stamp + ".zip"
	for i := 1; ; i++ {
		if _, err := os.Stat(filepath.Join(dir, name)); os.IsNotExist(err) {
			return name
		}
		name = fmt.Sprintf("backup-%s-%d.zip", stamp, i)
	}
}

// PackBackupDir archives the data-container tree in srcDir into the zip file
// archivePath. Entries are stored (not compressed): the container is mostly
// already-compressed media, and storing keeps packing fast.
func PackBackupDir(ctx context.Context, srcDir, archivePath string) error {
	out, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)

	walkErr := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if d.IsDir() {
			name += "/"
		}
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = name
		hdr.Method = zip.Store
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if walkErr == nil {
		walkErr = zw.Close()
	} else {
		_ = zw.Close()
	}
	if walkErr == nil {
		walkErr = out.Close()
	} else {
		_ = out.Close()
	}
	if walkErr != nil {
		_ = os.Remove(archivePath)
		return walkErr
	}
	return nil
}

// ExtractBackupArchive unpacks the zip file archivePath into dstDir, which
// must exist. Entry paths are checked to stay inside dstDir.
func ExtractBackupArchive(ctx context.Context, archivePath, dstDir string) error {
	r, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()

	cleanDst := filepath.Clean(dstDir)
	prefix := cleanDst + string(os.PathSeparator)
	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := filepath.FromSlash(f.Name)
		if name == "" || name == "." {
			continue
		}
		target := filepath.Join(cleanDst, name)
		if target != cleanDst && !strings.HasPrefix(target, prefix) {
			return fmt.Errorf("invalid backup entry %q", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		perm := f.Mode().Perm()
		if perm == 0 {
			perm = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			_ = rc.Close()
			return err
		}
		_, copyErr := io.Copy(out, rc)
		closeErr := out.Close()
		_ = rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
