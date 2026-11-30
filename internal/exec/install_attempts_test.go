package exec

import (
	"context"
	"strings"
	"testing"

	depstate "github.com/Khorea1/depengine/internal/state"
)

func TestOrdinaryInstallAttemptBlocksRestartRegardlessOfInventory(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ex := &Executor{schemaPath: "test-schema.toml"}
	ctx := context.Background()
	if err := ex.beginOrdinaryInstallAttempt(ctx, "probe", "npm", "npm"); err != nil {
		t.Fatalf("persist entry boundary: %v", err)
	}
	persisted, err := depstate.Load()
	if err != nil {
		t.Fatalf("read persisted boundary: %v", err)
	}
	if got := persisted.InstallAttempts["probe"].Method; got != "npm" {
		t.Fatalf("method = %q, want npm", got)
	}
	if err := ex.beginOrdinaryInstallAttempt(ctx, "probe", "pipx", "pipx"); err == nil {
		t.Fatal("duplicate concurrent attempt accepted")
	}
	err = ex.blockUnresolvedInstallAttempts(ctx)
	if err == nil || !strings.Contains(err.Error(), "no automatic retry or adoption") {
		t.Fatalf("recovery = %v, want hard block", err)
	}
	if !strings.Contains(err.Error(), "child processes have stopped") {
		t.Fatalf("recovery omits process termination prerequisite: %v", err)
	}
	if err := ex.discardUnstartedInstallAttempt(ctx, "probe"); err != nil {
		t.Fatalf("release pre-entry failure: %v", err)
	}
	if err := ex.blockUnresolvedInstallAttempts(ctx); err != nil {
		t.Fatalf("known pre-entry failure blocked: %v", err)
	}
}

func TestOrdinaryInstallAttemptDoesNotPersistForStatelessLibrary(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ex := &Executor{}
	if err := ex.beginOrdinaryInstallAttempt(context.Background(), "probe", "npm", "npm"); err != nil {
		t.Fatalf("stateless attempt: %v", err)
	}
	persisted, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(persisted.InstallAttempts) != 0 {
		t.Fatalf("unexpected state: %+v", persisted.InstallAttempts)
	}
}
