package manager

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/exec"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/model"
)

// Timeouts for the app-state commands. Signing and re-installing an app to
// activate it takes as long as an install; reading state or removing profiles
// is quick.
const (
	appStateTimeout      = time.Minute
	deactivateTimeout    = 5 * time.Minute
	activateTimeout      = installTimeout
	appCapabilityTimeout = 30 * time.Second
)

// AppState is what `plumesign app state --json` reports about one installed app.
type AppState struct {
	Installed   bool `json:"installed"`
	Deactivated bool `json:"deactivated"`
}

// appCapabilities caches the subcommands of the installed plumesign so the
// probe runs at most once per process.
var appCapabilities struct {
	mu         sync.Mutex
	probed     bool
	deactivate bool
	activate   bool
}

// AppStateSupported reports whether the installed plumesign can deactivate and
// activate an app. It probes `plumesign app --help` once and caches the result,
// so an older plumesign without these subcommands hides the UI buttons instead
// of failing on click.
func AppStateSupported() bool {
	appCapabilities.mu.Lock()
	defer appCapabilities.mu.Unlock()
	if !appCapabilities.probed {
		appCapabilities.deactivate, appCapabilities.activate = probeAppCapabilities()
		appCapabilities.probed = true
	}
	return appCapabilities.deactivate && appCapabilities.activate
}

func probeAppCapabilities() (deactivate, activate bool) {
	out, err := exec.NewCommand("plumesign", "app", "--help").
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		WithTimeout(appCapabilityTimeout).
		CombinedOutput()
	if err != nil {
		log.Err(err).Msg("Failed to probe plumesign app subcommands")
		return false, false
	}
	help := string(out)
	return strings.Contains(help, "deactivate"), strings.Contains(help, "activate")
}

// appStateDeviceArgs builds the --ip/--port/--udid options of an `app`
// subcommand. They belong to the subcommand, not the top-level command, so the
// caller must place them AFTER `app <state|deactivate|activate>`. These commands
// only speak RSD, so a device without an IP and tunnel port cannot be used and
// reports a clear error.
func appStateDeviceArgs(dev *model.Device) ([]string, error) {
	if dev == nil {
		return nil, fmt.Errorf("device not found")
	}
	if dev.IP == "" || dev.Port == 0 {
		return nil, fmt.Errorf("device %s is not reachable over RSD (missing IP or tunnel port)", dev.Name)
	}
	args := []string{"--ip", dev.IP, "--port", strconv.Itoa(int(dev.Port))}
	if dev.UDID != "" {
		args = append(args, "--udid", dev.UDID)
	}
	return args, nil
}

// GetAppState reads whether the app with bundleID is installed and deactivated.
func GetAppState(ctx context.Context, dev *model.Device, bundleID string) (*AppState, error) {
	deviceArgs, err := appStateDeviceArgs(dev)
	if err != nil {
		return nil, err
	}
	// Subcommand first: --ip/--port/--udid are options of `app state`.
	args := append([]string{"app", "state"}, deviceArgs...)
	args = append(args, "--bundle-identifier", bundleID, "--json")

	out, err := exec.CommandContext(ctx, "plumesign", args...).
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		WithTimeout(appStateTimeout).
		Output()
	if err != nil {
		log.Err(err).Msgf("Error reading app state for %s", bundleID)
		return nil, err
	}

	var state AppState
	if err := json.Unmarshal(out, &state); err != nil {
		return nil, fmt.Errorf("parse app state: %w", err)
	}
	return &state, nil
}

// DeactivateApp removes the provisioning profiles of the app with bundleID so
// the account frees the signing slot it held. The app and its data stay on the
// device but it cannot open until it is activated. protect lists bundle
// identifiers whose profiles must never be removed, so a profile shared with
// another installed app is kept.
func DeactivateApp(ctx context.Context, dev *model.Device, bundleID string, protect []string) error {
	deviceArgs, err := appStateDeviceArgs(dev)
	if err != nil {
		return err
	}
	// Subcommand first: --ip/--port/--udid are options of `app deactivate`.
	args := append([]string{"app", "deactivate"}, deviceArgs...)
	args = append(args, "--bundle-identifier", bundleID)
	for _, id := range protect {
		if id != "" && id != bundleID {
			args = append(args, "--protect", id)
		}
	}

	out, err := exec.CommandContext(ctx, "plumesign", args...).
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		WithTimeout(deactivateTimeout).
		CombinedOutput()
	if err != nil {
		log.Err(err).Msgf("Error deactivating app %s", bundleID)
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

// ActivateApp signs the local package again and installs its profiles,
// re-activating a deactivated app. packagePath is the local .ipa/.app of the
// record; nothing is downloaded. account is the Apple ID to sign with.
// revokeSerial authorizes revoking one certificate when the account is at its
// signing-certificate limit, with the same one-shot semantics as `sign`. The
// engine output is streamed to output so the caller can classify a
// certificate-limit stop from the log.
func ActivateApp(ctx context.Context, dev *model.Device, bundleID, packagePath, account, revokeSerial string, output io.Writer) error {
	deviceArgs, err := appStateDeviceArgs(dev)
	if err != nil {
		return err
	}
	// Subcommand first: --ip/--port/--udid are options of `app activate`.
	args := append([]string{"app", "activate"}, deviceArgs...)
	args = append(args,
		"--bundle-identifier", bundleID,
		"--package", packagePath,
	)
	if account != "" {
		args = append(args, "-u", account)
	}
	if revokeSerial != "" {
		args = append(args, "--revoke-certificate", revokeSerial)
	}
	if output == nil {
		output = io.Discard
	}

	cmd := exec.CommandContext(ctx, "plumesign", args...).
		WithDir(app.Config.Server.DataDir).
		WithEnv(GetRunEnvs()).
		WithTimeout(activateTimeout).
		WithStdout(output).
		WithStderr(output)
	if err := cmd.Run(); err != nil {
		log.Err(err).Msgf("Error activating app %s", bundleID)
		return err
	}
	return nil
}
