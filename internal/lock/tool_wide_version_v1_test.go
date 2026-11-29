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

// A tool-wide exact version is not a mutable npm dist-tag. V1 resolution
// must not pin "latest" on top of the version the user explicitly requested.
func TestToolWideVersionDoesNotCreateOrApplyLegacyRegistryPin(t *testing.T) {
	for _, kind := range []string{"npm", "pnpm", "yarn"} {
		t.Run(kind, func(t *testing.T) {
			method := &config.MethodCandidate{Kind: kind, Config: map[string]any{"pkg": "example-probe"}}
			tool := &config.Tool{Name: "probe", Version: "1.2.3", Methods: []*config.MethodCandidate{method}}
			schema := &config.Schema{Tools: map[string]*config.Tool{"probe": tool}}
			resolver := &run.FakeRunner{Stdout: `"2.0.0"`}
			fresh, err := ResolveLegacyV1(context.Background(), schema, resolver)
			if err != nil {
				t.Fatal(err)
			}
			if len(resolver.Calls) != 0 {
				t.Fatalf("tool-wide version unexpectedly resolved latest: %+v", resolver.Calls)
			}
			if _, ok := fresh.Tools[toolKey("probe", kind, 0)]; ok {
				t.Fatalf("explicit version generated a registry pin: %+v", fresh.Tools)
			}

			stale := &Lock{Version: 1, Tools: map[string]ToolPin{toolKey("probe", kind, 0): {
				PackageVersion: "2.0.0", PackageSelector: "obsolete-selector",
			}}}
			methods, sources, err := SnapshotIntentMetadata(schema)
			if err != nil {
				t.Fatal(err)
			}
			stale.MethodsHash, stale.SourceHash = methods, sources
			// Old mutable pins must be cleared even when new resolution needs no pin.
			merged := mustMergeLegacyV1(t, stale, fresh)
			if pin := merged.Tools[toolKey("probe", kind, 0)]; pin.PackageVersion != "" || pin.PackageSelector != "" {
				t.Fatalf("stale registry pin survived exact-version requirement: %+v", pin)
			}
			ApplyLegacyV1(schema, merged)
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
