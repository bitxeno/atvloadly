package service

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm/clause"

	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/manager"
	"github.com/bitxeno/atvloadly/internal/model"
)

// MaxAccountNicknameLength is the longest nickname accepted, in characters.
const MaxAccountNicknameLength = 64

// GetAppleAccounts returns the signed-in Apple accounts, each with the
// nickname the user gave it.
func GetAppleAccounts() (*model.Accounts, error) {
	accounts, err := manager.GetAppleAccounts()
	if err != nil {
		return nil, err
	}

	var nicknames []model.AccountNickname
	if result := db.Store().Find(&nicknames); result.Error != nil {
		return nil, result.Error
	}
	byEmail := make(map[string]string, len(nicknames))
	for _, n := range nicknames {
		byEmail[n.Email] = n.Nickname
	}

	for key, account := range accounts.Accounts {
		email := account.Email
		if email == "" {
			email = key
		}
		account.Nickname = byEmail[email]
		accounts.Accounts[key] = account
	}
	return accounts, nil
}

// LogoutAppleAccount signs the account out and removes its nickname: signing
// in again starts without one.
func LogoutAppleAccount(email string) error {
	if err := manager.LogoutAppleAccount(email); err != nil {
		return err
	}
	return DeleteAccountNickname(email)
}

// SetAccountNickname gives the account a nickname; a blank nickname removes it.
func SetAccountNickname(email, nickname string) error {
	email = strings.TrimSpace(email)
	nickname = strings.TrimSpace(nickname)
	if email == "" {
		return fmt.Errorf("email is required")
	}
	if nickname == "" {
		return DeleteAccountNickname(email)
	}
	if utf8.RuneCountInString(nickname) > MaxAccountNicknameLength {
		return fmt.Errorf("nickname is longer than %d characters", MaxAccountNicknameLength)
	}

	record := model.AccountNickname{Email: email, Nickname: nickname}
	return db.Store().Clauses(clause.OnConflict{UpdateAll: true}).Create(&record).Error
}

// DeleteAccountNickname removes the nickname of the account, if any.
func DeleteAccountNickname(email string) error {
	return db.Store().Where("email = ?", email).Delete(&model.AccountNickname{}).Error
}
