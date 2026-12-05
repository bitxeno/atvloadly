package task

import (
	"sync"
	"testing"

	"github.com/bitxeno/atvloadly/internal/model"
)

func accountTestApp(id uint) model.InstalledApp {
	v := model.InstalledApp{
		Account: "test@example.invalid",
		IpaName: "test.ipa",
	}
	v.ID = id
	return v
}

func TestInvalidAccountsBatchIsolation(t *testing.T) {
	tk := new()
	first := accountTestApp(1)
	second := accountTestApp(2)
	third := accountTestApp(3)

	if n := tk.StartInstallApps(
		[]model.InstalledApp{first, second}, false,
	); n != 2 {
		t.Fatalf("queued %d apps, want 2", n)
	}

	a := <-tk.InstallAppQueue
	a.invalidAccounts[first.Account] = true

	if n := tk.StartInstallApps(nil, false); n != 0 {
		t.Fatalf("empty request queued %d apps", n)
	}

	if n := tk.StartInstallApps(
		[]model.InstalledApp{second}, false,
	); n != 0 {
		t.Fatalf("duplicate request queued %d apps", n)
	}

	if n := tk.StartInstallApps(
		[]model.InstalledApp{third}, false,
	); n != 1 {
		t.Fatalf("next batch queued %d apps, want 1", n)
	}

	b := <-tk.InstallAppQueue
	c := <-tk.InstallAppQueue

	if a.BatchID != b.BatchID || b.BatchID == c.BatchID {
		t.Fatal("unexpected batch assignment")
	}

	if !b.invalidAccounts[second.Account] {
		t.Fatal("active batch lost invalid account state")
	}

	if c.invalidAccounts[third.Account] {
		t.Fatal("invalid account leaked into next batch")
	}

	delete(b.invalidAccounts, second.Account)

	if a.invalidAccounts[first.Account] {
		t.Fatal("items in the same batch do not share state")
	}
}

func TestInvalidAccountsConcurrentAccess(t *testing.T) {
	tk := new()
	first := accountTestApp(1)

	if n := tk.StartInstallApps(
		[]model.InstalledApp{first}, false,
	); n != 1 {
		t.Fatalf("queued %d apps, want 1", n)
	}

	item := <-tk.InstallAppQueue

	const iterations = 10000
	start := make(chan struct{})
	var wg sync.WaitGroup

	wg.Add(2)

	go func() {
		defer wg.Done()
		<-start

		for i := 0; i < iterations; i++ {
			tk.StartInstallApps(nil, false)
			tk.StartInstallApps(
				[]model.InstalledApp{first}, false,
			)
		}
	}()

	go func() {
		defer wg.Done()
		<-start

		for i := 0; i < iterations; i++ {
			item.invalidAccounts[first.Account] = true
			if !item.invalidAccounts[first.Account] {
				t.Error("active batch lost account state")
				return
			}
		}
	}()

	close(start)
	wg.Wait()

	if !item.invalidAccounts[first.Account] {
		t.Fatal("account state was cleared")
	}
}
