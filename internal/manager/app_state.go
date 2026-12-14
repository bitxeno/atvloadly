package manager

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/exec"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/model"
)

// Timeouts for the app backup/restore commands. Copying a data container can
// be slow on a large app; the commands themselves are quick compared to a
// signing run.
const (
	backupTimeout        = 30 * time.Minute
	uninstallTimeout     = 5 * time.Minute
	restoreTimeout       = 30 * time.Minute
	appCapabilityTimeout = 30 * time.Second
)

// appCapabilities caches the subcommands of the installed plumesign so the
// probe runs at most once per process.
var appCapabilities struct {
	mu        sync.Mutex
	probed    bool
	backup    bool
	uninstall bool
	restore   bool
}

// AppSwapSupported reports whether the installed plumesign can back up, uninstall
// and restore an app's data container (the primitives the app swapper is built
// on). It probes `plumesign app --help` once and caches the result, so an older
// plumesign without these subcommands hides the UI buttons instead of failing
// on click.
func AppSwapSupported() bool {
	appCapabilities.mu.Lock()
	defer appCapabilities.mu.Unlock()
	if !appCapabilities.probed {
		appCapabilities.backup, appCapabilities.uninstall, appCapabilities.restore = probeAppCapabilities()
		appCapabilities.probed = true
	}
	return appCapabilities.backup && appCapabilities.uninstall && appCapabilities.restore
}

func probeAppCapabilities() (backup, uninstall, restore bool) {
	out, err := exec.NewCommand("plumesign", "app", "--help").
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		WithTimeout(appCapabilityTimeout).
		CombinedOutput()
	if err != nil {
		log.Err(err).Msg("Failed to probe plumesign app subcommands")
		return false, false, false
	}
	help := string(out)
	return strings.Contains(help, "backup"), strings.Contains(help, "uninstall"), strings.Contains(help, "restore")
}

// appDeviceArgs builds the --ip/--port/--udid options of an `app` subcommand.
// They belong to the subcommand, not the top-level command, so the caller must
// place them AFTER `app <backup|uninstall|restore>`. These commands only speak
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

// runAppCommand runs one `plumesign app <sub>` command and returns its combined
// output for error reporting.
func runAppCommand(ctx context.Context, args []string, timeout time.Duration) (string, error) {
	out, err := exec.CommandContext(ctx, "plumesign", args...).
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		WithTimeout(timeout).
		CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// AppBackupDir returns the directory that holds app's data-container backup
// for the swapper: a "backup" directory beside the saved IPA. Keeping the
// backup with the record's IPA makes deleting the record remove its backup
// with the rest of the record's files.
func AppBackupDir(ipaPath string) string {
	return filepath.Join(filepath.Dir(ipaPath), "backup")
}

// BackupApp copies the app's data container to backupDir, overwriting a
// previous backup of the same app. The user must close the app on the device
// first: house_arrest cannot read the container of a running app, and the
// deactivation dialogs warn about this before the backup is attempted. App
// Group containers shared with widgets or extensions cannot be reached this
// way either.
func BackupApp(ctx context.Context, dev *model.Device, bundleID, backupDir string) error {
	deviceArgs, err := appDeviceArgs(dev)
	if err != nil {
		return err
	}
	// Subcommand first: --ip/--port/--udid are options of `app backup`.
	args := append([]string{"app", "backup"}, deviceArgs...)
	args = append(args, "--bundle-identifier", bundleID, "--output", backupDir, "--force")

	out, err := runAppCommand(ctx, args, backupTimeout)
	if err != nil {
		log.Err(err).Msgf("Error backing up app %s", bundleID)
		return fmt.Errorf("%s: %w", out, err)
	}
	return nil
}

// UninstallApp removes the app with bundleID from the device, freeing the free
// Apple ID signing slot it held. The app's data container goes with it, so the
// caller must have backed the app up first.
func UninstallApp(ctx context.Context, dev *model.Device, bundleID string) error {
	deviceArgs, err := appDeviceArgs(dev)
	if err != nil {
		return err
	}
	// Subcommand first: --ip/--port/--udid are options of `app uninstall`.
	args := append([]string{"app", "uninstall"}, deviceArgs...)
	args = append(args, "--bundle-identifier", bundleID)

	out, err := runAppCommand(ctx, args, uninstallTimeout)
	if err != nil {
		log.Err(err).Msgf("Error uninstalling app %s", bundleID)
		return fmt.Errorf("%s: %w", out, err)
	}
	return nil
}

// RestoreApp uploads the data container in backupDir back into the app with
// bundleID, which must already be installed. --clean removes files that are
// not in the backup, so the container ends up exactly as backed up.
func RestoreApp(ctx context.Context, dev *model.Device, bundleID, backupDir string) error {
	deviceArgs, err := appDeviceArgs(dev)
	if err != nil {
		return err
	}
	// Subcommand first: --ip/--port/--udid are options of `app restore`.
	args := append([]string{"app", "restore"}, deviceArgs...)
	args = append(args, "--bundle-identifier", bundleID, "--input", backupDir, "--clean")

	out, err := runAppCommand(ctx, args, restoreTimeout)
	if err != nil {
		log.Err(err).Msgf("Error restoring app %s", bundleID)
		return fmt.Errorf("%s: %w", out, err)
	}
	return nil
}
