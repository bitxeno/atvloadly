package manager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/exec"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/model"
)

// Timeouts for the app backup/restore commands. A data container is copied
// file by file over house_arrest, so a container of many small files (a
// gigabyte of caches, say) takes far longer than its size suggests: budget
// hours, not the minutes a signing run needs.
const (
	backupTimeout  = 3 * time.Hour
	restoreTimeout = 3 * time.Hour
)

// appDeviceArgs builds the --ip/--port/--udid options of an `app` subcommand.
// They belong to the subcommand, not the top-level command, so the caller must
// place them AFTER `app <backup|restore>`. These commands only speak
// RSD, so a device without an IP and tunnel port cannot be used and reports a
// clear error.
func appDeviceArgs(dev *model.Device) ([]string, error) {
	if dev == nil {
		return nil, fmt.Errorf("device not found")
	}
	if dev.IP == "" || dev.Port == 0 {
		return nil, fmt.Errorf("device %s is not reachable over RSD (missing IP or tunnel port)", dev.Name)
	}
	args := []string{"--ip", dev.IP, "--port", fmt.Sprintf("%d", dev.Port)}
	if dev.UDID != "" {
		args = append(args, "--udid", dev.UDID)
	}
	return args, nil
}

// runAppCommandProgress runs one `plumesign app <sub>` command that reports
// progress: its stdout is scanned for PLUMESIGN_PROGRESS lines, forwarded to
// onProgress, and the remaining output is returned for error messages.
func runAppCommandProgress(ctx context.Context, args []string, timeout time.Duration, onProgress func(AppProgress)) (string, error) {
	scanner := newAppProgressScanner(onProgress)
	err := exec.CommandContext(ctx, "plumesign", args...).
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		WithTimeout(timeout).
		WithStdout(scanner).
		WithStderr(scanner).
		Run()
	scanner.flush()
	return scanner.Output(), err
}

// AppBackupDir returns the directory that holds the app's data-container
// backups: a "backup" directory beside the saved IPA. Keeping the backups with
// the record's IPA makes deleting the record remove them with the rest of the
// record's files.
func AppBackupDir(ipaPath string) string {
	return filepath.Join(filepath.Dir(ipaPath), "backup")
}

// BackupApp copies the app's data container to backupDir, replacing what is
// there. The user must close the app on the device first: house_arrest cannot
// read the container of a running app, and the backup dialog warns about this
// before the backup is attempted. App Group containers shared with widgets or
// extensions cannot be reached this way either. onProgress receives the
// progress events plumesign prints while it scans and copies the container
// (may be nil).
func BackupApp(ctx context.Context, dev *model.Device, bundleID, backupDir string, onProgress func(AppProgress)) error {
	deviceArgs, err := appDeviceArgs(dev)
	if err != nil {
		return err
	}
	// Subcommand first: --ip/--port/--udid are options of `app backup`.
	args := append([]string{"app", "backup"}, deviceArgs...)
	args = append(args, "--bundle-identifier", bundleID, "--output", backupDir, "--force")
	args = append(args, backupExcludeArgs()...)

	out, err := runAppCommandProgress(ctx, args, backupTimeout, onProgress)
	if err != nil {
		log.Err(err).Msgf("Error backing up app %s", bundleID)
		return appCommandError(out, err)
	}
	return nil
}

// RestoreApp uploads the data container in backupDir back into the app with
// bundleID, which must already be installed. --clean removes files that are
// not in the backup, so the container ends up exactly as backed up. onProgress
// receives the progress events plumesign prints while it cleans and copies
// the container (may be nil).
func RestoreApp(ctx context.Context, dev *model.Device, bundleID, backupDir string, onProgress func(AppProgress)) error {
	deviceArgs, err := appDeviceArgs(dev)
	if err != nil {
		return err
	}
	// Subcommand first: --ip/--port/--udid are options of `app restore`.
	args := append([]string{"app", "restore"}, deviceArgs...)
	args = append(args, "--bundle-identifier", bundleID, "--input", backupDir, "--clean")

	out, err := runAppCommandProgress(ctx, args, restoreTimeout, onProgress)
	if err != nil {
		log.Err(err).Msgf("Error restoring app %s", bundleID)
		return appCommandError(out, err)
	}
	return nil
}

// appCommandError returns the error to report for a failed `plumesign app ...`
// command. The command output is mostly its log lines (timestamps, modules),
// so only the engine's own "Error:" message is kept for the dialog.
func appCommandError(output string, err error) error {
	return errors.New(engineErrorSummary(output, err))
}

// CleanupBackupStaging removes the staging directory a canceled `app backup`
// left behind. plumesign copies into <data_path>/backups/.staging/<bundle>-<pid>
// and only removes it on an orderly error exit, which does not happen when
// the process is killed by a canceled context.
func CleanupBackupStaging(bundleID string) {
	stagingRoot := filepath.Join(app.SideloadDataDir(), "backups", ".staging")
	entries, err := os.ReadDir(stagingRoot)
	if err != nil {
		return
	}
	prefix := bundleID + "-"
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(stagingRoot, entry.Name())); err != nil {
			log.Err(err).Msgf("Failed to remove backup staging %s", entry.Name())
		}
	}
}
