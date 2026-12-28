package manager

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	execx "github.com/bitxeno/atvloadly/internal/exec"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/bitxeno/atvloadly/internal/utils"
	"github.com/gookit/event"
)

var ErrAccountInvalid = errors.New("account invalid")

// ErrCertificateResetRequired marks an Apple ID installation that stopped
// because the account holds as many signing certificates as Apple allows and
// revoking one was not authorized. The engine revoked nothing; a user has to
// pick a certificate on the install page first.
var ErrCertificateResetRequired = errors.New("certificate reset required")

// installTimeout bounds one signing engine run. Large tvOS apps can take
// longer than 30 minutes to sign and install.
const installTimeout = 60 * time.Minute

// installRetryWait is the delay before the single retry after a failed install.
var installRetryWait = 30 * time.Second

// The device may still be processing this installation after the engine exits.
var errDeviceInstallTimeout = fmt.Errorf("%w: IPA upload reached 100%%, timed out waiting for the device to confirm installation", execx.ErrCommandTimeout)

// maxCapturedOutput bounds the engine output kept in memory for one
// installation; older output is dropped and replaced by a truncation marker.
const maxCapturedOutput = 4 << 20

const outputTruncatedMarker = "[... earlier output truncated ...]\n"

const appleIDTempPrefix = "appleid-"

type InstallManager struct {
	quietMode bool

	outputStdout *outputWriter

	stdin io.WriteCloser

	cancel              context.CancelFunc
	em                  *event.Manager
	ProvisioningProfile *model.MobileProvisioningProfile
}

type InstallOptions struct {
	UDID       string
	IP         string
	Port       uint16
	Account    string
	IpaPath    string
	CustomName string
	// CustomIdentifier is the main bundle identifier the app is installed
	// under, in both signing modes; empty keeps the bundle identifiers of the
	// IPA. The app is a different app on the device for each identifier.
	CustomIdentifier string
	// CustomIconPath is an image file passed to the engine as --custom-icon.
	// Empty keeps the icons of the IPA. Stored with the installed app so a
	// refresh or source update signs with the same icon.
	CustomIconPath   string
	RemoveExtensions bool
	RefreshMode      bool
	// SigningMode selects how the app is signed; empty means SigningModeAppleID.
	SigningMode model.SigningMode
	// External holds the signing material of SigningModeExternalCertificate.
	External *ExternalSigning
	// RevokeCertificateSerial authorizes the engine to revoke this one
	// certificate when the Apple ID account is at its certificate limit.
	// Apple ID mode only; empty keeps every certificate untouched.
	RevokeCertificateSerial string
}

func NewInstallManager() *InstallManager {
	em := event.NewManager("output", event.UsePathMode)
	return &InstallManager{
		quietMode:    true,
		outputStdout: newOutputWriter(em),

		em: em,
	}
}

func NewInteractiveInstallManager() *InstallManager {
	ins := NewInstallManager()
	ins.quietMode = false
	return ins
}

