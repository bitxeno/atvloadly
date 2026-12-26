package task

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/bitxeno/atvloadly/internal/service"
)

func backupAt(id uint, at time.Time, automatic bool) model.AppBackup {
	return model.AppBackup{ID: id, CreatedAt: at, Automatic: automatic}
}

// The interval is counted in calendar days from the newest automatic backup;
// backups started by the user do not move it.
func TestIntervalBackupDue(t *testing.T) {
	now := time.Date(2026, 12, 22, 3, 0, 0, 0, time.Local)
	daily := model.AppAutoBackup{Mode: model.AutoBackupInterval, IntervalDays: 1, Keep: 3}
	weekly := model.AppAutoBackup{Mode: model.AutoBackupInterval, IntervalDays: 7, Keep: 3}

	tests := []struct {
		name    string
		setting model.AppAutoBackup
		backups []model.AppBackup
		want    bool
	}{
		{"no backup yet", daily, nil, true},
		{"only a manual backup", daily, []model.AppBackup{backupAt(1, now.Add(-time.Hour), false)}, true},
		{"taken earlier today", daily, []model.AppBackup{backupAt(1, now.Add(-2*time.Hour), true)}, false},
		// 03:05 yesterday is less than 24 hours before the 03:00 run.
		{"taken yesterday after this time", daily, []model.AppBackup{backupAt(1, now.Add(-24*time.Hour+5*time.Minute), true)}, true},
		{"six days ago, weekly", weekly, []model.AppBackup{backupAt(1, now.AddDate(0, 0, -6), true)}, false},
		{"seven days ago, weekly", weekly, []model.AppBackup{backupAt(1, now.AddDate(0, 0, -7), true)}, true},
		{"newer manual backup is ignored", weekly, []model.AppBackup{backupAt(2, now.Add(-time.Hour), false), backupAt(1, now.AddDate(0, 0, -8), true)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := intervalBackupDue(tt.setting, tt.backups, now); got != tt.want {
				t.Fatalf("intervalBackupDue = %v, want %v", got, tt.want)
			}
		})
	}
}

// A refresh that failed is retried: the retry must not back up again.
func TestRefreshBackupDue(t *testing.T) {
	refreshed := time.Date(2026, 12, 15, 4, 0, 0, 0, time.Local)
	v := model.InstalledApp{RefreshedDate: &refreshed}

	if !refreshBackupDue(v, nil) {
		t.Fatal("an app without backups should be backed up")
	}
	before := []model.AppBackup{backupAt(1, refreshed.Add(-time.Minute), true)}
	if !refreshBackupDue(v, before) {
		t.Fatal("a backup older than the last refresh should be followed by a new one")
	}
	after := []model.AppBackup{backupAt(2, refreshed.AddDate(0, 0, 6), true)}
	if refreshBackupDue(v, after) {
		t.Fatal("a backup taken since the last refresh should not be repeated")
	}
	manual := []model.AppBackup{backupAt(3, refreshed.AddDate(0, 0, 6), false)}
	if !refreshBackupDue(v, manual) {
		t.Fatal("a manual backup should not replace the automatic one")
	}
	// A record that never refreshed successfully is retried on every run.
	if !refreshBackupDue(model.InstalledApp{}, nil) {
		t.Fatal("an app that was never refreshed and has no backup should be backed up")
	}
	if refreshBackupDue(model.InstalledApp{}, after) {
		t.Fatal("an app that was never refreshed should not be backed up on every retry")
	}
}

// A source update is queued with the build it installs. The backup taken
// before it must use the installed record: its local IPA path decides where
// the archive goes, and its version is the one the data belongs to.
func TestRefreshBackupTargetUsesInstalledRecord(t *testing.T) {
	if err := db.Open(db.Config{Path: t.TempDir(), FileName: "test.db"}).AutoMigrate(&model.InstalledApp{}, &model.AppBackup{}); err != nil {
		t.Fatal(err)
	}
	installed := model.InstalledApp{
		IpaName: "app", IpaPath: "/data/ipa/1/app.ipa", Version: "1.0", UDID: "DEVICE",
		AutoBackup: model.AppAutoBackup{Mode: model.AutoBackupBeforeRefresh, Keep: 3},
	}
	if err := db.Store().Create(&installed).Error; err != nil {
		t.Fatal(err)
	}

	update := installed
	update.IpaPath = "https://example.com/releases/2.0/app.ipa"
	update.Version = "2.0"

	target, due := refreshBackupTarget(update)
	if !due {
		t.Fatal("an app without backups should be backed up before its update")
	}
	if target.IpaPath != installed.IpaPath || target.Version != installed.Version {
		t.Fatalf("backup target = %s (%s), want the installed record %s (%s)", target.IpaPath, target.Version, installed.IpaPath, installed.Version)
	}

	off := update
	off.AutoBackup = model.AppAutoBackup{}
	if _, due := refreshBackupTarget(off); due {
		t.Fatal("an app without the setting should not be backed up")
	}
}

