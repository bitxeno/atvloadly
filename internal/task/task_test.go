package task

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/bitxeno/atvloadly/internal/ipa"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/robfig/cron/v3"
)

func TestShouldUseRefreshMode(t *testing.T) {
	newApp := model.InstalledApp{}
	if shouldUseRefreshMode(newApp, false) || isSourceUpdate(newApp) {
		t.Fatal("new app install should neither use refresh mode nor be an update")
	}

	newURLApp := model.InstalledApp{IpaPath: "https://example.com/app.ipa"}
	if shouldUseRefreshMode(newURLApp, false) || isSourceUpdate(newURLApp) {
		t.Fatal("new app install from a URL should neither use refresh mode nor be an update")
	}

	existingApp := model.InstalledApp{IpaPath: "/data/ipa/1/app.ipa"}
	existingApp.ID = 1
	if !shouldUseRefreshMode(existingApp, false) || isSourceUpdate(existingApp) {
		t.Fatal("existing app refresh should use refresh mode")
	}

	if shouldUseRefreshMode(existingApp, true) || isSourceUpdate(existingApp) {
		t.Fatal("existing app reinstall should run the full install flow without being an update")
	}

	updatedApp := model.InstalledApp{IpaPath: "https://github.com/owner/repo/releases/download/v2/App.ipa"}
	updatedApp.ID = 1
	if shouldUseRefreshMode(updatedApp, false) || !isSourceUpdate(updatedApp) {
		t.Fatal("installing a new build of an existing app should sign it again")
	}
}

func TestUsesRefreshModeWithCertificateRevocation(t *testing.T) {
	existingApp := model.InstalledApp{IpaPath: "/data/ipa/1/app.ipa"}
	existingApp.ID = 1

	if !usesRefreshMode(existingApp, false) {
		t.Fatal("an ordinary refresh should use refresh mode")
	}

	// Refresh mode can revoke a certificate during identity setup, but it skips
	// signing the app afterward. An authorized revocation must therefore run
	// the full install flow and sign with the replacement certificate.
	revokingApp := existingApp
	revokingApp.RevokeCertificateSerial = "AB12cd34"
	if usesRefreshMode(revokingApp, false) {
		t.Fatal("a refresh that may revoke a certificate must sign the app again")
	}

	if usesRefreshMode(revokingApp, true) {
		t.Fatal("an explicit reinstall never uses refresh mode")
	}
}

func TestVerifyIPA(t *testing.T) {
	tvApp := model.InstalledApp{DeviceClass: "AppleTV", BundleIdentifier: "com.example.app"}
	installed := tvApp
	installed.ID = 3

	cases := []struct {
		name    string
		v       model.InstalledApp
		result  ipa.DownloadResult
		wantErr bool
	}{
		{"new install", tvApp, ipa.DownloadResult{BundleIdentifier: "com.other.app", Platforms: []string{"AppleTVOS"}}, false},
		{"unknown platform", tvApp, ipa.DownloadResult{BundleIdentifier: "com.other.app"}, false},
		{"iOS IPA on Apple TV", tvApp, ipa.DownloadResult{Platforms: []string{"iPhoneOS"}}, true},
		{"update", installed, ipa.DownloadResult{BundleIdentifier: "com.example.app", Platforms: []string{"AppleTVOS"}}, false},
		{"update with another bundle", installed, ipa.DownloadResult{BundleIdentifier: "com.example.app.beta", Platforms: []string{"AppleTVOS"}}, true},
	}
	for _, c := range cases {
		err := verifyIPA(c.v, &c.result)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: verifyIPA = %v, wantErr %v", c.name, err, c.wantErr)
		}
	}

	err := verifyIPA(installed, &ipa.DownloadResult{BundleIdentifier: "com.example.app.beta"})
	if err == nil || err.Error() != "bundle identifier changed from com.example.app to com.example.app.beta; install it as a new app" {
		t.Errorf("unexpected error: %v", err)
	}
	if err := verifyIPA(tvApp, &ipa.DownloadResult{Platforms: []string{"iPhoneOS"}}); !errors.Is(err, ipa.ErrPlatformMismatch) {
		t.Errorf("platform mismatch error = %v", err)
	}
}

