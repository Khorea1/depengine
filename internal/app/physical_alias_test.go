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
