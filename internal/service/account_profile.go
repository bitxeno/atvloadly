package service

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm/clause"

	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/manager"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/bitxeno/atvloadly/internal/utils"
)

// MaxAccountNicknameLength is the longest nickname accepted, in characters.
const MaxAccountNicknameLength = 64

// accountProfileID returns the profile key of the account: a UUIDv5 of its
// lowercase email.
func accountProfileID(email string) string {
	return utils.UUID(strings.ToLower(strings.TrimSpace(email)))
}

// GetAppleAccounts returns the signed-in Apple accounts, each with the
// nickname from its profile.
func GetAppleAccounts() (*model.Accounts, error) {
	accounts, err := manager.GetAppleAccounts()
	if err != nil {
		return nil, err
	}

	var profiles []model.AccountProfile
	if result := db.Store().Find(&profiles); result.Error != nil {
		return nil, result.Error
	}
	nicknames := make(map[string]string, len(profiles))
	for _, p := range profiles {
		nicknames[p.ID] = p.Nickname
	}

	for key, account := range accounts.Accounts {
		email := account.Email
		if email == "" {
			email = key
		}
		account.Nickname = nicknames[accountProfileID(email)]
		accounts.Accounts[key] = account
	}
	return accounts, nil
}

// LogoutAppleAccount signs the account out and removes its profile: signing
// in again starts without one.
func LogoutAppleAccount(email string) error {
	if err := manager.LogoutAppleAccount(email); err != nil {
		return err
	}
	return DeleteAccountProfile(email)
}

// SetAccountNickname gives the account a nickname; a blank nickname removes it.
func SetAccountNickname(email, nickname string) error {
	nickname = strings.TrimSpace(nickname)
	if strings.TrimSpace(email) == "" {
		return fmt.Errorf("email is required")
	}
	if nickname == "" {
		return DeleteAccountProfile(email)
	}
	if utf8.RuneCountInString(nickname) > MaxAccountNicknameLength {
		return fmt.Errorf("nickname is longer than %d characters", MaxAccountNicknameLength)
	}

	profile := model.AccountProfile{ID: accountProfileID(email), Nickname: nickname}
	return db.Store().Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"nickname"}),
	}).Create(&profile).Error
}

// DeleteAccountProfile removes the profile of the account, if any.
func DeleteAccountProfile(email string) error {
	return db.Store().Where("id = ?", accountProfileID(email)).Delete(&model.AccountProfile{}).Error
}
