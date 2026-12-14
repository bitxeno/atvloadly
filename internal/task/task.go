package task

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/i18n"
	"github.com/bitxeno/atvloadly/internal/ipa"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/manager"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/bitxeno/atvloadly/internal/notify"
	"github.com/bitxeno/atvloadly/internal/service"
	"github.com/bitxeno/atvloadly/internal/signing"
	"github.com/robfig/cron/v3"
)

var instance = new()

type Task struct {
	scheduleMu      sync.Mutex
	c               *cron.Cron
	InstallingApps  sync.Map
	InstallAppQueue chan TaskItem
	chExitQueue     chan bool
	queueStartOnce  sync.Once
	queueStopOnce   sync.Once

	// RefreshingDevices prevents concurrent refresh operations for the same device UDID
	RefreshingDevices sync.Map
	// ExternalSkipLogged records the external certificate apps whose skipped
	// automatic refresh was already logged, to log it once per app.
	ExternalSkipLogged sync.Map
	// Batch tracking for aggregated notifications. InstallAppQueue is FIFO,
	// so later batches wait here until the current batch completes.
	batchMu        sync.Mutex
	currentBatch   *BatchInfo
	pendingBatches []*BatchInfo
}

type TaskItem struct {
	// Shared by items in one batch; accessed only by the install worker.
	invalidAccounts map[string]bool
	App             model.InstalledApp
	Notify          bool
	BatchID         string
	Key             installOperationKey
	// Operation selects what runs for this item: a normal or full install, or
	// the app-state deactivate/activate flow.
	Operation ItemOperation
	// RevokeCertificateSerial authorizes revoking one certificate when an
	// activation hits the account's signing-certificate limit.
	RevokeCertificateSerial string
	// SwapVictimID is the installed app to back up and uninstall first so the
	// activation fits the free Apple ID 3-app limit. Zero means the target app
	// is activated without freeing a slot, or the slot selection happens on
	// the worker when the request did not pin a victim.
	SwapVictimID uint
}

// ItemOperation is the kind of work a queued item performs. A full reinstall
// uses OpReinstall so the stored IPA is signed and installed from scratch
// rather than refreshed; the app-state operations back up and uninstall an
// installed app, or reinstall one and restore its backup.
type ItemOperation int

const (
	// OpInstall is a normal install or refresh of an app.
	OpInstall ItemOperation = iota
	// OpReinstall signs and installs the stored IPA from scratch.
	OpReinstall
	// OpDeactivate backs up and uninstalls an installed app to free a slot.
	OpDeactivate
	// OpActivate installs a deactivated app again and restores its backup.
	OpActivate
)

// freeAppSlotLimit is how many apps a free Apple ID can have installed on one
// device at the same time. Activating beyond it swaps one app out first.
const freeAppSlotLimit = 3

// installOperationKey identifies one queued installation. Installed apps have
// a database ID, while new apps have ID zero until the installation succeeds.
// New installs are therefore identified by the request fields that affect the
// signed app and target instead of sharing the zero database ID.
type installOperationKey struct {
	AppID            uint
	UDID             string
	IpaPath          string
	Account          string
	BundleIdentifier string
	// CustomIdentifier is part of the key: the same IPA installed with and
	// without it is two different apps, so both may be queued at once.
	CustomIdentifier string
	CustomName       string
	CustomIconPath   string
	RemoveExtensions bool
	SourceKind       string
	SourceURL        string
	SourceFilter     string
	SourceBuildID    string
	SourcePrerelease bool
	SourceAutoUpdate bool
}

type BatchInfo struct {
	ID           string
	TotalCount   int
	SuccessCount int
	FailedApps   []FailedAppInfo
	UpdatedApps  []string // localized "updated to" lines of successful source updates
	Notify       bool
}

type FailedAppInfo struct {
	AppName string
	Account string
	Error   string
}

func new() *Task {
	return &Task{
		InstallAppQueue: make(chan TaskItem, 100),
		chExitQueue:     make(chan bool, 1),
	}
}

func (t *Task) RunSchedule() error {
	t.scheduleMu.Lock()
	defer t.scheduleMu.Unlock()

	select {
	case <-t.chExitQueue:
		return fmt.Errorf("task has been stopped")
	default:
	}

	if _, err := cron.ParseStandard(app.Settings.Task.CrodTime); err != nil {
		log.Err(err).Msgf("Failed to start app refresh scheduled task due to incorrect timing format: %s", app.Settings.Task.CrodTime)
		return err
	}

	// Recover keeps a panicking job (a refresh or an update check) from
	// taking the whole service down.
	next := cron.New(cron.WithChain(cron.Recover(cron.DefaultLogger)))
	if app.Settings.Task.Enabled {
		if _, err := next.AddFunc(app.Settings.Task.CrodTime, t.Run); err != nil {
			return err
		}
	}
	if hours := app.Settings.Update.CheckInterval; hours > 0 {
		if _, err := next.AddFunc(updateCheckSpec(hours), t.CheckUpdates); err != nil {
			return err
		}
		if _, err := next.AddFunc(updateCheckSpec(hours), CheckRelease); err != nil {
			return err
		}
	}
	// The install page stages uploads and source downloads that only it
	// releases; an abandoned page leaves them behind.
	if _, err := next.AddFunc("@hourly", removeStaleTempFiles); err != nil {
		return err
	}

	// Keep the current schedule running until its replacement is valid.
	if t.c != nil {
		<-t.c.Stop().Done()
	}
	t.c = next
	t.startLocked()

	return nil
}

func (t *Task) Start() {
	t.scheduleMu.Lock()
	defer t.scheduleMu.Unlock()
	t.startLocked()
}

