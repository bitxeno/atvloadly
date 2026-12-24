package model

import (
	"fmt"
	"time"
)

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
	// Automatic marks a backup taken by the app's automatic backup setting.
	// Only these are removed when the app keeps more than AppAutoBackup.Keep.
	Automatic bool `json:"automatic,omitempty"`
}

// Automatic backup modes of an installed app.
const (
	// AutoBackupOff takes no automatic backups.
	AutoBackupOff = ""
	// AutoBackupInterval takes a backup every AppAutoBackup.IntervalDays days.
	AutoBackupInterval = "interval"
	// AutoBackupBeforeRefresh takes a backup right before the app is refreshed
	// or updated.
	AutoBackupBeforeRefresh = "before_refresh"
)

// Bounds of the automatic backup settings.
const (
	MaxAutoBackupIntervalDays = 365
	MaxAutoBackupKeep         = 100
)

// AppAutoBackup is the automatic data backup setting of one installed app.
type AppAutoBackup struct {
	Mode string `json:"mode"`
	// IntervalDays is the number of days between two backups in
	// AutoBackupInterval mode.
	IntervalDays int `json:"interval_days"`
	// Keep is how many automatic backups of the app are kept; older ones are
	// deleted after a new one is saved. Backups started by the user are never
	// deleted automatically.
	Keep int `json:"keep"`
}

// Enabled reports whether the app is backed up automatically.
func (b AppAutoBackup) Enabled() bool { return b.Mode != AutoBackupOff }

// Validate checks a setting received from the client.
func (b AppAutoBackup) Validate() error {
	switch b.Mode {
	case AutoBackupOff:
		return nil
	case AutoBackupInterval:
		if b.IntervalDays < 1 || b.IntervalDays > MaxAutoBackupIntervalDays {
			return fmt.Errorf("interval_days must be between 1 and %d", MaxAutoBackupIntervalDays)
		}
	case AutoBackupBeforeRefresh:
	default:
		return fmt.Errorf("invalid automatic backup mode: %q", b.Mode)
	}
	if b.Keep < 1 || b.Keep > MaxAutoBackupKeep {
		return fmt.Errorf("keep must be between 1 and %d", MaxAutoBackupKeep)
	}
	return nil
}
