package app

import (
	"context"
	"slices"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

// Baseline for Lua authorship: the installed Go definition stays fixed across
// cases. Only the declared guard changes; the Linux edge and probe do not.
func TestReconcileStatusToolsRequiredGuardBaseline(t *testing.T) {
	const dep = "helper"
	candidate := &config.MethodCandidate{Kind: "go", Config: map[string]any{
		"pkg": "example.test/demo", "version": "v1.0.0",
	}}
	makeTool := func(os ...string) *config.Tool {
		return &config.Tool{
			Name: "demo", Requires: []string{dep}, Methods: []*config.MethodCandidate{candidate},
			RequiresWhen: map[string]*config.Condition{dep: {OS: os}},
		}
	}
	original := makeTool("linux", "darwin")
	hash := state.DesiredStateHash(original)
	if hash == "" {
		t.Fatal("baseline must have a recorded desired-state hash")
	}
	installed := map[string]state.ToolState{
		"demo": {Method: "go", MethodKind: "go", Config: candidate.Config, Version: "v1.0.0", DesiredStateHash: hash},
	}
	facts := &platform.Facts{OS: "linux", TargetFamily: "unix", DistroID: "debian"}
	for _, tc := range []struct {
		name string
		tool *config.Tool
		want string
	}{
		{"original", original, "installed"},
		{"reordered condition", makeTool("darwin", "linux"), "installed"},
		{"changed condition, same host edge", makeTool("linux", "freebsd"), "outdated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.tool.EffectiveRequires(facts); !slices.Equal(got, []string{dep}) {
				t.Fatalf("effective requirements = %v, want [%s]", got, dep)
			}
			obs := plan.Observation{
				Presence:    plan.PresencePresent,
				Identity:    plan.ObservedIdentity{Package: "example.test/demo", Version: "v1.0.0"},
				KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion},
			}
			ex := exec.New()
			exec.WithFacts(facts)(ex)
			exec.WithAdapters(&phaseTestAdapter{available: true, observation: &obs})(ex)
			exec.WithRunner(&run.FakeRunner{})(ex)
			schema := &config.Schema{Tools: map[string]*config.Tool{"demo": tc.tool}}
			got := reconcileStatusTools(context.Background(), []toolStatus{{Name: "demo", Status: "installed"}}, installed, schema, nil, ex, "debian")[0]
			if got.Verification == nil || got.Verification.State != plan.StateSatisfied {
				t.Fatalf("verification = %+v, want satisfied", got.Verification)
			}
			if got.Status != tc.want {
				t.Fatalf("status = %q, want %q", got.Status, tc.want)
			}
		})
	}
}
