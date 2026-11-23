package exec

import (
	"context"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	depstate "github.com/Khorea1/depengine/internal/state"
)

var (
	archiveChecksumOld = "sha256:" + strings.Repeat("a", 64)
	archiveChecksumNew = "sha256:" + strings.Repeat("b", 64)
)

func TestTrackedArtifactConflictRequiresComparableArchiveProvenance(t *testing.T) {
	method := &config.MethodCandidate{Kind: "http", Config: map[string]any{"url": "https://example.test/tool.tar.gz"}}
	resolved := plan.New("demo", "http", false)
	resolved.Artifacts = []plan.Artifact{{URL: "https://example.test/tool.tar.gz", Checksum: archiveChecksumNew}}

	archive := depstate.ToolState{
		Method:             "http",
		MethodKind:         "http",
		OwnsArchivePayload: true,
		Config:             map[string]any{"checksum": archiveChecksumOld},
	}

	tests := []struct {
		name    string
		tracked depstate.ToolState
		exists  bool
		desired string
		want    bool
	}{
		{name: "different pinned checksum", tracked: archive, exists: true, desired: archiveChecksumNew, want: true},
		{name: "same checksum", tracked: archive, exists: true, desired: archiveChecksumOld, want: false},
		{name: "unpinned desired artifact", tracked: archive, exists: true, desired: "sha256:auto", want: false},
		{name: "no tracked record", tracked: archive, exists: false, desired: archiveChecksumNew, want: false},
		{name: "raw file is verified by bytes, not provenance", tracked: depstate.ToolState{
			Method: "http", MethodKind: "http", Config: map[string]any{"checksum": archiveChecksumOld},
		}, exists: true, desired: archiveChecksumNew, want: false},
		{name: "record without a comparable checksum", tracked: depstate.ToolState{
			Method: "http", MethodKind: "http", OwnsArchivePayload: true, Config: map[string]any{},
		}, exists: true, desired: archiveChecksumNew, want: false},
		{name: "external observation carries no provenance", tracked: depstate.ToolState{
			Method: "http", MethodKind: "http", OwnsArchivePayload: true, ObservedOnly: true,
			Config: map[string]any{"checksum": archiveChecksumOld},
		}, exists: true, desired: archiveChecksumNew, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tools := map[string]depstate.ToolState{}
			if tt.exists {
				tools["demo"] = tt.tracked
			}
			resolved.Artifacts[0].Checksum = tt.desired
			detail := trackedArtifactConflictMessage("demo", method, &resolved, tools)
			if got := detail != ""; got != tt.want {
				t.Fatalf("conflict = %q, want reported=%v", detail, tt.want)
			}
			if tt.want && (!strings.Contains(detail, archiveChecksumOld) || !strings.Contains(detail, archiveChecksumNew)) {
				t.Fatalf("diagnostic does not name both artifacts: %q", detail)
			}
		})
	}
}

func TestLiteralArtifactChecksumNormalizesOnlyConcretePins(t *testing.T) {
	upper := "sha256:" + strings.ToUpper(strings.Repeat("a", 64))
	tests := map[string]string{
		upper:                            archiveChecksumOld,
		"  " + archiveChecksumOld + "  ": archiveChecksumOld,
		"sha256:auto":                    "",
		"":                               "",
		"sha256":                         "",
		"sha256:":                        "",
		"b3:deadbeef":                    "b3:deadbeef",
		"checksum-without-alg":           "",
	}
	for input, want := range tests {
		if got := literalArtifactChecksum(input); got != want {
			t.Fatalf("literalArtifactChecksum(%q) = %q, want %q", input, got, want)
		}
	}
}

// pinnedArchiveAdapter resolves every http candidate to a concrete archive
// artifact, which is what the executor would receive from the real adapter.
type pinnedArchiveAdapter struct {
	*testMockAdapter
	checksum string
}

func (a *pinnedArchiveAdapter) ResolvePlan(_ context.Context, _ run.Runner, tool *config.Tool, method *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved := plan.New(tool.Name, method.Kind, false)
	if intent != nil {
		resolved = intent.Clone()
	}
	resolved.Artifacts = []plan.Artifact{{
		URL:      "https://example.test/tool.tar.gz",
		Checksum: a.checksum,
	}}
	return &resolved, nil
}

func seedTrackedArchive(t *testing.T, checksum string) {
	t.Helper()
	locked, err := depstate.LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	locked.State().Tools["probe"] = depstate.ToolState{
		Method:             "http",
		MethodKind:         "http",
		InstalledAt:        "2026-11-22T00:00:00Z",
		OwnsArchivePayload: true,
		RootRequested:      true,
		Config:             map[string]any{"url": "https://example.test/tool.tar.gz", "checksum": checksum},
	}
	if err := locked.Save(); err != nil {
		t.Fatal(err)
	}
	if err := locked.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSatisfiedArchiveCannotBeRelabeledAsAnotherArtifact(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	seedTrackedArchive(t, archiveChecksumOld)

	installs := 0
	adapter := &pinnedArchiveAdapter{
		testMockAdapter: &testMockAdapter{
			kindValue: "http",
			stateful:  true,
			installed: map[string]bool{"probe": true},
			installFunc: func(string) error {
				installs++
				return nil
			},
		},
		checksum: archiveChecksumNew,
	}
	ex := preferenceGuardExecutor(adapter)
	report, err := ex.Execute(context.Background(), preferenceGuardSchema(&config.MethodCandidate{
		Kind:   "http",
		Config: map[string]any{"url": "https://example.test/tool.tar.gz", "checksum": archiveChecksumNew},
	}), "linux")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if len(report.Tools) != 1 {
		t.Fatalf("report = %+v", report.Tools)
	}
	got := report.Tools[0]
	if got.Status != StatusFailed {
		t.Fatalf("status = %v, want failed: %+v", got.Status, got)
	}
	if !strings.Contains(got.Error, archiveChecksumOld) || !strings.Contains(got.Error, archiveChecksumNew) {
		t.Fatalf("diagnostic does not name both artifacts: %q", got.Error)
	}
	if installs != 0 {
		t.Fatalf("installs = %d, want none", installs)
	}
	persisted, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if checksum, _ := persisted.Tools["probe"].Config["checksum"].(string); checksum != archiveChecksumOld {
		t.Fatalf("tracked artifact was relabeled: %#v", persisted.Tools["probe"].Config)
	}
}

func TestSatisfiedArchiveWithSameArtifactStaysIdempotent(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	seedTrackedArchive(t, archiveChecksumNew)

	adapter := &pinnedArchiveAdapter{
		testMockAdapter: &testMockAdapter{
			kindValue: "http",
			stateful:  true,
			installed: map[string]bool{"probe": true},
			installFunc: func(string) error {
				t.Fatal("idempotent run must not install")
				return nil
			},
		},
		checksum: archiveChecksumNew,
	}
	ex := preferenceGuardExecutor(adapter)
	report, err := ex.Execute(context.Background(), preferenceGuardSchema(&config.MethodCandidate{
		Kind:   "http",
		Config: map[string]any{"url": "https://example.test/tool.tar.gz", "checksum": archiveChecksumNew},
	}), "linux")
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if got := report.Tools[0]; got.Status != StatusAlready {
		t.Fatalf("status = %v, want already installed: %+v", got.Status, got)
	}
}
