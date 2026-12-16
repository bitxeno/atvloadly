package service

import (
	"testing"

	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/model"
)

// TestOperationErrorLifecycle verifies a failed operation records its
// reason and a later successful one clears it, so the home page can show the
// failure once and never keep a stale message.
func TestOperationErrorLifecycle(t *testing.T) {
	setupTestDB(t)

	app := &model.InstalledApp{IpaName: "app", BundleIdentifier: "com.example.app", UDID: "DEVICE", Account: "user@example.com"}
	if err := db.Store().Create(app).Error; err != nil {
		t.Fatal(err)
	}

	if err := SetAppOperationError(app.ID, "backup failed: close the app first"); err != nil {
		t.Fatalf("SetAppOperationError: %v", err)
	}
	got, err := GetApp(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.OperationError != "backup failed: close the app first" {
		t.Fatalf("OperationError = %q, want the recorded reason", got.OperationError)
	}

	if err := SetAppOperationError(app.ID, ""); err != nil {
		t.Fatal(err)
	}
	got, _ = GetApp(app.ID)
	if got.OperationError != "" {
		t.Fatalf("OperationError = %q after success, want empty", got.OperationError)
	}
}

// TestAppBackupRecords verifies an app can list several backup records and
// that deleting the app's backups removes only its own.
func TestAppBackupRecords(t *testing.T) {
	setupTestDB(t)

	app := &model.InstalledApp{IpaName: "app", BundleIdentifier: "com.example.app", UDID: "DEVICE", Account: "user@example.com"}
	if err := db.Store().Create(app).Error; err != nil {
		t.Fatal(err)
	}
	other := &model.InstalledApp{IpaName: "other", BundleIdentifier: "com.example.other", UDID: "DEVICE", Account: "user@example.com"}
	if err := db.Store().Create(other).Error; err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"backup-1.zip", "backup-2.zip"} {
		backup := &model.AppBackup{AppID: app.ID, FileName: name, Size: 100, AppVersion: "1.2.3"}
		if err := CreateAppBackup(backup); err != nil {
			t.Fatal(err)
		}
	}
	if err := CreateAppBackup(&model.AppBackup{AppID: other.ID, FileName: "other.zip", Size: 10}); err != nil {
		t.Fatal(err)
	}

	backups, err := GetAppBackups(app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 2 {
		t.Fatalf("GetAppBackups = %d, want 2", len(backups))
	}
	if backups[0].FileName != "backup-2.zip" {
		t.Fatalf("newest backup first: got %q", backups[0].FileName)
	}
	// The version the data was taken from is kept with the backup.
	if backups[0].AppVersion != "1.2.3" {
		t.Fatalf("backup app version = %q, want 1.2.3", backups[0].AppVersion)
	}
	if _, err := GetAppBackup(backups[0].ID); err != nil {
		t.Fatalf("GetAppBackup: %v", err)
	}

	if err := DeleteAppBackups(app.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := GetAppBackups(app.ID); len(got) != 0 {
		t.Fatalf("after DeleteAppBackups: %d left", len(got))
	}
	if got, _ := GetAppBackups(other.ID); len(got) != 1 {
		t.Fatalf("other app backups = %d, want 1", len(got))
	}
}
