package exec

import (
	"context"
	"os"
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

// isolateHostConfig points the host registry and host mutation lock at tmp on
// every OS and returns the registry file the command under test will read.
func isolateHostConfig(t *testing.T, tmp string) string {
	t.Helper()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("APPDATA", filepath.Join(tmp, "config"))
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(configDir, "depengine", "host-roots.json")
}

// seedOtherRoot records one tool in a second independent state root and leaves
// the process pointed back at root A.
func seedOtherRoot(t *testing.T, tmp string, tracked depstate.ToolState) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "root-b"))
	if err := depstate.Save(&depstate.State{Version: depstate.CurrentVersion, Tools: map[string]depstate.ToolState{"other": tracked}}); err != nil {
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
}

func TestCrossStateInstallAndWhyRefuseUnreadableEvidence(t *testing.T) {
	for _, corrupt := range []string{"registry", "state"} {
		t.Run(corrupt, func(t *testing.T) {
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			path := isolateHostConfig(t, tmp)
			seedOtherRoot(t, tmp, depstate.ToolState{
				Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "probe"},
			})
			if corrupt == "state" {
				path = filepath.Join(tmp, "root-b", "depengine", "state.json")
			}
			if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
				t.Fatal(err)
			}
			installs := 0
			adapter := &versionedPkgAdapter{
				testMockAdapter: &testMockAdapter{kindValue: "npm", stateful: true, installFunc: func(string) error { installs++; return nil }},
				pkg:             "probe", version: "2.0.0",
			}
			ex := preferenceGuardExecutor(adapter)
			method := &config.MethodCandidate{Kind: "npm", Config: map[string]any{"pkg": "probe", "version": "2.0.0"}}
			report, err := ex.Execute(context.Background(), preferenceGuardSchema(method), "linux")
			if err != nil {
				t.Fatal(err)
			}
			if got := report.Tools[0]; got.Status != StatusFailed || !strings.Contains(got.Error, "cannot verify other state roots") {
				t.Fatalf("install did not refuse unreadable %s: %+v", corrupt, got)
			}
			if installs != 0 {
				t.Fatalf("installs = %d, want none", installs)
			}
			tool := &config.Tool{Name: "probe", Methods: []*config.MethodCandidate{method}}
			attempts := ex.ExplainToolWithTrackedTools(context.Background(), tool, "linux", nil)
			if len(attempts) != 1 || attempts[0].Status != "failed" || attempts[0].ReasonCode != ReasonCrossStateConflict || !strings.Contains(attempts[0].Error, "cannot verify other state roots") {
				t.Fatalf("why did not report unreadable %s: %+v", corrupt, attempts)
			}
		})
	}
}

func TestCrossStateNativeBatchRefusesUnreadableRegistry(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	path := isolateHostConfig(t, tmp)
	seedOtherRoot(t, tmp, depstate.ToolState{Method: "native", MethodKind: "native", Config: map[string]any{"pkg": "probe"}})
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	adapter := &sharedPackageAdapter{kind: "native", pkg: "probe"}
	ex := preferenceGuardExecutor(adapter)
	ex.facts.DistroID = "arch"
	schema := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"native"}},
		Tools: map[string]*config.Tool{
			"probe": {Name: "probe", Methods: []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "probe"}}}},
			"other": {Name: "other", Methods: []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "other"}}}},
		},
	}
	report, err := ex.Execute(context.Background(), schema, "arch")
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range report.Tools {
		if result.Status != StatusFailed || !strings.Contains(result.Error, "cannot verify other state roots") {
			t.Fatalf("batch bypassed unreadable registry: %+v", result)
		}
	}
	if adapter.installs != 0 {
		t.Fatalf("native installs = %d, want none", adapter.installs)
	}
}

// Installing a different package version while another root tracks the same
// package at an unknown version cannot be proven compatible; it must refuse.
func TestCrossStateInstallRefusesWhenOtherRootsVersionIsUnknown(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	seedOtherRoot(t, tmp, depstate.ToolState{
		Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "probe"},
	})

	installs := 0
	adapter := &versionedPkgAdapter{
		testMockAdapter: &testMockAdapter{
			kindValue: "npm", stateful: true,
			installFunc: func(string) error { installs++; return nil },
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
	if got.Status != StatusFailed || !strings.Contains(got.Error, "cannot prove") {
		t.Fatalf("unknown other version was not a fail-closed conflict: %+v", got)
	}
	if installs != 0 {
		t.Fatalf("installs = %d, want none", installs)
	}
}

// why is read-only but must not present a cross-state refusal as runnable.
func TestWhyExplainsCrossStateVersionConflict(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	seedOtherRoot(t, tmp, depstate.ToolState{
		Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "probe"},
	})

	adapter := &versionedPkgAdapter{testMockAdapter: &testMockAdapter{kindValue: "npm", stateful: true}, pkg: "probe", version: "2.0.0"}
	ex := preferenceGuardExecutor(adapter)
	tool := &config.Tool{Name: "probe", Methods: []*config.MethodCandidate{
		{Kind: "npm", Config: map[string]any{"pkg": "probe", "version": "2.0.0"}},
	}}
	attempts := ex.ExplainToolWithTrackedTools(context.Background(), tool, "linux", nil)
	if len(attempts) != 1 || attempts[0].Status != "failed" || attempts[0].ReasonCode != ReasonCrossStateConflict {
		t.Fatalf("why must explain the cross-state conflict, got %+v", attempts)
	}
	if !strings.Contains(attempts[0].Error, "cannot prove") {
		t.Fatalf("why diagnostic must explain the unproven version: %q", attempts[0].Error)
	}
}

