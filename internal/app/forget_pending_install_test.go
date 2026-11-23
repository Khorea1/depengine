package app

import (
	"context"
	"testing"

	"github.com/Khorea1/depengine/internal/state"
)

func TestForgetReleasesPendingInstallWithoutTouchingHost(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	locked, err := state.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	locked.State().InstallAttempts = map[string]state.InstallAttempt{
		"probe": {Method: "npm", MethodKind: "npm", StartedAt: "2026-11-23T00:00:00Z"},
	}
	if err := locked.Save(); err != nil {
		t.Fatal(err)
	}
	if err := locked.Close(); err != nil {
		t.Fatal(err)
	}
	if err := runForgetContext(context.Background(), "probe", false); err != nil {
		t.Fatalf("forget pending attempt: %v", err)
	}
	st, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := st.InstallAttempts["probe"]; ok {
		t.Fatal("pending attempt survived forget")
	}
}