func TestStartInstallAppsQueuedCount(t *testing.T) {
	tk := new()
	app := func(id uint) model.InstalledApp {
		v := model.InstalledApp{IpaName: "app"}
		v.ID = id
		return v
	}

	if n := tk.StartInstallApps(nil, false); n != 0 {
		t.Fatalf("queued %d apps, want 0", n)
	}
	if n := tk.StartInstallApps([]model.InstalledApp{app(1), app(2), app(1)}, false); n != 2 {
		t.Fatalf("queued %d apps, want 2", n)
	}
	if tk.currentBatch == nil || tk.currentBatch.TotalCount != 2 {
		t.Fatalf("batch = %+v, want 2 queued apps", tk.currentBatch)
	}

	// Apps already installing are not queued again and the batch in flight
	// stays current.
	batch := tk.currentBatch
	if n := tk.StartInstallApps([]model.InstalledApp{app(1), app(2)}, false); n != 0 {
		t.Fatalf("queued %d apps, want 0", n)
	}
	if tk.currentBatch != batch || batch.TotalCount != 2 {
		t.Fatalf("batch = %+v, want the batch in flight %+v", tk.currentBatch, batch)
	}
	if len(tk.InstallAppQueue) != 2 {
		t.Fatalf("%d queued items, want 2", len(tk.InstallAppQueue))
	}
	if !tk.isInstalling(1) || !tk.isInstalling(2) || tk.isInstalling(3) {
		t.Fatal("unexpected isInstalling result")
	}
}

func TestStartInstallAppsQueuesDistinctNewApps(t *testing.T) {
	tk := new()
	newApp := func(name, ipaPath, udid string) model.InstalledApp {
		return model.InstalledApp{
			IpaName: name,
			IpaPath: ipaPath,
			UDID:    udid,
			Account: "account@example.com",
		}
	}

	first := newApp("first.ipa", "https://example.com/first.ipa", "device-1")
	second := newApp("second.ipa", "https://example.com/second.ipa", "device-1")
	onAnotherDevice := newApp("first.ipa", "https://example.com/first.ipa", "device-2")

	if n := tk.StartInstallApps([]model.InstalledApp{first, second, onAnotherDevice, first}, false); n != 3 {
		t.Fatalf("queued %d apps, want three distinct new apps and one deduplicated retry", n)
	}
	if len(tk.InstallAppQueue) != 3 {
		t.Fatalf("queued items = %d, want 3", len(tk.InstallAppQueue))
	}
}

func TestStartInstallAppsKeepsBatchInFlight(t *testing.T) {
	tk := new()
	app := func(id uint) model.InstalledApp {
		v := model.InstalledApp{IpaName: "app"}
		v.ID = id
		return v
	}

	if n := tk.StartInstallApps([]model.InstalledApp{app(1), app(2)}, false); n != 2 {
		t.Fatalf("queued %d apps, want 2", n)
	}
	// An update or a scheduled run while the batch installs queues nothing.
	if n := tk.StartInstallApps([]model.InstalledApp{app(2)}, false); n != 0 {
		t.Fatalf("queued %d apps, want 0", n)
	}

	// The batch in flight still completes once both queued apps are done.
	first, second := <-tk.InstallAppQueue, <-tk.InstallAppQueue
	tk.trackBatchProgress(first, true, nil)
	if tk.currentBatch == nil || tk.currentBatch.ID != first.BatchID || tk.currentBatch.SuccessCount != 1 {
		t.Fatalf("batch after one app = %+v, want batch %s with one success", tk.currentBatch, first.BatchID)
	}
	tk.trackBatchProgress(second, false, errors.New("boom"))
	if tk.currentBatch != nil {
		t.Fatalf("completed batch kept: %+v", tk.currentBatch)
	}
}