func (t *Task) startLocked() {
	if t.c == nil {
		return
	}
	if app.Settings.Task.Enabled {
		log.Infof("App refresh scheduled task has started, time: %s", app.Settings.Task.CrodTime)
	} else {
		log.Warn("App refresh scheduled task is disabled.")
	}
	if hours := app.Settings.Update.CheckInterval; hours > 0 {
		log.Infof("App update check scheduled task has started, time: %s", updateCheckSpec(hours))
	}
	t.c.Start()

	// Register device connection callback to automatically refresh the application when the device is connected
	manager.SetDeviceConnectedCallback(func(device model.Device) {
		if err := t.autoRefreshDeviceApps(device); err != nil {
			log.Err(err).Msgf("Failed to refresh apps for device: %s (UDID: %s)", device.Name, device.UDID)
		}
	})

	// The installation queue belongs to the Task lifetime, not to the
	// cron schedule. Repeated settings updates must never spawn new workers.
	t.queueStartOnce.Do(func() { go t.runQueue() })
}

// Stop shuts down the Task. RunSchedule only replaces the cron schedule.
func (t *Task) Stop() {
	t.scheduleMu.Lock()
	defer t.scheduleMu.Unlock()

	// Closing is non-blocking even when runQueue is still waiting for
	// usbmuxd, and the once guard makes repeated Stop calls safe.
	t.queueStopOnce.Do(func() { close(t.chExitQueue) })
	if t.c != nil {
		<-t.c.Stop().Done()
		t.c = nil
	}
}

// removeStaleTempFiles removes the staged files abandoned in the upload
// directory, see service.RemoveStaleTempFiles.
func removeStaleTempFiles() {
	if _, err := service.RemoveStaleTempFiles(); err != nil {
		log.Err(err).Msg("Failed to remove stale staged files")
	}
}

func (t *Task) Run() {
	installedApps, err := service.GetEnableAppList()
	if err != nil {
		log.Err(err).Msg("Failed to get the installation list")
		return
	}

	res := service.CheckSourceUpdates(installedApps)
	sendSourceNotices(res.Notices)
	updates := make(map[uint]model.InstalledApp, len(res.Updates))
	for _, target := range res.Updates {
		updates[target.ID] = target
	}

	appsNeedRefresh := make([]model.InstalledApp, 0)
	// An update re-signs the app, so it replaces the refresh.
	notUpdated := make([]model.InstalledApp, 0, len(installedApps))
	for _, v := range installedApps {
		if target, ok := updates[v.ID]; ok && v.Source.AutoUpdate && target.Source.BuildID != v.Source.FailedBuildID && canInstallUpdate(v) {
			appsNeedRefresh = append(appsNeedRefresh, target)
			continue
		}
		notUpdated = append(notUpdated, v)
	}
	updateCount := len(appsNeedRefresh)
	for _, v := range t.autoRefreshApps(notUpdated) {
		// iPhone cannot refresh on a schedule and relies on whether the phone is unlocked
		// Need to check Afc service status before refreshing
		if v.IsIPhoneApp() {
			if err := manager.CheckAfcServiceStatus(v.UDID); err != nil {
				continue
			}
		}

		appsNeedRefresh = append(appsNeedRefresh, v)
	}

	if len(appsNeedRefresh) == 0 {
		log.Info("No apps need to be refreshed.")
		return
	}

	log.Infof("Start executing installation task (%d need refresh, %d need update)...", len(appsNeedRefresh)-updateCount, updateCount)
	t.StartInstallApps(appsNeedRefresh, true)
}

// StartInstallApps queues apps for installation and returns how many were
// queued; apps already installing are skipped.
func (t *Task) StartInstallApps(apps []model.InstalledApp, notify bool) int {
	return t.startInstallApps(apps, notify, false)
}

func (t *Task) startInstallApps(apps []model.InstalledApp, notify bool, reinstall bool) int {
	op := OpInstall
	if reinstall {
		op = OpReinstall
	}
	return t.enqueueOps(apps, notify, op, "", 0)
}

// startAppStateApps queues deactivate/activate operations (one app each) and
// returns how many were queued. revokeSerial and swapVictimID are used by
// OpActivate only.
func (t *Task) startAppStateApps(apps []model.InstalledApp, op ItemOperation, revokeSerial string, swapVictimID uint) int {
	return t.enqueueOps(apps, false, op, revokeSerial, swapVictimID)
}

func (t *Task) enqueueOps(apps []model.InstalledApp, notify bool, op ItemOperation, revokeSerial string, swapVictimID uint) int {
	if len(apps) == 0 {
		return 0
	}

	// Create a batch for aggregated notification. batchMu is held while
	// queueing so that no queued app finishes before its batch is current.
	batchID := fmt.Sprintf("batch-%d", time.Now().UnixNano())
	t.batchMu.Lock()
	defer t.batchMu.Unlock()

	invalidAccounts := make(map[string]bool)
	queued := 0
	for _, v := range apps {
		if t.startInstallAppInternal(v, notify, batchID, op, revokeSerial, swapVictimID, invalidAccounts) {
			queued++
		}
	}

	// The batch only waits for the queued apps. When none was queued, existing
	// batches stay untouched. A later batch is kept pending because its channel
	// items are behind the current batch in the FIFO install queue.
	if queued > 0 {
		batch := &BatchInfo{
			ID:           batchID,
			TotalCount:   queued,
			SuccessCount: 0,
			FailedApps:   make([]FailedAppInfo, 0),
			Notify:       notify,
		}
		if t.currentBatch == nil {
			t.currentBatch = batch
		} else {
			t.pendingBatches = append(t.pendingBatches, batch)
		}
	}

	return queued
}

