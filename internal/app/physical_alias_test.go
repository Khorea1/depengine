package app

import (
	"context"
	"reflect"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/state"
)

func TestSharedPackageTargetBlockers(t *testing.T) {
	tools := map[string]state.ToolState{
		"owner":        {Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "shared", "version": "1.2.3"}},
		"aliasB":       {Method: "npm", MethodKind: "npm", ObservedOnly: true, Config: map[string]any{"pkg": "shared", "version": "9.9.9"}},
		"aliasA":       {Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "shared"}},
		"other":        {Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "different"}},
		"otherManager": {Method: "pipx", MethodKind: "pipx", Config: map[string]any{"pkg": "shared"}},
		"unknown":      {Method: "npm", MethodKind: "npm"},
	}
	if got := sharedPackageTargetBlockers(tools, "owner"); !reflect.DeepEqual(got, []string{"aliasA", "aliasB"}) {
		t.Fatalf("shared blockers = %q, want sorted aliases", got)
	}
	if got := sharedPackageTargetBlockers(tools, "unknown"); len(got) != 0 {
		t.Fatalf("unknown package metadata fabricated a collision: %q", got)
	}
}

func TestSharedPackageTargetCannotBeRemovedOrPlanned(t *testing.T) {
	primary := state.ToolState{Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "same"}}
	alias := state.ToolState{Method: "npm", MethodKind: "npm", ObservedOnly: true, Config: map[string]any{"pkg": "same"}}
	for _, dry := range []bool{false, true} {
		st := &state.State{Tools: map[string]state.ToolState{"primary": primary, "alias": alias}}
		sess := &removeSession{ctx: context.Background(), state: st, dryRun: dry}
		if sess.removeSingleTool("primary") {
			t.Fatalf("removal succeeded with shared target (dryRun=%v)", dry)
		}
		if len(st.Tools) != 2 {
			t.Fatal("failed removal mutated tracked state")
		}
	}
}

// `remove --all` and `remove --only` must refuse the shared pair for every
// requested tool and leave the whole tracked state untouched, so a bulk
// operation cannot partially remove a physical package.
func TestRemoveAllAndOnlyRefuseSharedPackageWithoutMutatingState(t *testing.T) {
	primary := state.ToolState{Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "same"}}
	alias := state.ToolState{Method: "npm", MethodKind: "npm", ObservedOnly: true, Config: map[string]any{"pkg": "same"}}
	for _, tc := range []struct {
		name string
		all  bool
		only string
	}{
		{"all", true, ""},
		{"only", false, "primary"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &state.State{Tools: map[string]state.ToolState{"primary": primary, "alias": alias}}
			sess := &removeSession{ctx: context.Background(), state: st, removedThisRun: map[string]bool{}}
			all, only := tc.all, tc.only
			hadFailure, err := sess.removeRequestedTools(&all, &only, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !hadFailure {
				t.Fatal("shared package removal reported success")
			}
			if len(st.Tools) != 2 {
				t.Fatalf("refused removal mutated tracked state: %+v", st.Tools)
			}
			if st.Tools["primary"].Config["pkg"] != "same" {
				t.Fatalf("managed record changed: %+v", st.Tools["primary"])
			}
		})
	}
}

func TestSharedPackageTargetCannotBeRemovedByUndo(t *testing.T) {
	primary := state.ToolState{Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "same"}}
	alias := state.ToolState{Method: "npm", MethodKind: "npm", ObservedOnly: true, Config: map[string]any{"pkg": "same"}}
	st := &state.State{Tools: map[string]state.ToolState{"primary": primary, "alias": alias}}
	_, removed, failed := removeUndoTools(context.Background(), []string{"primary"}, st, exec.New(), "linux")
	if !failed || removed["primary"] || len(st.Tools) != 2 {
		t.Fatalf("undo accepted shared package: failed=%v removed=%v state=%v", failed, removed, st.Tools)
	}
}

func TestSharedPackageTargetCannotBeUpgraded(t *testing.T) {
	primary := state.ToolState{Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "same"}}
	alias := state.ToolState{Method: "npm", MethodKind: "npm", ObservedOnly: true, Config: map[string]any{"pkg": "same"}}
	st := &state.State{Tools: map[string]state.ToolState{"primary": primary, "alias": alias}}
	_, failures := collectOutdatedTools(context.Background(), st, &config.Schema{Tools: map[string]*config.Tool{"primary": {Name: "primary"}}}, nil, "primary", nil, "")
	if len(failures) != 1 || failures[0].Status != "failed" {
		t.Fatalf("upgrade discovery accepted shared package: %+v", failures)
	}
}
