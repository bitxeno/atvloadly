package service

import (
	"testing"

	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/model"
)

// Reinstalling an app with the Apple ID typed in other capitals updates the
// existing record instead of adding a second one for the same app.
func TestSaveAppMatchesAccountIgnoringCase(t *testing.T) {
	setupTestDB(t)
	first, err := SaveApp(model.InstalledApp{IpaName: "Sample", UDID: "U1", BundleIdentifier: "com.example.app", Account: "user@example.com"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := SaveApp(model.InstalledApp{IpaName: "Sample", UDID: "U1", BundleIdentifier: "com.example.app", Account: "User@Example.com"})
	if err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Store().Model(&model.InstalledApp{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 || second.ID != first.ID {
		t.Fatalf("records = %d, IDs %d and %d, want one record updated in place", count, first.ID, second.ID)
	}
}