// The native batch shortcut is only an optimization; it must not install a
// package another live state root tracks at an unproven version.
func TestCrossStateNativeBatchFallsBackToSerialRefusal(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	seedOtherRoot(t, tmp, depstate.ToolState{
		Method: "native", MethodKind: "native", Version: "1.0.0", Config: map[string]any{"pkg": "shared-pkg", "version": "1.0.0"},
	})

	native := &sharedPackageAdapter{kind: "native", pkg: "shared-pkg"}
	ex := preferenceGuardExecutor(native)
	ex.facts.DistroID = "arch"
	schema := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"native"}},
		Tools: map[string]*config.Tool{
			"alias": {Name: "alias", Methods: []*config.MethodCandidate{
				{Kind: "native", Config: map[string]any{"pkg": "shared-pkg"}},
			}},
			"other": {Name: "other", Methods: []*config.MethodCandidate{
				{Kind: "native", Config: map[string]any{"pkg": "other"}},
			}},
		},
	}

	report, err := ex.Execute(context.Background(), schema, "arch")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	results := make(map[string]ToolResult)
	for _, r := range report.Tools {
		results[r.Tool] = r
	}
	if results["alias"].Status != StatusFailed || !strings.Contains(results["alias"].Error, "cannot prove") {
		t.Fatalf("native batch bypassed the cross-state guard: %+v", results["alias"])
	}
	if results["other"].Status != StatusInstalled {
		t.Fatalf("unrelated native tool must still install: %+v", results["other"])
	}
}

// An unversioned install cannot prove it preserves another root's concrete
// version either; it must refuse rather than resolve to whatever is current.
func TestCrossStateInstallRefusesWhenDesiredVersionIsUnknown(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	seedOtherRoot(t, tmp, depstate.ToolState{
		Method: "npm", MethodKind: "npm", Version: "1.0.0", Config: map[string]any{"pkg": "probe", "version": "1.0.0"},
	})

	installs := 0
	adapter := &versionedPkgAdapter{
		testMockAdapter: &testMockAdapter{
			kindValue: "npm", stateful: true,
			installFunc: func(string) error { installs++; return nil },
		},
		pkg: "probe",
	}
	ex := preferenceGuardExecutor(adapter)
	report, err := ex.Execute(context.Background(), preferenceGuardSchema(&config.MethodCandidate{
		Kind:   "npm",
		Config: map[string]any{"pkg": "probe"},
	}), "linux")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	got := report.Tools[0]
	if got.Status != StatusFailed || !strings.Contains(got.Error, "cannot prove") {
		t.Fatalf("unknown desired version was not a fail-closed conflict: %+v", got)
	}
	if installs != 0 {
		t.Fatalf("installs = %d, want none", installs)
	}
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

// AUR helpers install into pacman's database, so a native pacman mutation must
// see an AUR record for the same package as the same physical resource instead
// of treating the different method labels as disjoint.
func TestCrossStateMutationConflictSeesTheSamePacmanDatabase(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	seedOtherRoot(t, tmp, depstate.ToolState{
		Method: "aur", MethodKind: "aur", Version: "1.0.0", Config: map[string]any{"pkg": "probe", "version": "1.0.0"},
	})

	detail, err := crossStateMutationConflict("probe", "native", "arch", "probe", "2.0.0")
	if err != nil {
		t.Fatalf("crossStateMutationConflict() error = %v", err)
	}
	if !strings.Contains(detail, "1.0.0") || !strings.Contains(detail, "2.0.0") {
		t.Fatalf("native pacman mutation did not see the AUR record: %q", detail)
	}
}

// A declared database that the current host's native manager does not use must
// not become a false conflict: deb writes dpkg, and pacman's database is not
// dpkg, even though both are "native-ish" method kinds.
func TestCrossStateMutationConflictKeepsSeparateDatabases(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	seedOtherRoot(t, tmp, depstate.ToolState{
		Method: "aur", MethodKind: "aur", Version: "1.0.0", Config: map[string]any{"pkg": "probe", "version": "1.0.0"},
	})

	detail, err := crossStateMutationConflict("probe", "deb", "arch", "probe", "2.0.0")
	if err != nil {
		t.Fatalf("crossStateMutationConflict() error = %v", err)
	}
	if detail != "" {
		t.Fatalf("deb on a pacman host must not conflict with the pacman database: %q", detail)
	}
}

// The deb method writes dpkg's database, which is also what a dpkg-based
// native manager mutates, so a native record must block a deb replacement of
// the same package on a Debian-like host.
func TestCrossStateDebSeesTheNativeDpkgRecord(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	seedOtherRoot(t, tmp, depstate.ToolState{
		Method: "native", MethodKind: "native", Version: "1.0.0", Config: map[string]any{"pkg": "probe", "version": "1.0.0"},
	})

	detail, err := crossStateMutationConflict("probe", "deb", "debian", "probe", "2.0.0")
	if err != nil {
		t.Fatalf("crossStateMutationConflict() error = %v", err)
	}
	if !strings.Contains(detail, "1.0.0") || !strings.Contains(detail, "2.0.0") {
		t.Fatalf("deb mutation did not see the native dpkg record: %q", detail)
	}
}