// Shutdown cancels the backup before a refresh. The refresh must not go on
// either, or the process would exit in the middle of the install.
func TestShutdownStopsRefreshAfterItsBackup(t *testing.T) {
	if err := db.Open(db.Config{Path: t.TempDir(), FileName: "test.db"}).AutoMigrate(&model.InstalledApp{}, &model.AppBackup{}); err != nil {
		t.Fatal(err)
	}
	refreshed := time.Now().AddDate(0, 0, -6)
	v := model.InstalledApp{
		IpaName:          "app",
		UDID:             "DEVICE",
		BundleIdentifier: "com.example.app",
		IpaPath:          filepath.Join(t.TempDir(), "app.ipa"),
		RefreshedDate:    &refreshed,
		RefreshedResult:  true,
		AutoBackup:       model.AppAutoBackup{Mode: model.AutoBackupBeforeRefresh, Keep: 3},
	}
	if err := db.Store().Create(&v).Error; err != nil {
		t.Fatal(err)
	}

	tk := new()
	tk.cancel()
	tk.tryInstallApp(TaskItem{App: v})

	stored, err := service.GetApp(v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.RefreshedResult {
		t.Fatal("the refresh went on after its backup was canceled")
	}
}

// A record whose IPA is a download URL has no backup directory: nothing may
// be created under the working directory.
func TestRunBackupRejectsRemoteIPA(t *testing.T) {
	t.Chdir(t.TempDir())
	v := model.InstalledApp{UDID: "DEVICE", IpaPath: "https://example.com/releases/2.0/app.ipa", BundleIdentifier: "com.example.app"}
	v.ID = 1

	// The check must come before the device lookup, which also fails here.
	_, err := new().runBackup(context.Background(), v, true, nil)
	if err == nil || !strings.Contains(err.Error(), "no local ipa") {
		t.Fatalf("runBackup(remote ipa) err = %v, want the missing local ipa error", err)
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("runBackup(remote ipa) created %v in the working directory", entries)
	}
}

// Only automatic backups beyond the newest ones kept are removed.
func TestAutoBackupsToPrune(t *testing.T) {
	now := time.Now()
	backups := []model.AppBackup{
		backupAt(6, now, true),
		backupAt(5, now.Add(-1*time.Hour), false),
		backupAt(4, now.Add(-2*time.Hour), true),
		backupAt(3, now.Add(-3*time.Hour), true),
		backupAt(2, now.Add(-4*time.Hour), false),
		backupAt(1, now.Add(-5*time.Hour), true),
	}

	prune := autoBackupsToPrune(backups, 2)
	if len(prune) != 2 || prune[0].ID != 3 || prune[1].ID != 1 {
		t.Fatalf("pruned %+v, want the automatic backups 3 and 1", prune)
	}
	if got := autoBackupsToPrune(backups, 4); len(got) != 0 {
		t.Fatalf("pruned %+v, want none", got)
	}
}

// An automatic backup is queued like a manual one and shows the same progress.
func TestAutoBackupQueues(t *testing.T) {
	tk := new()
	v := model.InstalledApp{IpaName: "app", BundleIdentifier: "com.example.app", UDID: "DEVICE"}
	v.ID = 21

	if n := tk.enqueueOps([]model.InstalledApp{v}, false, OpAutoBackup, "", 0); n != 1 {
		t.Fatalf("queued %d items, want 1", n)
	}
	item := <-tk.InstallAppQueue
	if item.Operation != OpAutoBackup {
		t.Fatalf("operation = %v, want OpAutoBackup", item.Operation)
	}
	progress, ok := tk.operationProgressOf(v.ID)
	if !ok || progress.Operation != OperationBackup || progress.State != OperationStateQueued {
		t.Fatalf("queued automatic backup progress = %+v (ok=%v)", progress, ok)
	}
}
