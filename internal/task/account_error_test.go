package task

import (
	"errors"
	"testing"

	"github.com/bitxeno/atvloadly/internal/manager"
	"github.com/bitxeno/atvloadly/internal/model"
	"github.com/bitxeno/atvloadly/internal/service"
)

func TestInvalidAccountSkipPreservesErrorClass(t *testing.T) {
	tk := new()

	v := accountTestApp(1)
	v.UDID = "test-device"

	invalidAccounts := map[string]bool{
		v.Account: true,
	}

	mgr := manager.NewInstallManager()
	defer mgr.Close()

	result, err := tk.runInternal(
		v, true, mgr, invalidAccounts,
	)

	if result != nil {
		t.Error("skipped installation returned a result")
	}

	if err == nil {
		t.Fatal("invalid account was accepted")
	}

	if !errors.Is(err, manager.ErrAccountInvalid) {
		t.Errorf("account error identity lost: %v", err)
	}

	if got := service.RefreshedErrorOf(err); got != model.RefreshedErrorInvalidAccount {
		t.Errorf("incorrect error classification: %v", got)
	}
}
