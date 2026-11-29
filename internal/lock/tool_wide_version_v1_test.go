package lock

import (
	"context"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/ecosystem"
	"github.com/Khorea1/depengine/internal/planner"
	"github.com/Khorea1/depengine/internal/run"
)

// A tool-wide exact version is not a mutable npm dist-tag. V1 application
// must not pin "latest" on top of the version the user explicitly requested.
func TestToolWideVersionDoesNotApplyLegacyRegistryPin(t *testing.T) {
	for _, kind := range []string{"npm", "pnpm", "yarn"} {
		t.Run(kind, func(t *testing.T) {
			method := &config.MethodCandidate{Kind: kind, Config: map[string]any{"pkg": "example-probe"}}
			tool := &config.Tool{Name: "probe", Version: "1.2.3", Methods: []*config.MethodCandidate{method}}
			schema := &config.Schema{Tools: map[string]*config.Tool{"probe": tool}}
			stale := &Lock{Version: 1, Tools: map[string]ToolPin{toolKey("probe", kind, 0): {
				PackageVersion: "2.0.0", PackageSelector: "4985387215c59ae038b12e6a44c57eb88bccc31716520cb835fb17a0b59c7bcf",
			}}}
			methods, sources, err := SnapshotIntentMetadata(schema)
			if err != nil {
				t.Fatal(err)
			}
			stale.MethodsHash, stale.SourceHash = methods, sources
			ApplyLegacyV1(schema, stale)
			if method.LockedVersion != "" {
				t.Fatalf("exact tool version obtained stale locked version %q", method.LockedVersion)
			}
			projected := config.ProjectToolVersion(tool, method)
			intent, err := planner.BuildCandidateIntent(tool, projected)
			if err != nil {
				t.Fatal(err)
			}
			resolved, err := ecosystem.NewBaseAdapter(ecosystem.Configs[kind]).ResolvePlan(
				context.Background(), &run.FakeRunner{}, tool, projected, &intent)
			if err != nil {
				t.Fatalf("exact version rejected by adapter: %v", err)
			}
			if resolved.Identity.Version != "1.2.3" {
				t.Fatalf("resolved version = %q, want tool version", resolved.Identity.Version)
			}
			// Frozen v1 with stale "latest" must not be replayed as an exact version.
			if err := ValidateFrozen(schema, stale); err == nil || !strings.Contains(err.Error(), "package version request changed") {
				t.Fatalf("frozen stale pin validation = %v", err)
			}
		})
	}
}
