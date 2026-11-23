package exec

import (
	"context"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/state"
)

// Two logical tools in one schema that declare the same physical package must
// never both become managed owners of it. Whichever runs second observes a
// package depengine installed in this same run, so it is not an external
// installation and must not be adopted as a second managed owner.
func TestSameRunDuplicatePackageYieldsSingleManagedOwner(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	npm := installedSharedPackage("npm", "shared-pkg", "")
	npm.installed = nil
	ex := preferenceGuardExecutor(npm)
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"npm"}},
		Tools: map[string]*config.Tool{
			"alpha": {Name: "alpha", Methods: []*config.MethodCandidate{
				{Kind: "npm", Config: map[string]any{"pkg": "shared-pkg"}},
			}},
			"beta": {Name: "beta", Methods: []*config.MethodCandidate{
				{Kind: "npm", Config: map[string]any{"pkg": "shared-pkg"}},
			}},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "linux")
	if err != nil {
		t.Fatal(err)
	}
	results := make(map[string]ToolResult)
	for _, r := range report.Tools {
		results[r.Tool] = r
	}

	persisted, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	managed := 0
	for name, tracked := range persisted.Tools {
		if !tracked.ObservedOnly {
			managed++
			if name != "alpha" && name != "beta" {
				t.Fatalf("unexpected tracked tool %q: %+v", name, tracked)
			}
		}
	}
	if managed != 1 {
		t.Fatalf("managed owners of one physical package = %d, want 1 (tools: %+v)", managed, persisted.Tools)
	}
	// The second tool observed the package depengine installed in this run, so
	// it must remain visible as an external observation rather than vanish.
	second, ok := persisted.Tools["beta"]
	if !ok {
		t.Fatalf("second tool was reported installed but not tracked: %+v", persisted.Tools)
	}
	if !second.ObservedOnly {
		t.Fatalf("second tool must not claim ownership: %+v", second)
	}
	if npm.installs != 1 {
		t.Fatalf("installer calls = %d, want 1", npm.installs)
	}
	for name, result := range results {
		if result.Status == StatusFailed {
			t.Fatalf("%s failed unexpectedly: %+v", name, result)
		}
	}
}