func (t *Task) startInstallAppInternal(v model.InstalledApp, notify bool, batchID string, op ItemOperation, revokeSerial string, swapVictimID uint, invalidAccounts map[string]bool) bool {
	key := installKey(v)
	if _, loaded := t.InstallingApps.LoadOrStore(key, v); loaded {
		return false
	}
	select {
	case t.InstallAppQueue <- TaskItem{App: v, Notify: notify, BatchID: batchID, Key: key, Operation: op, RevokeCertificateSerial: revokeSerial, SwapVictimID: swapVictimID, invalidAccounts: invalidAccounts}:
		if op == OpInstall || op == OpReinstall {
			// The queued upload waits in the upload temp directory until its
			// turn; mark it so the stale-file sweep keeps it until the task
			// is done. App-state operations reuse the record's saved files and
			// never touch upload temp files.
			manager.ReserveUploadTempFiles(v.IpaPath, v.Icon, v.CustomIconPath)
		}
		return true
	default:
		t.InstallingApps.Delete(key)
		// The task is dropped before any install runs: clean a local
		// upload now, since no later stage will see it.
		manager.CleanUploadTempFiles(v.IpaPath, v.Icon, v.CustomIconPath)
		log.Warnf("The install queue is full, skip task: %s", v.IpaName)
		return false
	}
}

func installKey(v model.InstalledApp) installOperationKey {
	if v.ID != 0 {
		return installOperationKey{AppID: v.ID}
	}

	return installOperationKey{
		UDID:             v.UDID,
		IpaPath:          v.IpaPath,
		Account:          v.Account,
		BundleIdentifier: v.BundleIdentifier,
		CustomIdentifier: v.CustomIdentifier,
		CustomName:       v.CustomName,
		CustomIconPath:   v.CustomIconPath,
		RemoveExtensions: v.RemoveExtensions,
		SourceKind:       v.Source.Kind,
		SourceURL:        v.Source.URL,
		SourceFilter:     v.Source.Filter,
		SourceBuildID:    v.Source.BuildID,
		SourcePrerelease: v.Source.Prerelease,
		SourceAutoUpdate: v.Source.AutoUpdate,
	}
}

func (t *Task) runQueue() {
	// Wait for one minute before install at startup to avoid the usbmuxd service not being ready.
	manager.Usbmuxd().TryWaitReady(30 * time.Second)

	for {
		select {
		case v := <-t.InstallAppQueue:
			t.tryInstallApp(v)
			t.InstallingApps.Delete(v.Key)

			// Next execution delayed by 10 seconds.
			time.Sleep(10 * time.Second)
		case <-t.chExitQueue:
			log.Info("Install app queue exit.")
			return
		}
	}
}

func (t *Task) tryInstallApp(item TaskItem) {
	switch item.Operation {
	case OpDeactivate:
		t.tryDeactivateApp(item)
		return
	case OpActivate:
		t.tryActivateApp(item)
		return
	}

	// Decide before resolveIPA replaces a remote IpaPath with the downloaded file.
	refresh := usesRefreshMode(item.App, item.Operation == OpReinstall)
	update := isSourceUpdate(item.App)

	resolvedApp, err := t.resolveIPA(item.App)
	if err != nil {
		log.Err(err).Msgf("Prepare ipa path failed: %s", item.App.IpaName)
		// No install runs, so nothing else will clean a local upload.
		manager.CleanUploadTempFiles(item.App.IpaPath, item.App.Icon, item.App.CustomIconPath)
		manager.ReleaseUploadTempFiles(item.App.IpaPath, item.App.Icon, item.App.CustomIconPath)
		t.handleInstallFailure(item, item.App, err)
		return
	}
	v := *resolvedApp
	// The resolved IPA, display icon and custom icon may be fresh uploads in
	// the upload temp directory; keep the stale-file sweep away from them
	// while the install runs.
	manager.ReserveUploadTempFiles(v.IpaPath, v.Icon, v.CustomIconPath)
	if v.IsExternalSigning() {
		// RunExternalInstall releases its own lease before the record is
		// saved. DeleteSigningIdentity refuses a delete without force only
		// while a lease is held or an installed app uses the identity, so this
		// lease covers the window up to the save of the record.
		release := signing.AcquireLease(v.SigningIdentityID)
		defer release()
	}
	// The downloaded or uploaded files of a new installation or an update,
	// before SaveApp moves them. A reinstallation uses the files of its record,
	// which must stay. The custom icon is copied into the record on success,
	// so its upload is cleaned too.
	var uploadedIPA, uploadedIcon, uploadedCustomIcon string
	if v.ID == 0 || update {
		uploadedIPA, uploadedIcon, uploadedCustomIcon = v.IpaPath, v.Icon, v.CustomIconPath
	}

	log.Infof("Start installing ipa: %s", v.IpaName)
	installMgr := manager.NewInstallManager()
	// SaveApp replaces the temp paths with permanent ones on success. Clean
	// the originals as well so the snapshot taken here is authoritative.
	origIpaPath, origIcon, origCustomIcon := v.IpaPath, v.Icon, v.CustomIconPath
	defer func() {
		installMgr.SaveLog(v.ID)
		if v.IsExternalSigning() {
			// Never the global temporary files: other installations may use them.
			service.CleanExternalUpload(uploadedIPA, uploadedIcon, uploadedCustomIcon)
		} else {
			installMgr.CleanTempFiles(origIpaPath, origIcon, origCustomIcon, v.IpaPath, v.Icon, v.CustomIconPath)
		}
		// Drop the ownership marks of the queue-time and the resolved paths.
		manager.ReleaseUploadTempFiles(item.App.IpaPath, item.App.Icon, item.App.CustomIconPath, origIpaPath, origIcon, origCustomIcon)
		installMgr.Close()
	}()
	result, err := t.runInternal(v, refresh, installMgr, item.invalidAccounts)

	success := err == nil
	if success {
		now := time.Now()
		expirationDate := result.ExpirationDate

		v.RefreshedDate = &now
		v.ExpirationDate = &expirationDate
		v.RefreshedResult = true
		v.RefreshedError = model.RefreshedErrorNone
		v.SignedBundleIdentifier = result.SignedBundleIdentifier

		if v.ID == 0 || update {
			savedApp, saveErr := service.SaveApp(v)
			if saveErr != nil {
				log.Err(saveErr).Msgf("Save app failed after installation success: %s", v.IpaName)
				t.handleInstallFailure(item, v, saveErr)
				return
			}
			v = *savedApp
		} else {
			if updateErr := service.UpdateAppRefreshResult(v); updateErr != nil {
				log.Err(updateErr).Msgf("Update app refresh result failed: %s", v.IpaName)
			}
		}

		log.Infof("Installing ipa success: %s", v.IpaName)
	} else {
		t.handleInstallFailure(item, v, err)
		return
	}

	// Track batch progress and send aggregated notification
	t.trackBatchProgress(item, success, err)
}

