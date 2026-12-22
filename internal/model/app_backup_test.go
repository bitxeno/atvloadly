package model

import "testing"

func TestAppAutoBackupValidate(t *testing.T) {
	tests := []struct {
		name    string
		setting AppAutoBackup
		valid   bool
	}{
		{"off", AppAutoBackup{}, true},
		{"daily", AppAutoBackup{Mode: AutoBackupInterval, IntervalDays: 1, Keep: 1}, true},
		{"before refresh", AppAutoBackup{Mode: AutoBackupBeforeRefresh, Keep: 3}, true},
		{"interval without days", AppAutoBackup{Mode: AutoBackupInterval, Keep: 3}, false},
		{"interval too long", AppAutoBackup{Mode: AutoBackupInterval, IntervalDays: MaxAutoBackupIntervalDays + 1, Keep: 3}, false},
		{"nothing kept", AppAutoBackup{Mode: AutoBackupBeforeRefresh}, false},
		{"too many kept", AppAutoBackup{Mode: AutoBackupBeforeRefresh, Keep: MaxAutoBackupKeep + 1}, false},
		{"unknown mode", AppAutoBackup{Mode: "hourly", Keep: 3}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := tt.setting.Validate(); (err == nil) != tt.valid {
				t.Fatalf("Validate() = %v, want valid = %v", err, tt.valid)
			}
		})
	}
}
