package model

import "time"

// AppBackup is one saved data-container backup of an installed app. Every
// backup is packed into its own archive file in the app's backup directory,
// so an app can have several backups and the user can pick one to restore.
type AppBackup struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	CreatedAt time.Time `json:"created_at"`
	AppID     uint      `gorm:"index;not null" json:"app_id"`
	FileName  string    `gorm:"not null" json:"file_name"`
	Size      int64     `json:"size"`
	// AppVersion is the version of the app the data was taken from. A data
	// container belongs to one app version: restoring it into a later version
	// may leave the app with data it cannot read, so the backups of an app can
	// hold data of several versions and the user needs to see which.
	AppVersion string `json:"app_version,omitempty"`
}