func (t *Task) handleInstallFailure(item TaskItem, v model.InstalledApp, err error) {
	log.Err(err).Msgf("Installing ipa failed: %s", v.IpaName)
	v.RefreshedResult = false
	v.RefreshedError = service.RefreshedErrorOf(err)
	if isSourceUpdate(item.App) {
		// The installed app is unchanged: only remember the failed build, and
		// an invalid account so that refreshes skip it.
		if markErr := service.MarkSourceUpdateFailed(item.App.ID, item.App.Source.BuildID, err.Error()); markErr != nil {
			log.Err(markErr).Msgf("Save update failure failed: %s", v.IpaName)
		}
		if v.RefreshedError == model.RefreshedErrorInvalidAccount {
			_ = service.UpdateAppRefreshResult(v)
		}
	} else if v.ID != 0 {
		_ = service.UpdateAppRefreshResult(v)
	}

	// Track batch progress and send aggregated notification
	t.trackBatchProgress(item, false, err)
}

// installedBundleIDOf returns the main bundle identifier the app is installed
// under on the device: the one recorded from its plan, else the custom
// identifier, else the bundle identifier of the IPA.
func installedBundleIDOf(v model.InstalledApp) string {
	switch {
	case v.SignedBundleIdentifier != "":
		return v.SignedBundleIdentifier
	case v.CustomIdentifier != "":
		return v.CustomIdentifier
	default:
		return v.BundleIdentifier
	}
}

// tryDeactivateApp backs up the app's data container and uninstalls it so its
// Apple ID frees the signing slot. The backup stays on the host and is
// restored when the app is activated again; the record is flagged so automatic
// refresh/update leaves it alone.
func (t *Task) tryDeactivateApp(item TaskItem) {
	v := item.App
	backupAt, err := t.runDeactivate(v)
	if err != nil {
		log.Err(err).Msgf("Deactivating app failed: %s", v.IpaName)
		if setErr := service.SetAppOperationError(v.ID, err.Error()); setErr != nil {
			log.Err(setErr).Msgf("Save deactivate error failed: %s", v.IpaName)
		}
		t.trackBatchProgress(item, false, err)
		return
	}
	if err := service.UpdateAppDeactivated(v.ID, true, &backupAt); err != nil {
		log.Err(err).Msgf("Save deactivated state failed: %s", v.IpaName)
	}
	t.trackBatchProgress(item, true, nil)
}

// runDeactivate backs up the data container, then uninstalls the app. The
// backup runs first: if it fails the app stays installed rather than losing
// its data. The returned time is when the backup completed.
func (t *Task) runDeactivate(v model.InstalledApp) (time.Time, error) {
	if v.ID == 0 || v.UDID == "" {
		return time.Time{}, fmt.Errorf("app is not installed, nothing to deactivate")
	}
	if !manager.AppSwapSupported() {
		return time.Time{}, fmt.Errorf("plumesign does not support backing up and uninstalling apps")
	}
	bundleID := installedBundleIDOf(v)
	if bundleID == "" {
		return time.Time{}, fmt.Errorf("app has no bundle identifier")
	}
	dev, found := manager.GetDeviceByUDID(v.UDID)
	if !found || dev == nil {
		return time.Time{}, fmt.Errorf("device not found for UDID: %s", v.UDID)
	}
	if err := manager.PrepareManualDevice(context.Background(), dev); err != nil {
		return time.Time{}, err
	}
	if err := manager.BackupApp(context.Background(), dev, bundleID, manager.AppBackupDir(v.IpaPath)); err != nil {
		return time.Time{}, fmt.Errorf("backup failed, app kept installed (close the app on the device first, then retry): %w", err)
	}
	backupAt := time.Now()
	if err := manager.UninstallApp(context.Background(), dev, bundleID); err != nil {
		return time.Time{}, fmt.Errorf("uninstall failed after backup (data is saved on the host): %w", err)
	}
	return backupAt, nil
}

