package task

import (
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
	"github.com/bitxeno/atvloadly/internal/i18n"
	"github.com/bitxeno/atvloadly/internal/log"
	"github.com/bitxeno/atvloadly/internal/manager"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/bitxeno/atvloadly/internal/notify"
	"github.com/bitxeno/atvloadly/internal/service"
)

// runScheduled is the job of the refresh schedule: the automatic refresh when
// it is enabled, then the automatic backups, which do not depend on it. They
// share one job because cron runs separate jobs at the same time, and a backup
// queued first would make the refresh of the same app be skipped.
func (t *Task) runScheduled() {
	if app.Settings.Task.Enabled {
		t.Run()
	}
	t.RunAutoBackups()
}

// RunAutoBackups queues a backup of every app whose automatic backup interval
// has passed. Apps whose device is not reachable right now, and apps already
// queued for another operation, are left for a later run.
func (t *Task) RunAutoBackups() {
	apps, err := service.GetEnableAppList()
	if err != nil {
		log.Err(err).Msg("Failed to get the app list for automatic backups")
		return
	}

	now := time.Now()
	due := make([]model.InstalledApp, 0)
	for _, v := range apps {
		if v.AutoBackup.Mode != model.AutoBackupInterval {
			continue
		}
		backups, err := service.GetAppBackups(v.ID)
		if err != nil {
			log.Err(err).Msgf("Failed to list the backups of %s", v.IpaName)
			continue
		}
		if !intervalBackupDue(v.AutoBackup, backups, now) {
			continue
		}
		if _, found := manager.GetDeviceByUDID(v.UDID); !found {
			continue
		}
		// An iPhone is only reachable while it is unlocked.
		if v.IsIPhoneApp() {
			if err := manager.CheckAfcServiceStatus(v.UDID); err != nil {
				continue
			}
		}
		due = append(due, v)
	}
	if len(due) == 0 {
		return
	}

	log.Infof("Start automatic backup of %d app(s)...", len(due))
	t.enqueueOps(due, false, OpAutoBackup, "", 0)
}

// backupBeforeRefresh backs up the data of an installed app that asks for a
// backup before each refresh, then lets the refresh or update go on. A failed
// backup never blocks it: an app that is not refreshed stops opening.
func (t *Task) backupBeforeRefresh(v model.InstalledApp) {
	stored, due := refreshBackupTarget(v)
	if !due {
		return
	}

	log.Infof("Backing up %s before its refresh", stored.IpaName)
	if _, err := t.runBackup(t.ctx, stored, true, nil); err != nil {
		if t.ctx.Err() != nil {
			log.Infof("Backup of %s canceled", stored.IpaName)
			manager.CleanupBackupStaging(installedBundleIDOf(stored))
			return
		}
		log.Err(err).Msgf("Backup before refresh failed: %s", stored.IpaName)
		notifyAutoBackupFailed(stored, err)
	}
}

// refreshBackupTarget returns the installed record to back up before v is
// refreshed or updated, and whether a backup is due. A source update is queued
// with the build it installs, whose IPA path is a download URL and whose
// version is the new one; the backup belongs to what is installed now, so the
// stored record is used.
func refreshBackupTarget(v model.InstalledApp) (model.InstalledApp, bool) {
	if v.ID == 0 || v.AutoBackup.Mode != model.AutoBackupBeforeRefresh {
		return v, false
	}
	stored, err := service.GetApp(v.ID)
	if err != nil {
		log.Err(err).Msgf("Failed to load the installed record of %s", v.IpaName)
		return v, false
	}
	backups, err := service.GetAppBackups(stored.ID)
	if err != nil {
		log.Err(err).Msgf("Failed to list the backups of %s", stored.IpaName)
		return v, false
	}
	return *stored, refreshBackupDue(*stored, backups)
}

// latestAutoBackup returns the newest automatic backup in backups, which are
// sorted newest first.
func latestAutoBackup(backups []model.AppBackup) (model.AppBackup, bool) {
	for _, b := range backups {
		if b.Automatic {
			return b, true
		}
	}
	return model.AppBackup{}, false
}

// intervalBackupDue reports whether the interval of setting has passed since
// the newest automatic backup. Days are counted on the calendar, not in hours,
// so a backup taken at 03:05 does not push the next one past a 03:00 run.
func intervalBackupDue(setting model.AppAutoBackup, backups []model.AppBackup, now time.Time) bool {
	last, ok := latestAutoBackup(backups)
	if !ok {
		return true
	}
	return calendarDaysBetween(last.CreatedAt, now) >= setting.IntervalDays
}

// refreshBackupDue reports whether the app has no automatic backup newer than
// its last successful refresh. A refresh that fails is retried, and the retry
// must not take the same backup again. An app that never refreshed
// successfully is retried on every run, so one automatic backup covers it.
func refreshBackupDue(v model.InstalledApp, backups []model.AppBackup) bool {
	last, ok := latestAutoBackup(backups)
	if !ok {
		return true
	}
	if v.RefreshedDate == nil {
		return false
	}
	return !last.CreatedAt.After(*v.RefreshedDate)
}

// calendarDaysBetween returns the number of local calendar days from a to b.
func calendarDaysBetween(a, b time.Time) int {
	a, b = a.Local(), b.Local()
	dayA := time.Date(a.Year(), a.Month(), a.Day(), 0, 0, 0, 0, time.UTC)
	dayB := time.Date(b.Year(), b.Month(), b.Day(), 0, 0, 0, 0, time.UTC)
	return int(dayB.Sub(dayA).Hours() / 24)
}

// autoBackupsToPrune returns the automatic backups beyond the keep newest
// ones. backups are sorted newest first; backups started by the user are never
// returned.
func autoBackupsToPrune(backups []model.AppBackup, keep int) []model.AppBackup {
	prune := make([]model.AppBackup, 0)
	kept := 0
	for _, b := range backups {
		if !b.Automatic {
			continue
		}
		if kept < keep {
			kept++
			continue
		}
		prune = append(prune, b)
	}
	return prune
}

// pruneAutoBackups deletes the automatic backups the app no longer keeps.
func pruneAutoBackups(v model.InstalledApp) {
	if v.AutoBackup.Keep < 1 {
		return
	}
	backups, err := service.GetAppBackups(v.ID)
	if err != nil {
		log.Err(err).Msgf("Failed to list the backups of %s", v.IpaName)
		return
	}
	for _, b := range autoBackupsToPrune(backups, v.AutoBackup.Keep) {
		if err := service.RemoveAppBackup(v, b); err != nil {
			log.Err(err).Msgf("Failed to remove old backup %s of %s", b.FileName, v.IpaName)
		}
	}
}

// notifyAutoBackupFailed tells the user that an automatic backup failed: it
// runs unattended, so nothing else would.
func notifyAutoBackupFailed(v model.InstalledApp, err error) {
	if !app.Settings.Notification.Enabled {
		return
	}
	_ = notify.Send(notify.Notification{
		Event:   notify.EventBackupFailed,
		Title:   i18n.Localize("notify.backup_title"),
		Message: i18n.LocalizeF("notify.batch_content", map[string]any{"name": v.DisplayName(), "error": err.Error()}),
		Apps:    []string{v.DisplayName()},
	})
}
