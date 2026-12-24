package task

import (
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
)

// Turning off app update checks must not stop the scheduled check for new
// atvloadly releases: release notifications, the home banner and the desktop
// tray update entry depend on it.
func TestSchedulerSchedulesReleaseCheckWhenAppUpdatesAreOff(t *testing.T) {
	cases := []struct {
		name           string
		checkInterval  int
		wantJobs       int
		wantChecksAt17 int
	}{
		{name: "app updates off", checkInterval: 0, wantJobs: 3, wantChecksAt17: 1},
		{name: "app updates every 6 hours", checkInterval: 6, wantJobs: 4, wantChecksAt17: 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			previous := app.Settings
			settings := &app.SettingsConfiguration{}
			settings.Task.CrodTime = "0,30 3-6 * * *"
			settings.Task.Enabled = true
			settings.Update.CheckInterval = tc.checkInterval
			app.Settings = settings
			t.Cleanup(func() { app.Settings = previous })

			tk := new()
			t.Cleanup(tk.Stop)
			if err := tk.RunSchedule(); err != nil {
				t.Fatalf("RunSchedule: %v", err)
			}

			entries := tk.c.Entries()
			if len(entries) != tc.wantJobs {
				t.Fatalf("got %d scheduled jobs, want %d", len(entries), tc.wantJobs)
			}
			// The refresh task runs at minutes 0 and 30, and the hourly
			// temp cleanup at minute 0. Only update and release checks use
			// minute 17, so counting them verifies the release job is always
			// scheduled and the app update job only when enabled.
			at17 := 0
			for _, entry := range entries {
				if entry.Next.IsZero() {
					t.Fatal("scheduled job is not active")
				}
				if entry.Next.Minute() == 17 {
					at17++
				}
			}
			if at17 != tc.wantChecksAt17 {
				t.Fatalf("got %d scheduled update/release checks at minute 17, want %d", at17, tc.wantChecksAt17)
			}
		})
	}
}