// swapVictimFor picks the installed app to swap out so activating target fits
// the free Apple ID slot limit. extraInstalled is how many of the target
// account's apps are already queued ahead of this activation: they occupy
// slots too, but only their target counts once it installs. It returns nil
// when the account still has a free slot.
func swapVictimFor(target model.InstalledApp, extraInstalled int) (*model.InstalledApp, error) {
	candidates, err := service.GetSwapCandidates(target.UDID, target.Account)
	if err != nil {
		return nil, err
	}
	active := 0
	for _, c := range candidates {
		if c.ID == target.ID {
			continue
		}
		active++
	}
	// The target itself is deactivated, so it holds no slot yet; the extra
	// queued installs ahead of it will.
	if active+extraInstalled < freeAppSlotLimit {
		return nil, nil
	}
	// Candidates come oldest refresh first, so the first one that is not the
	// target is the stalest. Never swap out an app that is mid-install.
	for i := range candidates {
		c := candidates[i]
		if c.ID == target.ID || instance.isInstalling(c.ID) {
			continue
		}
		return &c, nil
	}
	return nil, fmt.Errorf("no inactive app available to free a signing slot for %s", target.DisplayName())
}

// tryActivateApp re-installs a deactivated app. When the account is at the
// free 3-app limit it first backs up and uninstalls the stalest other app to
// free a slot, then signs and installs this app's stored package and restores
// its backup. It never downloads: the record's IpaPath is the local app.ipa
// saved at install time.
func (t *Task) tryActivateApp(item TaskItem) {
	v := item.App
	result, err := t.runActivate(item)
	if err != nil {
		log.Err(err).Msgf("Activating app failed: %s", v.IpaName)
		if setErr := service.SetAppOperationError(v.ID, err.Error()); setErr != nil {
			log.Err(setErr).Msgf("Save activate error failed: %s", v.IpaName)
		}
		t.handleInstallFailure(item, v, err)
		return
	}

	now := time.Now()
	expirationDate := result.ExpirationDate
	v.RefreshedDate = &now
	v.ExpirationDate = &expirationDate
	v.RefreshedResult = true
	v.RefreshedError = model.RefreshedErrorNone
	v.SignedBundleIdentifier = result.SignedBundleIdentifier
	if err := service.UpdateAppRefreshResult(v); err != nil {
		log.Err(err).Msgf("Update app refresh result failed: %s", v.IpaName)
	}
	if err := service.UpdateAppDeactivated(v.ID, false, nil); err != nil {
		log.Err(err).Msgf("Clear deactivated state failed: %s", v.IpaName)
	}
	t.trackBatchProgress(item, true, nil)
}

// runActivate performs the activation for item: free a slot if the account is
// full (swapping out the victim the request pinned, or the stalest installed
// app when none was pinned), sign and install the stored package, then restore
// the data backup. A failed restore does not undo the install: the app opens
// with fresh data and the backup stays on the host for a manual retry.
func (t *Task) runActivate(item TaskItem) (*installResult, error) {
	v := item.App
	if v.ID == 0 || v.UDID == "" {
		return nil, fmt.Errorf("app is not installed, nothing to activate")
	}
	if v.IsExternalSigning() {
		return nil, fmt.Errorf("activating an external-certificate app is not supported")
	}
	if !manager.AppSwapSupported() {
		return nil, fmt.Errorf("plumesign does not support backing up and uninstalling apps")
	}
	if v.IpaPath == "" {
		return nil, fmt.Errorf("app has no stored package to re-sign")
	}
	if _, err := os.Stat(v.IpaPath); err != nil {
		return nil, fmt.Errorf("stored package %s is missing; use Reinstall instead", v.IpaPath)
	}
	bundleID := installedBundleIDOf(v)
	if bundleID == "" {
		return nil, fmt.Errorf("app has no bundle identifier")
	}
	dev, found := manager.GetDeviceByUDID(v.UDID)
	if !found || dev == nil {
		return nil, fmt.Errorf("device not found for UDID: %s", v.UDID)
	}
	if err := manager.PrepareManualDevice(context.Background(), dev); err != nil {
		return nil, err
	}

	// Free a slot when the account already holds the free limit. The request
	// pins the victim it previewed to the user; without a pin the stalest app
	// is chosen here, and a pinned victim that is no longer installed is
	// skipped because the slot is already free.
	victim, err := t.swapVictim(item)
	if err != nil {
		return nil, err
	}
	if victim != nil {
		log.Infof("Activating %s frees its slot by deactivating %s", v.DisplayName(), victim.DisplayName())
		swappedOut := *victim
		if _, err := t.runDeactivate(swappedOut); err != nil {
			return nil, fmt.Errorf("freeing a signing slot by deactivating %s failed: %w", victim.DisplayName(), err)
		}
		if err := service.UpdateAppDeactivated(victim.ID, true, ptrTime(time.Now())); err != nil {
			log.Err(err).Msgf("Save deactivated state failed: %s", victim.DisplayName())
		}
	}

	// Sign and install the stored package, with the same certificate-limit
	// and account classification as a refresh.
	target := v
	target.RevokeCertificateSerial = item.RevokeCertificateSerial
	invalidAccounts := make(map[string]bool)
	installMgr := manager.NewInstallManager()
	defer installMgr.Close()
	result, err := t.runInternal(target, false, installMgr, invalidAccounts)
	if err != nil {
		return nil, err
	}

	// Restore the data backup into the freshly installed app. A failure here
	// leaves the app installed with fresh data; the record still counts as
	// activated and the backup remains for a retry.
	if v.BackupAt != nil {
		if err := manager.RestoreApp(context.Background(), dev, bundleID, manager.AppBackupDir(v.IpaPath)); err != nil {
			log.Err(err).Msgf("Restoring backup after activating %s failed; the app is installed with fresh data", v.DisplayName())
		}
	}
	return result, nil
}