func (t *InstallManager) TryStart(ctx context.Context, opts InstallOptions) error {
	err := t.Start(ctx, opts)
	if err != nil {
		if opts.SigningMode.OrDefault() == model.SigningModeAppleID && t.NeedsCertificateReset() {
			// A background refresh has no user to ask: report that a
			// certificate slot is missing and that nothing was revoked.
			return fmt.Errorf("%s %s %w", t.ErrorLog(), err.Error(), ErrCertificateResetRequired)
		}
		if opts.SigningMode.OrDefault() == model.SigningModeAppleID && t.IsAccountInvalid() {
			return fmt.Errorf("%s %s %w", t.ErrorLog(), err.Error(), ErrAccountInvalid)
		}
		// A rejected anisette state has to be reset and the account logged in
		// again, so the retry would provision the same rejected data: usbmuxd
		// is left alone instead of being restarted for it.
		if opts.SigningMode.OrDefault() == model.SigningModeAppleID && t.NeedsAnisetteReset() {
			return err
		}
		if !shouldRetryInstall(opts.SigningMode, err, ctx.Err()) {
			return err
		}

		// AppleTV system has reboot/lockdownd sleep. Linux restarts usbmuxd to
		// fix LOCKDOWN_E_MUX_ERROR / AFC_E_MUX_ERROR; desktop builds have no
		// usbmuxd service to restart, so they only wait for the device.
		ipaName := filepath.Base(opts.IpaPath)
		if usbmuxdManager.CanRestart() {
			log.Infof("Try restarting usbmuxd to fix afc connect issue. %s", ipaName)
			if errmux := usbmuxdManager.Restart(); errmux == nil {
				// iPhone reconnect may take a while, wait some time
				usbmuxdManager.TryWaitReady(installRetryWait)
				log.Infof("Restart usbmuxd complete, try install ipa again. %s", ipaName)
				err = t.Start(ctx, opts)
			}
		} else {
			// Desktop builds have no usbmuxd service to restart, but the
			// device may still be briefly unreachable after an AFC failure.
			// Wait before the single retry instead of failing immediately.
			log.Infof("Waiting for the device to reconnect before retrying install. %s", ipaName)
			time.Sleep(installRetryWait)
			err = t.Start(ctx, opts)
		}
	}
	return err
}

// Start signs and installs the IPA once with the signing mode of opts.
// External certificate failures are *signing.Error values classified from
// the engine output.
func (t *InstallManager) Start(ctx context.Context, opts InstallOptions) error {
	switch opts.SigningMode.OrDefault() {
	case model.SigningModeAppleID:
		return t.startAppleID(ctx, opts)
	case model.SigningModeExternalCertificate:
		return t.startExternal(ctx, opts)
	default:
		return fmt.Errorf("unknown signing mode: %q", opts.SigningMode)
	}
}

func (t *InstallManager) startAppleID(ctx context.Context, opts InstallOptions) error {
	t.outputStdout.Reset()

	ctx = t.withRunTimeout(ctx)

	runEnv, runTempDir, err := appleIDRunEnv(GetRunEnvs(), app.PlumesignTempDir())
	if err != nil {
		return fmt.Errorf("create isolated install temp dir: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(runTempDir); err != nil {
			log.Warnf("failed to remove install temp dir %s: %v", runTempDir, err)
		}
	}()

	provisionPath := filepath.Join(runTempDir, fmt.Sprintf("embedded.mobileprovision.%d", time.Now().UnixNano()))

	if err := checkInstallAfcServiceStatus(ctx, opts); err != nil {
		return fmt.Errorf("afc service not available: %w", err)
	}

	args := buildInstallArgs(opts, provisionPath)
	if opts.RemoveExtensions {
		args = append(args, "--remove-extensions")
	}
	if opts.RefreshMode {
		args = append(args, "--refresh")
	}
	stdinReader, stdinWriter, err := os.Pipe()
	if err != nil {
		log.Err(err).Msg("Error creating stdin pipe: ")
		return err
	}
	t.stdin = stdinWriter
	defer func() {
		_ = stdinReader.Close()
		_ = t.stdin.Close()
		t.stdin = nil
	}()

	if err := t.runEngine(ctx, args, app.Config.Server.DataDir, runEnv, stdinReader); err != nil {
		return err
	}

	if provisionProfile, perr := model.ParseMobileProvisioningProfileFile(provisionPath); perr == nil {
		t.ProvisioningProfile = provisionProfile
	}

	return nil
}

// signingTempEnv points the signing engine's temporary directory at dir.
// PlumeImpactor creates plume_stage_* with Rust's std::env::temp_dir(), which
// reads TMPDIR on Unix but TMP then TEMP on Windows, so all three must be set.
func signingTempEnv(dir string) []string {
	return []string{"TMPDIR=" + dir, "TMP=" + dir, "TEMP=" + dir}
}

