// Package exectest provides shared conformance and environment helpers for
// adapter tests. Adapter-specific fakes live in their own packages so each
// fixture stays close to the behavior it exercises.
package exectest

import (
	"context"
	"runtime"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

// TestAdapterConformance verifies that an adapter satisfies the basic
// invariants of the exec.AdapterV2 interface. Every adapter package should
// call this from its own test:
//
//	func TestConformance(t *testing.T) {
//	    exectest.TestAdapterConformance(t, myadapter.New())
//	}
func TestAdapterConformance(t *testing.T, a exec.AdapterV2) {
	t.Helper()

	t.Run("Kind_stable", func(t *testing.T) {
		k1 := a.Kind()
		if k1 == "" {
			t.Error("Kind() must not return empty string")
		}
		k2 := a.Kind()
		if k1 != k2 {
			t.Errorf("Kind() changed between calls: %q -> %q", k1, k2)
		}
	})

	t.Run("Available_not_nil_runner", func(t *testing.T) {
		ctx := context.Background()
		fr := &run.FakeRunner{}
		// Should never panic regardless of environment.
		_ = a.Available(ctx, fr)
	})

	t.Run("Kind_declared", func(t *testing.T) {
		if kind := a.Kind(); !methodkind.IsKnownKind(kind) {
			t.Errorf("Kind() = %q is not declared by methodkind", kind)
		}
	})

	t.Run("CanRemove_stable", func(t *testing.T) {
		first := a.CanRemove()
		if second := a.CanRemove(); first != second {
			t.Errorf("CanRemove() changed between calls: %t -> %t", first, second)
		}
		if contract, ok := methodkind.Lookup(a.Kind()); ok && contract.CanRemove != first {
			t.Errorf("CanRemove() = %t, contract declares %t", first, contract.CanRemove)
		}
	})

	t.Run("Observe_valid_presence", func(t *testing.T) {
		observation, err := a.Observe(context.Background(), &run.FakeRunner{}, &config.Tool{Name: "conformance"}, &config.MethodCandidate{Kind: a.Kind(), Config: map[string]any{}})
		if err != nil {
			t.Fatalf("Observe(): %v", err)
		}
		switch observation.Presence {
		case plan.PresencePresent, plan.PresenceAbsent, plan.PresenceUnknown, plan.PresenceBroken:
		default:
			t.Fatalf("invalid presence %q", observation.Presence)
		}
		if observation.Presence == plan.PresenceBroken {
			return
		}
		if got := plan.Reconcile(plan.ResolvedIdentity{}, observation); got.State == plan.StateBroken {
			t.Fatalf("Reconcile() rejected observation: %s", got.Detail)
		}
	})
}

// SetHome points the process home at dir for the duration of the test.
// os.UserHomeDir ignores $HOME on Windows (it reads %USERPROFILE%), so
// tests that isolate the home directory must set both; otherwise the
// product resolves the real profile while the test asserts on the fake.
func SetHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", dir)
	}
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
}