// swapVictim resolves which installed app to swap out for this activation, if
// any. A pinned victim is re-read from the database: it is used only while it
// is still installed, active and on the same device and account, so a stale
// preview never uninstalls the wrong app. Without a pin the stalest active app
// is chosen, and the slot limit accounts for installs already queued ahead.
func (t *Task) swapVictim(item TaskItem) (*model.InstalledApp, error) {
	target := item.App
	if item.SwapVictimID != 0 {
		pinned, err := service.GetApp(item.SwapVictimID)
		if err != nil {
			return nil, nil
		}
		if pinned.UDID != target.UDID || pinned.Account != target.Account || pinned.Deactivated || pinned.IsExternalSigning() {
			return nil, nil
		}
		return pinned, nil
	}
	return swapVictimFor(target, t.queuedSlotExtras(target))
}

// queuedSlotExtras counts Apple ID installs for the same account and device
// that are queued or running ahead of this activation: each will occupy a slot
// by the time this activation installs its app.
func (t *Task) queuedSlotExtras(target model.InstalledApp) int {
	extra := 0
	instance.InstallingApps.Range(func(key, value any) bool {
		app, ok := value.(model.InstalledApp)
		if !ok || app.ID == target.ID || app.ID == 0 {
			return true
		}
		if app.UDID == target.UDID && app.Account == target.Account && !app.IsExternalSigning() && !app.Deactivated {
			extra++
		}
		return true
	})
	return extra
}

func ptrTime(t time.Time) *time.Time { return &t }

func (t *Task) resolveIPA(v model.InstalledApp) (*model.InstalledApp, error) {
	remote := ipa.IsRemoteURL(v.IpaPath)
	// A refresh re-uses the stored IPA, return directly to avoid unnecessary download
	if v.ID != 0 && !remote {
		return &v, nil
	}

	var result *ipa.DownloadResult
	var err error
	if remote {
		if v.Source.Tracked() {
			result, err = service.DownloadSourceIPA(v.Source, v.IpaPath, nil)
		} else {
			result, err = ipa.DownloadAndParse(v.IpaPath, nil)
		}
		if err != nil {
			return nil, fmt.Errorf("failed to download ipa: %w", err)
		}
	} else {
		result, err = ipa.ParseLocalIPA(v.IpaPath)
		if err != nil {
			return nil, fmt.Errorf("failed to parse ipa file: %w", err)
		}
	}

	if err := verifyIPA(v, result); err != nil {
		if remote {
			_ = os.Remove(result.LocalPath)
		}
		if result.IconPath != "" {
			_ = os.Remove(result.IconPath)
		}
		return nil, err
	}

	v.IpaPath = result.LocalPath
	v.IpaName = result.Name
	v.BundleIdentifier = result.BundleIdentifier
	v.Version = result.Version
	v.Icon = result.IconPath
	return &v, nil
}

// verifyIPA checks that the IPA can be installed as v: it must run on the
// device, and an update must keep the bundle identifier of the installed app.
func verifyIPA(v model.InstalledApp, result *ipa.DownloadResult) error {
	if err := ipa.CheckPlatform(result.Platforms, v.DeviceClass); err != nil {
		return err
	}
	if v.ID != 0 && result.BundleIdentifier != v.BundleIdentifier {
		return fmt.Errorf("bundle identifier changed from %s to %s; install it as a new app", v.BundleIdentifier, result.BundleIdentifier)
	}
	return nil
}

func (t *Task) trackBatchProgress(item TaskItem, success bool, err error) {
	t.batchMu.Lock()
	defer t.batchMu.Unlock()

	if t.currentBatch == nil || t.currentBatch.ID != item.BatchID {
		return
	}

	if success {
		t.currentBatch.SuccessCount++
		if isSourceUpdate(item.App) {
			t.currentBatch.UpdatedApps = append(t.currentBatch.UpdatedApps, i18n.LocalizeF("notify.update_installed", map[string]any{
				"name":    item.App.DisplayName(),
				"version": item.App.Source.Version,
			}))
		}
	} else {
		t.currentBatch.FailedApps = append(t.currentBatch.FailedApps, FailedAppInfo{
			AppName: item.App.IpaName,
			Account: item.App.Account,
			Error:   failureDescription(err),
		})
	}

	t.completeBatchIfDone()
}

// completeBatchIfDone sends the notification of the current batch and advances
// to the next queued batch once every app in the current one is done.
// batchMu must be held.
func (t *Task) completeBatchIfDone() {
	completedCount := t.currentBatch.SuccessCount + len(t.currentBatch.FailedApps)
	if completedCount < t.currentBatch.TotalCount {
		return
	}

	t.sendBatchNotification(t.currentBatch)

	if len(t.pendingBatches) == 0 {
		t.currentBatch = nil
		return
	}

	next := t.pendingBatches[0]
	t.pendingBatches[0] = nil
	t.pendingBatches = t.pendingBatches[1:]
	t.currentBatch = next
}

func (t *Task) sendBatchNotification(batch *BatchInfo) {
	if !batch.Notify || !app.Settings.Notification.Enabled {
		return
	}

	if len(batch.FailedApps) > 0 {
		// Some apps failed, send aggregated failure notification
		var message strings.Builder
		for _, failed := range batch.FailedApps {
			message.WriteString(i18n.LocalizeF("notify.batch_content", map[string]any{"name": failed.AppName, "error": failed.Error}))
		}
		title := i18n.LocalizeF("notify.batch_title", map[string]any{})
		_ = notify.Send(title, message.String())
	}

	if len(batch.UpdatedApps) > 0 {
		_ = notify.Send(i18n.Localize("notify.update_installed_title"), strings.Join(batch.UpdatedApps, ""))
	}
}

// installResult is what a successful installation records on the app.
type installResult struct {
	ExpirationDate time.Time
	// SignedBundleIdentifier is set by external certificate installations.
	SignedBundleIdentifier string
}