// appleIDRunEnv gives one Apple ID signing engine run its own temporary root
// below <work_dir>/tmp/plumesign. PlumeImpactor creates plume_stage_* below
// the engine temp directory, so isolating TMP, TEMP and TMPDIR keeps concurrent
// installs from sharing staging directories while preserving the shared HOME
// that contains Apple ID sessions.
func appleIDRunEnv(base []string, tempRoot string) ([]string, string, error) {
	if tempRoot == "" {
		return nil, "", errors.New("the plumesign temporary directory root is not configured")
	}
	if err := os.MkdirAll(tempRoot, 0o700); err != nil {
		return nil, "", fmt.Errorf("create plumesign temporary directory root %s: %w", tempRoot, err)
	}
	tempDir, err := os.MkdirTemp(tempRoot, appleIDTempPrefix+"*")
	if err != nil {
		return nil, "", err
	}
	return utils.MergeEnvs(base, signingTempEnv(tempDir)), tempDir, nil
}

// RecoverAppleIDTempDirs removes Apple ID signing temporary directories left
// by a crashed process. It runs at startup before installations can start, and
// only considers directories directly below <work_dir>/tmp/plumesign whose
// names carry the Apple ID run prefix.
func RecoverAppleIDTempDirs() (int, error) {
	root := app.PlumesignTempDir()
	if root == "" {
		return 0, errors.New("the plumesign temporary directory root is not configured")
	}
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("read plumesign temporary directory root %s: %w", root, err)
	}
	removed := 0
	var errs []error
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), appleIDTempPrefix) || !entry.Type().IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name())
		if err := os.RemoveAll(path); err != nil {
			errs = append(errs, fmt.Errorf("remove stale Apple ID temp directory %s: %w", path, err))
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}

// withRunTimeout bounds ctx by installTimeout and makes it the context
// cancelled by Close.
func (t *InstallManager) withRunTimeout(ctx context.Context) context.Context {
	ctx, cancel := context.WithTimeout(ctx, installTimeout)
	// Release the previous install context: overwriting t.cancel without
	// calling it would keep the old 60-minute timeout timer alive until it
	// fires, leaking the context and its timer on every repeated install.
	if t.cancel != nil {
		t.cancel()
	}
	t.cancel = cancel
	return ctx
}

// runEngine runs plumesign with args, streaming its output into the captured
// install output. A nil stdin connects the engine to the null device.
func (t *InstallManager) runEngine(ctx context.Context, args []string, dir string, env []string, stdin io.Reader) error {
	mark := t.outputStdout.Mark()
	cmd := execx.CommandContext(ctx, "plumesign", args...).
		WithTimeout(installTimeout).
		WithDir(dir).
		WithEnv(env).
		WithStdout(t.outputStdout).
		WithStderr(t.outputStdout).
		WithStdin(stdin)

	log.Debugf("Install Command: %s", strings.Join(append([]string{cmd.Name}, cmd.Args...), " "))

	err := cmd.Run()
	if !errors.Is(err, execx.ErrCommandTimeout) {
		return err
	}
	output := t.outputStdout.Since(mark)
	if strings.Contains(output, "AFC upload progress: 100%") && !installSucceeded(output) {
		if strings.Contains(output, "plugins are busy") {
			return fmt.Errorf("%w: device reported a busy app extension; check the device installation log before retrying", errDeviceInstallTimeout)
		}
		return errDeviceInstallTimeout
	}
	log.Err(err).Msgf("Installation timed out. %s", t.ErrorLog())
	return fmt.Errorf("installation timed out: %w", err)
}

// checkInstallAfcServiceStatus checks the same endpoint the signing engine
// will use. A second registry lookup can select a different address or port
// after discovery or a manual device reload.
func checkInstallAfcServiceStatus(ctx context.Context, opts InstallOptions) error {
	return checkAfcServiceStatus(ctx, opts.UDID, opts.IP, opts.Port, isRemoteInstall(opts))
}