func TestStartInstallAppsKeepsDistinctBatchesInOrder(t *testing.T) {
	tk := new()
	app := func(id uint) model.InstalledApp {
		v := model.InstalledApp{IpaName: "app"}
		v.ID = id
		return v
	}

	if n := tk.StartInstallApps([]model.InstalledApp{app(1)}, false); n != 1 {
		t.Fatalf("first batch queued %d apps, want 1", n)
	}
	first := <-tk.InstallAppQueue
	firstBatch := tk.currentBatch
	if firstBatch == nil || firstBatch.ID != first.BatchID {
		t.Fatalf("current batch = %+v, want first batch %s", firstBatch, first.BatchID)
	}

	// Queue another, distinct app while the first batch is still in flight.
	// Its channel item is behind the first one, so it must not displace the
	// first batch's notification state.
	if n := tk.StartInstallApps([]model.InstalledApp{app(2)}, false); n != 1 {
		t.Fatalf("second batch queued %d apps, want 1", n)
	}
	second := <-tk.InstallAppQueue

	if tk.currentBatch != firstBatch {
		t.Fatalf("first batch was displaced by later batch %s", second.BatchID)
	}

	tk.trackBatchProgress(first, true, nil)
	if tk.currentBatch == nil || tk.currentBatch.ID != second.BatchID {
		t.Fatalf("current batch after first completes = %+v, want second batch %s", tk.currentBatch, second.BatchID)
	}

	tk.trackBatchProgress(second, false, errors.New("boom"))
	if tk.currentBatch != nil {
		t.Fatalf("completed second batch kept: %+v", tk.currentBatch)
	}
}

func TestUpdateCheckSpec(t *testing.T) {
	cases := map[int]string{
		1:  "17 */1 * * *",
		3:  "17 */3 * * *",
		6:  "17 */6 * * *",
		12: "17 */12 * * *",
		24: "17 0 * * *",
		5:  "17 */6 * * *",
		48: "17 */6 * * *",
	}
	for hours, want := range cases {
		got := updateCheckSpec(hours)
		if got != want {
			t.Errorf("updateCheckSpec(%d) = %q, want %q", hours, got, want)
		}
		if _, err := cron.ParseStandard(got); err != nil {
			t.Errorf("updateCheckSpec(%d) = %q is invalid: %v", hours, got, err)
		}
	}
}

func TestSelectAutoRefreshApps(t *testing.T) {
	now := time.Now()
	refreshed := now.Add(-24 * time.Hour)
	dueSoon := now.Add(12 * time.Hour)
	notDue := now.Add(30 * 24 * time.Hour)

	app := func(id uint, mode model.SigningMode, expiration time.Time, refreshedError model.RefreshedError) model.InstalledApp {
		v := model.InstalledApp{
			Account:          "user@example.com",
			RefreshedDate:    &refreshed,
			ExpirationDate:   &expiration,
			RefreshedError:   refreshedError,
			SigningMode:      mode,
			BundleIdentifier: "com.example.app",
		}
		if mode == model.SigningModeExternalCertificate {
			v.Account = ""
			v.SigningIdentityID = 7
		}
		v.ID = id
		return v
	}

	tests := []struct {
		name         string
		apps         []model.InstalledApp
		wantRefresh  []uint
		wantExternal []uint
	}{
		{
			name:        "apple id apps due for refresh, including historical rows without mode",
			apps:        []model.InstalledApp{app(1, model.SigningModeAppleID, dueSoon, 0), app(2, "", dueSoon, 0)},
			wantRefresh: []uint{1, 2},
		},
		{
			name: "apps not due are ignored",
			apps: []model.InstalledApp{app(1, model.SigningModeAppleID, notDue, 0), app(2, model.SigningModeExternalCertificate, notDue, 0)},
		},
		{
			name: "invalid account is skipped",
			apps: []model.InstalledApp{app(1, model.SigningModeAppleID, dueSoon, model.RefreshedErrorInvalidAccount)},
		},
		{
			name:         "external certificate apps are never refreshed automatically",
			apps:         []model.InstalledApp{app(1, model.SigningModeExternalCertificate, dueSoon, 0), app(2, model.SigningModeAppleID, dueSoon, 0)},
			wantRefresh:  []uint{2},
			wantExternal: []uint{1},
		},
		{
			name:         "expired external app with a failed reinstall is still skipped",
			apps:         []model.InstalledApp{app(1, model.SigningModeExternalCertificate, now.Add(-time.Hour), model.RefreshedErrorTransport)},
			wantExternal: []uint{1},
		},
		{
			name: "deactivated apps are never refreshed automatically",
			apps: func() []model.InstalledApp {
				a := app(1, model.SigningModeAppleID, dueSoon, 0)
				a.Deactivated = true
				return []model.InstalledApp{a, app(2, model.SigningModeAppleID, dueSoon, 0)}
			}(),
			wantRefresh: []uint{2},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refresh, external := selectAutoRefreshApps(tt.apps, 1)
			if got := appIDs(refresh); !reflect.DeepEqual(got, tt.wantRefresh) {
				t.Fatalf("refresh = %v, want %v", got, tt.wantRefresh)
			}
			if got := appIDs(external); !reflect.DeepEqual(got, tt.wantExternal) {
				t.Fatalf("external = %v, want %v", got, tt.wantExternal)
			}
		})
	}
}