func (t *Task) runInternal(v model.InstalledApp, refresh bool, installMgr *manager.InstallManager, invalidAccounts map[string]bool) (*installResult, error) {
	if v.IsExternalSigning() {
		return t.runExternal(v, installMgr)
	}
	if v.Account == "" || v.UDID == "" {
		installMgr.WriteLog("account or UDID is empty")
		return nil, fmt.Errorf("%s", "account or UDID is empty")
	}

	if invalidAccounts[v.Account] {
		log.Warnf("The install account (%s) is invalid, skip install app: %s.", v.MaskAccount(), v.IpaName)
		installMgr.WriteLog(fmt.Sprintf("The install account (%s) is invalid, skip install.", v.MaskAccount()))
		return nil, fmt.Errorf("the install account (%s) is invalid, skip install: %w", v.MaskAccount(), manager.ErrAccountInvalid)
	}

	dev, found := manager.GetDeviceByUDID(v.UDID)
	if !found || dev == nil {
		return nil, fmt.Errorf("device not found for UDID: %s", v.UDID)
	}

	// A manual (Tailscale) device has no mDNS-provided tunnel port; resolve it
	// before installing so the engine can reach the device over RSD.
	if manager.ManualPortNeedsResolve(dev) {
		installMgr.WriteLog("Resolving tunnel port for manual device...\n")
	}
	if err := manager.PrepareManualDevice(context.Background(), dev); err != nil {
		installMgr.WriteLog(err.Error() + "\n")
		return nil, err
	}

	err := installMgr.TryStart(context.Background(), manager.InstallOptions{
		UDID:                    v.UDID,
		Account:                 v.Account,
		IP:                      dev.IP,
		Port:                    dev.Port,
		IpaPath:                 v.IpaPath,
		CustomName:              v.CustomName,
		CustomIdentifier:        v.CustomIdentifier,
		CustomIconPath:          v.CustomIconPath,
		RemoveExtensions:        v.RemoveExtensions,
		RefreshMode:             refresh,
		RevokeCertificateSerial: v.RevokeCertificateSerial,
	})
	if err != nil {
		installMgr.WriteLog(err.Error())
		if errors.Is(err, manager.ErrAccountInvalid) {
			invalidAccounts[v.Account] = true
			return nil, err
		}
		return nil, fmt.Errorf("%s %s", installMgr.ErrorLog(), err.Error())
	}

	if installMgr.IsSuccess() {
		expirationDate := time.Now().AddDate(0, 0, 7)
		if installMgr.ProvisioningProfile != nil {
			expirationDate = installMgr.ProvisioningProfile.ExpirationDate.Local()
		}
		return &installResult{ExpirationDate: expirationDate}, nil
	} else {
		return nil, fmt.Errorf("install failed with unknown error. %s", installMgr.ErrorLog())
	}
}

// runExternal installs v with its external signing identity. A refresh of an
// installed app is a full reinstallation with the same identity: the engine
// refresh mode belongs to Apple ID sessions, and the app keeps the deadline of
// the identity. The invalid account bookkeeping does not apply.
func (t *Task) runExternal(v model.InstalledApp, installMgr *manager.InstallManager) (*installResult, error) {
	if v.UDID == "" {
		installMgr.WriteLog("UDID is empty")
		return nil, fmt.Errorf("%s", "UDID is empty")
	}

	dev, found := manager.GetDeviceByUDID(v.UDID)
	if !found || dev == nil {
		return nil, signing.Errorf(signing.ClassTransport, signing.CodeDeviceUnreachable, "device not found for UDID: %s", v.UDID)
	}

	result, err := service.RunExternalInstall(context.Background(), installMgr, v, dev, true)
	if err != nil {
		return nil, err
	}
	return &installResult{
		ExpirationDate:         result.ExpiresAt.Local(),
		SignedBundleIdentifier: result.SignedBundleIdentifier,
	}, nil
}

// shouldUseRefreshMode reports whether v is a refresh of an installed app,
// which re-uses its stored IPA and only renews the provisioning profiles.
// An explicit reinstall (OpReinstall) runs the full install flow instead.
func shouldUseRefreshMode(v model.InstalledApp, reinstall bool) bool {
	return v.ID != 0 && !reinstall && !ipa.IsRemoteURL(v.IpaPath)
}

// usesRefreshMode reports whether the engine may run in refresh mode. During
// identity setup, the engine can revoke a certificate and create a replacement
// even in refresh mode, but refresh mode skips signing the app. An authorized
// revocation therefore requires the full install flow so the app is signed
// again with the new identity.
func usesRefreshMode(v model.InstalledApp, reinstall bool) bool {
	return v.RevokeCertificateSerial == "" && shouldUseRefreshMode(v, reinstall)
}

// isSourceUpdate reports whether v installs a new build of an installed app
// (see service.ApplyBuild), which must be signed again.
func isSourceUpdate(v model.InstalledApp) bool {
	return v.ID != 0 && ipa.IsRemoteURL(v.IpaPath)
}

// failureDescription is the notification text of an installation failure.
// External certificate failures name what the user has to fix.
func failureDescription(err error) string {
	switch signing.ClassOf(err) {
	case signing.ClassIdentity:
		return "signing identity error: " + err.Error()
	case signing.ClassSigning:
		return "signing error: " + err.Error()
	case signing.ClassTransport:
		return "device error: " + err.Error()
	default:
		return err.Error()
	}
}

