package service

import (
	"testing"
	"time"

	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/model"
)

// TestOperationErrorLifecycle verifies a failed swap operation records its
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
	if got.Deactivated {
		t.Fatal("a failed deactivate must not mark the app deactivated")
	}

	// A successful deactivate records the state and clears the error.
	at := time.Now()
	if err := UpdateAppDeactivated(app.ID, true, &at); err != nil {
		t.Fatal(err)
	}
	got, _ = GetApp(app.ID)
	if got.OperationError != "" {
		t.Fatalf("OperationError = %q after success, want empty", got.OperationError)
	}
	if !got.Deactivated || got.BackupAt == nil {
		t.Fatalf("deactivated=%v backupAt=%v, want true and set", got.Deactivated, got.BackupAt)
	}

	// A successful activate clears the deactivated flag and any error.
	if err := SetAppOperationError(app.ID, "activate boom"); err != nil {
		t.Fatal(err)
	}
	if err := UpdateAppDeactivated(app.ID, false, nil); err != nil {
		t.Fatal(err)
	}
	got, _ = GetApp(app.ID)
	if got.OperationError != "" || got.Deactivated || got.BackupAt != nil {
		t.Fatalf("after activate: error=%q deactivated=%v backupAt=%v, want all cleared", got.OperationError, got.Deactivated, got.BackupAt)
	}
}