func buildInstallArgs(opts InstallOptions, provisionPath string) []string {
	var args []string
	if opts.IP != "" && opts.Port != 0 && opts.UDID != "" {
		args = []string{"sign-rsd", "--apple-id", "--register-and-install", "--output-provision", provisionPath, "--ip", opts.IP, "--port", fmt.Sprintf("%d", opts.Port), "--udid", opts.UDID, "-u", opts.Account, "-p", opts.IpaPath}
	} else {
		args = []string{"sign", "--apple-id", "--register-and-install", "--output-provision", provisionPath, "--udid", opts.UDID, "-u", opts.Account, "-p", opts.IpaPath}
	}

	// Renames the app on the home screen. The bundle identifier is deliberately
	// left untouched, so a renamed install still replaces the previous one
	// instead of registering a second App ID.
	if opts.CustomName != "" {
		args = append(args, "--custom-name", opts.CustomName)
	}

	// Installs the app under another bundle identifier, which registers a
	// second App ID: the app on the device is then a different app from the one
	// installed under the bundle identifier of the IPA. The value is attached
	// to its flag because clap reads a separate value starting with '-' as a
	// flag (see buildExternalInstallArgs).
	if opts.CustomIdentifier != "" {
		args = append(args, "--custom-identifier="+opts.CustomIdentifier)
	}

	// Replaces the app icons with the user's image. Attached to its flag
	// like the custom identifier: clap reads a separate value starting with
	// '-' as a flag.
	if opts.CustomIconPath != "" {
		args = append(args, "--custom-icon="+opts.CustomIconPath)
	}

	// The engine revokes nothing unless handed this one-shot authorization,
	// which the install page gives only after the user picked a certificate.
	if opts.RevokeCertificateSerial != "" {
		args = append(args, "--revoke-certificate", opts.RevokeCertificateSerial)
	}

	return args
}

// reservedUploadTempFiles holds the canonical paths of upload temp files
// owned by a queued or running installation. Stale-file sweeps keep them
// until they are released.
var reservedUploadTempFiles sync.Map

// ReserveUploadTempFiles marks upload temp files as owned by a queued or
// running installation so that stale-file sweeps keep them. Remote URLs
// and unresolvable paths are ignored.
func ReserveUploadTempFiles(paths ...string) {
	for _, p := range paths {
		if canonical := canonicalTempPath(p); canonical != "" {
			reservedUploadTempFiles.Store(canonical, struct{}{})
		}
	}
}

// ReleaseUploadTempFiles drops the ownership marks of ReserveUploadTempFiles,
// letting stale-file sweeps remove the files again.
func ReleaseUploadTempFiles(paths ...string) {
	for _, p := range paths {
		if canonical := canonicalTempPath(p); canonical != "" {
			reservedUploadTempFiles.Delete(canonical)
		}
	}
}

// UploadTempFileReserved reports whether the upload temp file at path is
// owned by a queued or running installation and must be kept by stale-file
// sweeps.
func UploadTempFileReserved(path string) bool {
	canonical := canonicalTempPath(path)
	if canonical == "" {
		return false
	}
	_, reserved := reservedUploadTempFiles.Load(canonical)
	return reserved
}

// canonicalTempPath resolves p to an absolute path with symlinks resolved,
// or returns "" for remote URLs and unresolvable paths. Reservations and
// removals compare canonical paths, so callers may hand in either form.
func canonicalTempPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" || isRemotePath(p) {
		return ""
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved
	}
	return abs
}

// uploadTempDir returns the canonical absolute path of the upload temp
// directory.
func uploadTempDir() (string, error) {
	dir := canonicalTempPath(app.TempDir())
	if dir == "" {
		return "", errors.New("resolve upload temp directory")
	}
	return dir, nil
}