// selectAutoRefreshApps splits the apps an automatic refresh looks at: refresh
// holds the Apple ID apps due for a refresh whose account is valid; external
// holds the external certificate apps due for a refresh, which cannot be
// refreshed automatically (the identity deadline does not move).
func selectAutoRefreshApps(apps []model.InstalledApp, advanceDays int) (refresh, external []model.InstalledApp) {
	refresh = make([]model.InstalledApp, 0)
	for _, v := range apps {
		// A deactivated app intentionally holds no provisioning profile; a
		// refresh would re-sign it and undo the user's choice, so skip it.
		if v.Deactivated {
			continue
		}
		if !v.NeedRefresh(advanceDays) {
			continue
		}
		if v.IsExternalSigning() {
			external = append(external, v)
			continue
		}
		if v.IsAccountInvalid() {
			log.Warnf("The install account (%s) is invalid, skip refresh app: %s.", v.MaskAccount(), v.IpaName)
			continue
		}
		refresh = append(refresh, v)
	}
	return refresh, external
}

// autoRefreshApps returns the apps an automatic refresh renews and logs, once
// per app, the external certificate apps it skips.
func (t *Task) autoRefreshApps(apps []model.InstalledApp) []model.InstalledApp {
	refresh, external := selectAutoRefreshApps(apps, app.Settings.Task.AdvanceDays)
	for _, v := range external {
		if _, logged := t.ExternalSkipLogged.LoadOrStore(v.ID, true); !logged {
			log.Warnf("App %s is signed with an external certificate and is not refreshed automatically: reinstalling it with the same certificate and provisioning profile does not extend its validity. Replace the provisioning profile or import a new signing identity, then reinstall it.", v.IpaName)
		}
	}
	return refresh
}

func (t *Task) autoRefreshDeviceApps(device model.Device) error {
	if !device.IsIPhone() {
		return nil
	}
	if !app.Settings.Task.Enabled || !app.Settings.Task.IphoneEnabled {
		return nil
	}
	return t.refreshDeviceApps(device)
}

// refreshes apps when device is discovery on network, for iPhone only.
func (t *Task) refreshDeviceApps(device model.Device) error {
	deviceApps, err := service.GetEnableAppListByUDID(device.UDID)
	if err != nil {
		return err
	}

	appsNeedRefresh := t.autoRefreshApps(deviceApps)

	if len(appsNeedRefresh) == 0 {
		return nil
	}

	// Prevent concurrent refresh for the same device UDID
	if _, loaded := t.RefreshingDevices.LoadOrStore(device.UDID, true); loaded {
		return nil
	}

	go func(udid, name string, apps []model.InstalledApp) {
		// Ensure we clear the refreshing flag when finished
		defer t.RefreshingDevices.Delete(udid)

		// The iPhone may connect and disconnect instantly (for example, briefly lighting up the screen when receiving a message).
		// Check to ensure the device can connect truly.
		time.Sleep(30 * time.Second)
		if _, found := manager.GetDeviceByUDID(udid); !found {
			return
		}
		if err := manager.CheckAfcServiceStatus(udid); err != nil {
			log.Err(err).Msgf("Check AFC service status failed, skip refresh device: %s.", udid)
			return
		}

		log.Infof("Start refresh apps for device: %s (found %d apps, %d need refresh)...", name, len(deviceApps), len(apps))
		t.StartInstallApps(apps, false)
	}(device.UDID, device.Name, appsNeedRefresh)
	return nil
}

func ScheduleRefreshApps() error {
	return instance.RunSchedule()
}

func RefreshApp(v model.InstalledApp) {
	instance.StartInstallApps([]model.InstalledApp{v}, true)
}

// ReinstallApp queues the installed app for a full installation: the stored
// IPA is signed and installed from scratch instead of the refresh flow.
func ReinstallApp(v model.InstalledApp) {
	instance.startInstallApps([]model.InstalledApp{v}, true, true)
}

// DeactivateApp queues backing up the app's data container and uninstalling
// it, so its Apple ID frees the signing slot. The backup is restored when the
// app is activated again.
func DeactivateApp(v model.InstalledApp) int {
	return instance.startAppStateApps([]model.InstalledApp{v}, OpDeactivate, "", 0)
}

// SwapVictimPreview reports the installed app that would be swapped out to
// activate target by freeing a signing slot, or nil when the account still
// has a free slot. It is the read-only preview behind the activation
// confirmation dialog; the worker re-resolves the victim at run time.
func SwapVictimPreview(target model.InstalledApp) (*model.InstalledApp, error) {
	return swapVictimFor(target, instance.queuedSlotExtras(target))
}

// ActivateApp queues installing the app's stored package again and restoring
// its data backup. revokeSerial authorizes revoking one certificate when the
// account is at its signing-certificate limit. swapVictimID, when non-zero,
// pins the installed app to swap out first when the account is at the free
// 3-app limit; zero lets the worker pick the stalest one.
func ActivateApp(v model.InstalledApp, revokeSerial string, swapVictimID uint) int {
	return instance.startAppStateApps([]model.InstalledApp{v}, OpActivate, revokeSerial, swapVictimID)
}

// StartInstallApps queues apps for installation and returns how many were queued.
func StartInstallApps(apps []model.InstalledApp, notify bool) int {
	return instance.StartInstallApps(apps, notify)
}

func GetCurrentInstallingApps() []model.InstalledApp {
	installingApps := []model.InstalledApp{}

	instance.InstallingApps.Range(func(key, value any) bool {
		installingApps = append(installingApps, value.(model.InstalledApp))
		return true
	})
	return installingApps
}

// IsInstalling reports whether app id is queued or installing.
func IsInstalling(id uint) bool {
	return instance.isInstalling(id)
}

func (t *Task) isInstalling(id uint) bool {
	_, ok := t.InstallingApps.Load(installOperationKey{AppID: id})
	return ok
}

func ReloadTask() error {
	log.Info("Reload task...")
	return instance.RunSchedule()
}

func RefreshDeviceApps(device model.Device) error {
	return instance.refreshDeviceApps(device)
}
