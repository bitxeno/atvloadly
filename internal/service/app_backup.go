package service

import (
	"github.com/bitxeno/atvloadly/internal/db"
	"github.com/bitxeno/atvloadly/internal/model"
)

// GetAppBackups lists an app's saved data backups, newest first.
func GetAppBackups(appID uint) ([]model.AppBackup, error) {
	backups := make([]model.AppBackup, 0)
	if result := db.Store().Where("app_id = ?", appID).Order("created_at desc, id desc").Find(&backups); result.Error != nil {
		return nil, result.Error
	}
	return backups, nil
}

// GetAppBackup returns one saved backup record.
func GetAppBackup(id uint) (*model.AppBackup, error) {
	var backup model.AppBackup
	if result := db.Store().Where("id = ?", id).First(&backup); result.Error != nil {
		return nil, result.Error
	}
	return &backup, nil
}

// CreateAppBackup saves a new backup record.
func CreateAppBackup(backup *model.AppBackup) error {
	return db.Store().Create(backup).Error
}

// DeleteAppBackups removes all backup records of an app (called with its record).
func DeleteAppBackups(appID uint) error {
	return db.Store().Where("app_id = ?", appID).Delete(&model.AppBackup{}).Error
}

// DeleteAppBackup removes one backup record of appID.
func DeleteAppBackup(appID, id uint) error {
	return db.Store().Where("id = ? AND app_id = ?", id, appID).Delete(&model.AppBackup{}).Error
}
