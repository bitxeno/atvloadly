package task

import (
	"context"
	"testing"
	"time"

	"github.com/bitxeno/atvloadly/internal/app"
)

// Updating settings repeatedly must not wait for the install worker's
// initial usbmuxd readiness delay (30 seconds on Linux).
func TestRunScheduleRepeatedReloadDoesNotBlock(t *testing.T) {
	previous := app.Settings
	settings := &app.SettingsConfiguration{}
	settings.Task.CrodTime = "0,30 3-6 * * *"
	settings.Task.Enabled = true
	settings.Update.CheckInterval = 6
	app.Settings = settings
	defer func() { app.Settings = previous }()

	tk := new()
	defer tk.Stop()
	for i := 0; i < 4; i++ {
		result := make(chan error, 1)
		go func() { result <- tk.RunSchedule() }()
		select {
		case err := <-result:
			if err != nil {
				t.Fatalf("schedule reload %d failed: %v", i+1, err)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("schedule reload %d blocked while queue worker was starting", i+1)
		}
	}
}

func TestStopWithoutStartingIsIdempotent(t *testing.T) {
	tk := new()
	tk.Stop()
	tk.Stop()
	select {
	case <-tk.chExitQueue:
	default:
		t.Fatal("queue shutdown channel was not closed")
	}
}

func TestShutdownWaitsForRunningItem(t *testing.T) {
	tk := new()
	tk.itemMu.Lock()
	finished := make(chan struct{})
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(finished)
		tk.itemMu.Unlock()
	}()
	tk.Shutdown(5 * time.Second)
	select {
	case <-finished:
	default:
		t.Fatal("Shutdown returned before the running item finished")
	}
}

func TestShutdownGivesUpAfterTimeout(t *testing.T) {
	tk := new()
	tk.itemMu.Lock()
	canceled := false
	tk.operationCancels.Store(uint(1), context.CancelFunc(func() { canceled = true }))
	start := time.Now()
	tk.Shutdown(50 * time.Millisecond)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Shutdown took %v", elapsed)
	}
	if !canceled {
		t.Fatal("the running backup was not canceled")
	}
}
