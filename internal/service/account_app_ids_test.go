package service

import (
	"reflect"
	"testing"

	"github.com/bitxeno/atvloadly/internal/model"
)

func installedApp(id uint, name, account, bundleID string) model.InstalledApp {
	app := model.InstalledApp{IpaName: name, Account: account, BundleIdentifier: bundleID, Device: "Living Room"}
	app.ID = id
	return app
}

func appIDsOf(identifiers ...string) *model.AccountAppIDs {
	list := &model.AccountAppIDs{TeamID: "TEAM123456"}
	for _, identifier := range identifiers {
		list.AppIDs = append(list.AppIDs, model.AccountAppID{Identifier: identifier})
	}
	return list
}

func TestAttributeAppIDs(t *testing.T) {
	const email = "user@example.com"
	tv := installedApp(1, "TV App", email, "com.example.tv")
	// The same app on a second device shares the App IDs of the first.
	tvBedroom := installedApp(2, "TV App", email, "com.example.tv")
	tvBedroom.Device = "Bedroom"
	custom := installedApp(3, "Second copy", email, "com.example.tv")
	custom.CustomIdentifier = "com.example.tv.TEAM123456.copy"
	// The engine strips characters App IDs cannot hold.
	odd := installedApp(4, "Odd", email, "com.exa_mple.o+dd")
	otherAccount := installedApp(5, "Other", "other@example.com", "com.example.other")
	external := installedApp(6, "External", email, "com.example.external")
	external.SigningMode = model.SigningModeExternalCertificate

	list := appIDsOf(
		"com.example.tv.TEAM123456",
		"com.example.tv.TEAM123456.TopShelf",
		"com.example.tv.TEAM123456.copy",
		"com.example.tv.TEAM123456.copy.TopShelf",
		"com.example.odd.TEAM123456",
		"com.example.other.TEAM123456",
		"com.example.external.TEAM123456",
		"org.sidestore.TEAM123456",
	)

	attributeAppIDs(list, []model.InstalledApp{tv, tvBedroom, custom, odd, otherAccount, external}, "User@Example.com")

	wantOwners := [][]uint{{1, 2}, {1, 2}, {3}, {3}, {4}, nil, nil, nil}
	for i, appID := range list.AppIDs {
		if !reflect.DeepEqual(appID.InstalledAppIDs, wantOwners[i]) {
			t.Errorf("%s owners = %v, want %v", appID.Identifier, appID.InstalledAppIDs, wantOwners[i])
		}
	}

	wantUsage := []model.AccountAppIDUsage{
		{InstalledAppID: 1, Name: "TV App", Device: "Living Room", Count: 2},
		{InstalledAppID: 2, Name: "TV App", Device: "Bedroom", Count: 2},
		{InstalledAppID: 3, Name: "Second copy", Device: "Living Room", Count: 2},
		{InstalledAppID: 4, Name: "Odd", Device: "Living Room", Count: 1},
	}
	if !reflect.DeepEqual(list.Apps, wantUsage) {
		t.Errorf("Apps = %+v, want %+v", list.Apps, wantUsage)
	}
}

// An installed app whose App IDs expired is listed with no App ID.
func TestAttributeAppIDsListsAppsWithoutAppIDs(t *testing.T) {
	list := appIDsOf()
	attributeAppIDs(list, []model.InstalledApp{installedApp(1, "TV App", "a@b.c", "com.example.tv")}, "a@b.c")
	if len(list.Apps) != 1 || list.Apps[0].Count != 0 {
		t.Fatalf("Apps = %+v, want the app with no App ID", list.Apps)
	}
}

func TestAppleIDAppIdentifier(t *testing.T) {
	app := installedApp(1, "App", "a@b.c", "com.exa_mple app")
	if got := appleIDAppIdentifier(app, "TEAM"); got != "com.exampleapp.TEAM" {
		t.Errorf("appleIDAppIdentifier() = %q", got)
	}
	if got := appleIDAppIdentifier(app, ""); got != "" {
		t.Errorf("without a team = %q, want none", got)
	}
	app.CustomIdentifier = "com.custom.id"
	if got := appleIDAppIdentifier(app, "TEAM"); got != "com.custom.id" {
		t.Errorf("with a custom identifier = %q, want it unchanged", got)
	}
}