func appIDs(apps []model.InstalledApp) []uint {
	var ids []uint
	for _, v := range apps {
		ids = append(ids, v.ID)
	}
	return ids
}

// Deactivating an installed app queues a single OpDeactivate item and refuses
// the same app twice while the first is still queued.
func TestDeactivateAppQueues(t *testing.T) {
	tk := new()
	v := model.InstalledApp{IpaName: "app", BundleIdentifier: "com.example.app", UDID: "DEVICE", Account: "user@example.com"}
	v.ID = 12

	n := tk.startAppStateApps([]model.InstalledApp{v}, OpDeactivate, "", 0)
	if n != 1 {
		t.Fatalf("queued %d deactivate items, want 1", n)
	}
	if len(tk.InstallAppQueue) != 1 {
		t.Fatalf("%d channel items, want 1", len(tk.InstallAppQueue))
	}
	item := <-tk.InstallAppQueue
	if item.Operation != OpDeactivate {
		t.Fatalf("operation = %v, want OpDeactivate", item.Operation)
	}
	if !tk.isInstalling(v.ID) {
		t.Fatal("app should be marked installing while queued")
	}
}

// Activating an app carries the optional certificate serial and the pinned
// swap victim through the queue.
func TestActivateAppQueuesWithRevokeSerial(t *testing.T) {
	tk := new()
	v := model.InstalledApp{IpaName: "app", BundleIdentifier: "com.example.app", UDID: "DEVICE", Account: "user@example.com"}
	v.ID = 13

	n := tk.startAppStateApps([]model.InstalledApp{v}, OpActivate, "AB12cd34", 42)
	if n != 1 {
		t.Fatalf("queued %d activate items, want 1", n)
	}
	item := <-tk.InstallAppQueue
	if item.Operation != OpActivate {
		t.Fatalf("operation = %v, want OpActivate", item.Operation)
	}
	if item.RevokeCertificateSerial != "AB12cd34" {
		t.Fatalf("revoke serial = %q, want AB12cd34", item.RevokeCertificateSerial)
	}
	if item.SwapVictimID != 42 {
		t.Fatalf("swap victim ID = %d, want 42", item.SwapVictimID)
	}
}

// The same IPA installed with and without a custom bundle identifier installs
// two different apps on the device, so both may be queued at once instead of
// the second being dropped as an installation already in progress.
func TestInstallKeySeparatesCustomIdentifiers(t *testing.T) {
	plain := model.InstalledApp{UDID: "DEVICE", Account: "user@example.com", IpaPath: "/data/tmp/app.ipa", BundleIdentifier: "com.example.app"}
	custom := plain
	custom.CustomIdentifier = "app.custom"

	if installKey(plain) == installKey(custom) {
		t.Fatal("installs under different bundle identifiers share one queue key")
	}

	// The custom identifier is the only difference: the rest of the request
	// still identifies the installation.
	customKey, plainKey := installKey(custom), installKey(plain)
	customKey.CustomIdentifier, plainKey.CustomIdentifier = "", ""
	if customKey != plainKey {
		t.Fatalf("the keys differ by more than the custom identifier:\n%+v\n%+v", customKey, plainKey)
	}
}