func (t *InstallManager) CleanTempFiles(files ...string) {
	CleanUploadTempFiles(files...)
}

// CleanUploadTempFiles removes the given upload temp files without needing an
// InstallManager instance. Paths outside the upload temp directory are
// skipped.
func CleanUploadTempFiles(files ...string) {
	for _, filePath := range files {
		if err := removeUploadTempFile(filePath); err != nil {
			log.Warnf("failed to clean upload temp file %s: %v", filePath, err)
		}
	}
}

// removeUploadTempFile removes a single file created in the upload temp
// directory. Remote URLs, paths outside the temp directory and directories
// are skipped. Removing an already gone file is not an error.
func removeUploadTempFile(filePath string) error {
	target := canonicalTempPath(filePath)
	if target == "" {
		return nil
	}

	tempDir, err := uploadTempDir()
	if err != nil {
		return err
	}

	// Uploads and extracted icons are created as direct files in <data>/tmp.
	// Reject the directory itself, nested paths and every path outside it.
	if target == tempDir || filepath.Dir(target) != tempDir {
		return nil
	}

	info, err := os.Lstat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("inspect upload temp file: %w", err)
	}
	if info.IsDir() {
		return nil
	}

	if err := os.Remove(target); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("remove upload temp file: %w", err)
	}
	return nil
}

func isRemotePath(p string) bool {
	return strings.HasPrefix(p, "http:") || strings.HasPrefix(p, "https:")
}

func (t *InstallManager) Close() {
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	if t.em != nil {
		_ = t.em.CloseWait()
	}
}

func (t *InstallManager) OnOutput(fn func(string)) {
	t.em.On("output", event.ListenerFunc(func(e event.Event) error {
		fn(e.Get("text").(string))
		return nil
	}))
}

func (t *InstallManager) Write(p []byte) {
	if t.stdin != nil {
		_, _ = t.stdin.Write(p)
	}
}

