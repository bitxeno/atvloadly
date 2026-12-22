package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/model"
)

// writeAccountsFile writes the signing engine's account list for the test.
func writeAccountsFile(t *testing.T, content string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv("APPDATA", base)
	dir := filepath.Join(base, "PlumeImpactor")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "accounts.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGetAppleAccountsAddsNicknames(t *testing.T) {
	setupTestDB(t)
	writeAccountsFile(t, `{"accounts":{
		"tv@example.com":{"email":"tv@example.com","team_id":"T1"},
		"phone@example.com":{"email":"phone@example.com","team_id":"T2"}}}`)

	if err := SetAccountNickname(" tv@example.com ", "  Apple TV  "); err != nil {
		t.Fatalf("SetAccountNickname: %v", err)
	}

	accounts, err := GetAppleAccounts()
	if err != nil {
		t.Fatalf("GetAppleAccounts: %v", err)
	}
	if got := accounts.Accounts["tv@example.com"].Nickname; got != "Apple TV" {
		t.Errorf("nickname of tv@example.com = %q, want %q", got, "Apple TV")
	}
	if got := accounts.Accounts["phone@example.com"].Nickname; got != "" {
		t.Errorf("nickname of phone@example.com = %q, want none", got)
	}
}

func TestSetAccountNicknameReplacesAndClears(t *testing.T) {
	setupTestDB(t)
	writeAccountsFile(t, `{"accounts":{"tv@example.com":{"email":"tv@example.com"}}}`)

	nickname := func() string {
		t.Helper()
		accounts, err := GetAppleAccounts()
		if err != nil {
			t.Fatalf("GetAppleAccounts: %v", err)
		}
		return accounts.Accounts["tv@example.com"].Nickname
	}

	if err := SetAccountNickname("tv@example.com", "Living room"); err != nil {
		t.Fatal(err)
	}
	if err := SetAccountNickname("tv@example.com", "Bedroom"); err != nil {
		t.Fatal(err)
	}
	if got := nickname(); got != "Bedroom" {
		t.Errorf("nickname after rename = %q, want Bedroom", got)
	}

	if err := SetAccountNickname("tv@example.com", "   "); err != nil {
		t.Fatal(err)
	}
	if got := nickname(); got != "" {
		t.Errorf("nickname after clearing = %q, want none", got)
	}
}

func TestSetAccountNicknameRejectsInvalidInput(t *testing.T) {
	setupTestDB(t)

	if err := SetAccountNickname(" ", "Apple TV"); err == nil {
		t.Error("a blank email was accepted")
	}
	if err := SetAccountNickname("tv@example.com", strings.Repeat("é", MaxAccountNicknameLength+1)); err == nil {
		t.Error("a nickname over the length limit was accepted")
	}
	if err := SetAccountNickname("tv@example.com", strings.Repeat("é", MaxAccountNicknameLength)); err != nil {
		t.Errorf("a nickname at the length limit was rejected: %v", err)
	}
}

func TestAccountProfileKeyedByEmailUUID(t *testing.T) {
	setupTestDB(t)
	writeAccountsFile(t, `{"accounts":{"tv@example.com":{"email":"tv@example.com"}}}`)

	if err := SetAccountNickname("TV@Example.com", "Apple TV"); err != nil {
		t.Fatal(err)
	}

	var profiles []model.AccountProfile
	if err := db.Store().Find(&profiles).Error; err != nil {
		t.Fatal(err)
	}
	want := uuid.NewSHA1(uuid.NameSpaceDNS, []byte("tv@example.com")).String()
	if len(profiles) != 1 || profiles[0].ID != want {
		t.Fatalf("profiles = %+v, want one keyed by %s", profiles, want)
	}

	accounts, err := GetAppleAccounts()
	if err != nil {
		t.Fatal(err)
	}
	if got := accounts.Accounts["tv@example.com"].Nickname; got != "Apple TV" {
		t.Errorf("nickname = %q, want Apple TV", got)
	}

	if err := DeleteAccountProfile("tv@EXAMPLE.com"); err != nil {
		t.Fatal(err)
	}
	if err := db.Store().Find(&profiles).Error; err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 0 {
		t.Errorf("profiles after delete = %+v, want none", profiles)
	}
}

// An account is invalid while one of its apps failed with an invalid account,
// whatever the capitals of the stored email, and valid again after a login.
func TestGetAppleAccountsStatusFollowsInvalidApps(t *testing.T) {
	setupTestDB(t)
	writeAccountsFile(t, `{"accounts":{
		"tv@example.com":{"email":"tv@example.com","team_id":"T1"},
		"phone@example.com":{"email":"phone@example.com","team_id":"T2"}}}`)

	apps := []model.InstalledApp{
		{IpaName: "expired", Account: "TV@example.com", RefreshedError: model.RefreshedErrorInvalidAccount},
		{IpaName: "offline", Account: "phone@example.com", RefreshedError: model.RefreshedErrorTransport},
	}
	if err := db.Store().Create(&apps).Error; err != nil {
		t.Fatal(err)
	}

	statuses := func() (string, string) {
		t.Helper()
		accounts, err := GetAppleAccounts()
		if err != nil {
			t.Fatalf("GetAppleAccounts: %v", err)
		}
		return accounts.Accounts["tv@example.com"].Status, accounts.Accounts["phone@example.com"].Status
	}

	if tv, phone := statuses(); tv != "invalid" || phone != "valid" {
		t.Fatalf("statuses = %q, %q, want invalid, valid", tv, phone)
	}

	if err := ClearAccountInvalid(" tv@example.com "); err != nil {
		t.Fatalf("ClearAccountInvalid: %v", err)
	}
	if tv, phone := statuses(); tv != "valid" || phone != "valid" {
		t.Fatalf("statuses after login = %q, %q, want valid, valid", tv, phone)
	}
	var other model.InstalledApp
	if err := db.Store().Where("ipa_name = ?", "offline").First(&other).Error; err != nil {
		t.Fatal(err)
	}
	if other.RefreshedError != model.RefreshedErrorTransport {
		t.Fatalf("another account's error = %v, want it untouched", other.RefreshedError)
	}
}
