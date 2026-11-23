package exec

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	depstate "github.com/Khorea1/depengine/internal/state"
)

// versionedPkgAdapter resolves every candidate to a concrete package version,
// like a registry-backed ecosystem adapter would.
type versionedPkgAdapter struct {
	*testMockAdapter
	pkg     string
	version string
}

func (a *versionedPkgAdapter) ResolvePlan(_ context.Context, _ run.Runner, tool *config.Tool, method *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved := plan.New(tool.Name, method.Kind, false)
	if intent != nil {
		resolved = intent.Clone()
	}
	resolved.Identity.Package = a.pkg
	resolved.Identity.Version = a.version
	return &resolved, nil
}

func TestCrossStateInstallCannotReplaceAnotherRootsVersion(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))

	// Another live state root tracks the same package at an older version.
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "root-b"))
	if err := depstate.Save(&depstate.State{Version: depstate.CurrentVersion, Tools: map[string]depstate.ToolState{
		"other": {Method: "npm", MethodKind: "npm", Version: "1.0.0", Config: map[string]any{"pkg": "probe", "version": "1.0.0"}},
	}}); err != nil {
		t.Fatal(err)
	}
	other, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := depstate.RecordHostRoot(other); err != nil {
		t.Fatal(err)
	}

	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "root-a"))
	installs := 0
	adapter := &versionedPkgAdapter{
		testMockAdapter: &testMockAdapter{
			kindValue: "npm",
			stateful:  true,
			installFunc: func(string) error {
				installs++
				return nil
			},
		},
		pkg:     "probe",
		version: "2.0.0",
	}
	ex := preferenceGuardExecutor(adapter)
	report, err := ex.Execute(context.Background(), preferenceGuardSchema(&config.MethodCandidate{
		Kind:   "npm",
		Config: map[string]any{"pkg": "probe", "version": "2.0.0"},
	}), "linux")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	got := report.Tools[0]
	if got.Status != StatusFailed {
		t.Fatalf("status = %v, want failed: %+v", got.Status, got)
	}
	if !strings.Contains(got.Error, "1.0.0") || !strings.Contains(got.Error, "2.0.0") {
		t.Fatalf("diagnostic does not name both versions: %q", got.Error)
	}
	if installs != 0 {
		t.Fatalf("installs = %d, want none", installs)
	}
}