func (t *InstallManager) ErrorLog() string {
	data := t.outputStdout.String()
	if data == "" {
		return ""
	}

	var lines []string
	for _, l := range strings.Split(data, "\n") {
		if strings.HasPrefix(strings.ToLower(l), "error") {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n")
}

func (t *InstallManager) IsAccountInvalid() bool {
	return accountInvalid(t.OutputLog())
}

// accountInvalid reports whether the engine output says the Apple ID has to
// log in again. "Developer API error 1100" is Apple's "Your session has
// expired. Please log in.": the saved session is gone and no retry brings it
// back.
func accountInvalid(output string) bool {
	return strings.Contains(output, "plumesign account list") ||
		strings.Contains(output, "Can't log-in") ||
		strings.Contains(output, "DeveloperSession creation failed") ||
		strings.Contains(output, "Developer API error 1100")
}

// anisetteDataRejectedCode matches the anisette server's GetHeadersError code
// for stored Anisette data it no longer accepts (-45061). The engine keeps the
// server's raw message in its error, so the code is matched instead of the
// engine's wording, which may change. The code must stand alone: a longer
// number such as -450610 is a different code. Resetting the data and logging
// in again is the only fix; the device connection is fine, so restarting
// usbmuxd or retrying cannot help.
var anisetteDataRejectedCode = regexp.MustCompile(`(^|[^0-9])-45061([^0-9]|$)`)

// NeedsAnisetteReset reports whether the run stopped because the anisette
// server rejected the stored Anisette data.
func (t *InstallManager) NeedsAnisetteReset() bool {
	return anisetteDataRejectedCode.MatchString(t.OutputLog())
}

// certificateResetRequiredMarker is the stable token the signing engine puts on
// the error it returns when the account is at its certificate limit and no
// revocation was authorized. It matches the display of the engine's
// Error::CertificateResetRequired.
const certificateResetRequiredMarker = "[certificate_reset_required]"

// NeedsCertificateReset reports whether the run stopped because a certificate
// slot had to be freed and the user never authorized revoking one.
func (t *InstallManager) NeedsCertificateReset() bool {
	return strings.Contains(t.OutputLog(), certificateResetRequiredMarker)
}

func (t *InstallManager) IsSuccess() bool {
	return installSucceeded(t.OutputLog())
}

func installSucceeded(output string) bool {
	return strings.Contains(output, "Installation Succeeded") || strings.Contains(output, "Installation complete")
}

func (t *InstallManager) OutputLog() string {
	return t.outputStdout.String()
}

func (t *InstallManager) WriteLog(msg string) {
	_, _ = t.outputStdout.Write([]byte(msg))
}

// ResetLog clears the captured output. Apple ID runs reset it at every
// attempt; external certificate installations reset it once per installation
// so their SIGNING_REPORT lines and every attempt stay in the task log.
func (t *InstallManager) ResetLog() {
	t.outputStdout.Reset()
}

// SaveLog stores the captured output as the latest log of app id and as a
// run in the activity history labelled by details; RunID, AppID and
// FinishedAt of details are filled in.
func (t *InstallManager) SaveLog(id uint, details ActivityLogEntry) {
	data := t.OutputLog()

	// Hide log password string
	// data = strings.Replace(data, v.Password, "******", -1)

	// Install output can hold Apple account and device details: keep the log
	// folder and files private, also when an earlier build made them 0755/0644.
	// Some file systems refuse chmod; the logs still work there.
	saveDir := filepath.Join(app.Config.Server.DataDir, "log")
	if err := os.MkdirAll(saveDir, 0o700); err != nil {
		log.Error("failed to create directory :" + saveDir)
		return
	}
	_ = os.Chmod(saveDir, 0o700)

	// The history is an extra copy: failing to write it must not lose the
	// latest log the rest of the application reads.
	if err := saveActivityLog(id, details, data); err != nil {
		log.Err(err).Msg("save activity log failed")
	}
	// A new install that failed has no app record, so no latest log either.
	if id == 0 {
		return
	}
	path := filepath.Join(saveDir, fmt.Sprintf("task_%d.log", id))
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		log.Error("write log failed :" + path)
	}
	_ = os.Chmod(path, 0o600)
}

func newActivityLogID() (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(value[:]), nil
}

// outputWriter captures the install output, keeping only the most recent
// maxCapturedOutput bytes, and forwards every write to the output listeners.
type outputWriter struct {
	mu        sync.Mutex
	data      []byte
	written   int64
	truncated bool
	limit     int
	em        *event.Manager
}

func newOutputWriter(em *event.Manager) *outputWriter {
	return &outputWriter{
		limit: maxCapturedOutput,
		em:    em,
	}
}

func (w *outputWriter) Write(p []byte) (n int, err error) {
	w.mu.Lock()
	w.data = append(w.data, p...)
	w.written += int64(len(p))
	// Trim with some slack so the retained window is compacted in place once
	// in a while instead of on every write.
	if len(w.data) > w.limit+w.limit/4 {
		drop := len(w.data) - w.limit
		copy(w.data, w.data[drop:])
		w.data = w.data[:w.limit]
		w.truncated = true
	}
	w.mu.Unlock()

	w.em.MustFire("output", event.M{"text": string(p)})

	n = len(p)
	return n, nil
}

func (w *outputWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.truncated {
		return outputTruncatedMarker + string(w.data)
	}
	return string(w.data)
}

// Mark returns the position of the next written byte, for Since.
func (w *outputWriter) Mark() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.written
}

// Since returns the retained output written after mark, or all of it when the
// output was reset after mark was taken.
func (w *outputWriter) Since(mark int64) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if mark > w.written {
		return string(w.data)
	}
	start := int64(len(w.data)) - (w.written - mark)
	if start < 0 {
		start = 0
	}
	return string(w.data[start:])
}

func (w *outputWriter) Reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.data = []byte{}
	w.written = 0
	w.truncated = false
}
