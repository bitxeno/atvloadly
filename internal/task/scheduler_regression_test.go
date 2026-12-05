package task

import (
	"sync"
	"testing"

	"github.com/bitxeno/atvloadly/internal/app"
)

func TestSchedulerPreservesValidSchedule(t *testing.T) {
	previous := app.Settings
	settings := &app.SettingsConfiguration{}
	settings.Task.CrodTime = "0,30 3-6 * * *"
	settings.Task.Enabled = true
	app.Settings = settings
	defer func() { app.Settings = previous }()

	tk := new()
	defer tk.Stop()

	if err := tk.RunSchedule(); err != nil {
		t.Fatal(err)
	}

	original := tk.c

	settings.Task.CrodTime = "invalid cron expression"

	if err := tk.RunSchedule(); err == nil {
		t.Fatal("invalid schedule was accepted")
	}

	if tk.c != original {
		t.Fatal("invalid configuration discarded the existing schedule")
	}
}

func TestSchedulerConcurrentStop(t *testing.T) {
	previous := app.Settings
	settings := &app.SettingsConfiguration{}
	settings.Task.CrodTime = "0,30 3-6 * * *"
	app.Settings = settings
	defer func() { app.Settings = previous }()

	tk := new()

	if err := tk.RunSchedule(); err != nil {
		t.Fatal(err)
	}

	const workers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			tk.Stop()
		}()
	}

	close(start)
	wg.Wait()

	if tk.c != nil {
		t.Fatal("scheduler remains active after Stop")
	}
}

func TestSchedulerConcurrentReload(t *testing.T) {
	previous := app.Settings
	settings := &app.SettingsConfiguration{}
	settings.Task.CrodTime = "0,30 3-6 * * *"
	settings.Task.Enabled = true
	settings.Update.CheckInterval = 6
	app.Settings = settings
	defer func() { app.Settings = previous }()

	tk := new()
	defer tk.Stop()

	const workers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if err := tk.RunSchedule(); err != nil {
				t.Errorf("schedule reload failed: %v", err)
			}
		}()
	}

	close(start)
	wg.Wait()

	if tk.c == nil {
		t.Fatal("scheduler missing after concurrent reloads")
	}

	if n := len(tk.c.Entries()); n != 4 {
		t.Fatalf("got %d scheduled jobs, want 4", n)
	}

	for _, entry := range tk.c.Entries() {
		if entry.Next.IsZero() {
			t.Fatal("scheduled job is not active")
		}
	}
}

func TestSchedulerRejectsReloadAfterStop(t *testing.T) {
	previous := app.Settings
	settings := &app.SettingsConfiguration{}
	settings.Task.CrodTime = "0,30 3-6 * * *"
	app.Settings = settings
	defer func() { app.Settings = previous }()

	tk := new()

	if err := tk.RunSchedule(); err != nil {
		t.Fatal(err)
	}

	tk.Stop()

	if err := tk.RunSchedule(); err == nil {
		t.Fatal("stopped task accepted a schedule reload")
	}

	tk.Start()

	if tk.c != nil {
		t.Fatal("scheduler restarted after permanent shutdown")
	}
}

func TestSchedulerConcurrentReloadAndStop(t *testing.T) {
	previous := app.Settings
	settings := &app.SettingsConfiguration{}
	settings.Task.CrodTime = "0,30 3-6 * * *"
	app.Settings = settings
	defer func() { app.Settings = previous }()

	tk := new()
	defer tk.Stop()

	if err := tk.RunSchedule(); err != nil {
		t.Fatal(err)
	}

	const workers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup

	for i := 0; i < workers; i++ {
		wg.Add(2)

		go func() {
			defer wg.Done()
			<-start
			err := tk.RunSchedule()
			if err != nil && err.Error() != "task has been stopped" {
				t.Errorf("unexpected reload error: %v", err)
			}
		}()

		go func() {
			defer wg.Done()
			<-start
			tk.Stop()
		}()
	}

	close(start)
	wg.Wait()

	if tk.c != nil {
		t.Fatal("scheduler survived permanent shutdown")
	}
}
