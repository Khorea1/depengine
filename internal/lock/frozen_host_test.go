package lock

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	deplog "github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
)

// A v2 projection omits tools whose every method is excluded on the host. With
// facts, frozen validation must accept that lock; without facts it still
// demands whole-schema coverage.
func TestValidateFrozenForHostIgnoresInapplicableTools(t *testing.T) {
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"portable": {Name: "portable", Methods: []*config.MethodCandidate{{
			Kind: "http", Config: map[string]any{"url": "https://example.test/portable.tar.gz"},
		}}},
		"foreign": {Name: "foreign", Methods: []*config.MethodCandidate{{
			Kind: "http",
			Config: map[string]any{
				"url": "https://example.test/foreign.tar.gz",
			},
			When: &config.Condition{OS: []string{"plan9"}},
		}}},
	}}
	frozen := frozenV2TestLock(t, schema, "portable")

	facts := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	if err := ValidateFrozenForHost(schema, frozen, facts, newHostSelector(schema, facts)); err != nil {
		t.Fatalf("ValidateFrozenForHost() rejected a projection without the inapplicable tool: %v", err)
	}
	if err := ValidateFrozen(schema, frozen); err == nil {
		t.Fatal("strict ValidateFrozen() accepted a projection missing a tool")
	}
}

func TestFrozenDistributionCoverageDependsOnHost(t *testing.T) {
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"portable": {Name: "portable", Methods: []*config.MethodCandidate{{Kind: "http", Config: map[string]any{"url": "https://example.test/portable"}}}},
		"foreign": {Name: "foreign", Methods: []*config.MethodCandidate{{
			Kind: "http", Config: map[string]any{"url": "https://example.test/tool"},
			Distributions: []config.Distribution{{When: &config.Condition{OS: []string{"windows"}}}},
		}}},
	}}
	frozen := frozenV2TestLock(t, schema, "portable")
	linux := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	if err := ValidateFrozenForHost(schema, frozen, linux, newHostSelector(schema, linux)); err != nil {
		t.Fatalf("missing pin for an excluded distribution: %v", err)
	}
	windows := &platform.Facts{DistroID: "windows", OS: "windows", TargetArch: "x86_64"}
	if err := ValidateFrozenForHost(schema, frozen, windows, newHostSelector(schema, windows)); err == nil {
		t.Fatal("accepted a missing pin on a matching host")
	}
}

func TestValidateFrozenForHostRejectsUncoveredCandidates(t *testing.T) {
	facts := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	for _, tc := range []struct {
		name string
		tool *config.Tool
	}{
		{"applicable", &config.Tool{Name: "foreign", Methods: []*config.MethodCandidate{{Kind: "cargo", Config: map[string]any{"pkg": "foreign"}}}}},
		{"unmatched method_only", &config.Tool{Name: "foreign", MethodOnly: []string{"go"}, Methods: []*config.MethodCandidate{{Kind: "cargo"}}}},
		{"ambiguous distributions", &config.Tool{Name: "foreign", Methods: []*config.MethodCandidate{{
			Kind: "http", Config: map[string]any{"url": "https://example.test/tool"},
			Distributions: []config.Distribution{
				{When: &config.Condition{OS: []string{"linux"}}},
				{When: &config.Condition{Arch: []string{"x86_64"}}},
			},
		}}}},
		{"no matching distribution but applicable fallback", &config.Tool{Name: "foreign", Methods: []*config.MethodCandidate{{
			Kind: "http", Config: map[string]any{"url": "https://example.test/tool"},
			Distributions: []config.Distribution{{When: &config.Condition{OS: []string{"windows"}}}},
		}, {Kind: "cargo", Config: map[string]any{"pkg": "foreign"}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := &config.Schema{Tools: map[string]*config.Tool{
				"portable": {Name: "portable", Methods: []*config.MethodCandidate{{Kind: "http", Config: map[string]any{"url": "https://example.test/portable"}}}},
				"foreign":  tc.tool,
			}}
			frozen := frozenV2TestLock(t, schema, "portable")
			if err := ValidateFrozenForHost(schema, frozen, facts, newHostSelector(schema, facts)); err == nil {
				t.Fatal("frozen validation accepted an uncovered or invalid tool")
			}
		})
	}
}

func TestValidateFrozenForHostSelectsNativeAlias(t *testing.T) {
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"portable": {Name: "portable", Methods: []*config.MethodCandidate{{Kind: "http", Config: map[string]any{"url": "https://example.test/portable"}}}},
		"foreign": {Name: "foreign", MethodOnly: []string{"apt"}, Methods: []*config.MethodCandidate{
			{Kind: "native", When: &config.Condition{DistroFamily: []string{"arch"}}},
			{Kind: "http", Config: map[string]any{"url": "https://example.test/foreign"}},
		}},
	}}
	frozen := frozenV2TestLock(t, schema, "portable")
	facts := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	if err := ValidateFrozenForHost(schema, frozen, facts, newHostSelector(schema, facts)); err != nil {
		t.Fatalf("native alias did not select the inapplicable candidate: %v", err)
	}
}

func newHostSelector(schema *config.Schema, facts *platform.Facts) ToolCoverageSelector {
	e := exec.New()
	exec.WithFacts(facts)(e)
	exec.WithDefaultMethodOrder(schema.Defaults.MethodOrder)(e)
	return e
}

func TestValidateFrozenForHostRequiresSelectorWhenFactsPresent(t *testing.T) {
	schema := &config.Schema{Tools: map[string]*config.Tool{}}
	frozen := frozenV2TestLock(t, schema)
	facts := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	if err := ValidateFrozenForHost(schema, frozen, facts, nil); err == nil {
		t.Fatal("host-scoped validation accepted a nil coverage selector")
	}
}

// A same-kind mirror that frozen checksum validation cannot decide (unknown
// is_android) must not fail validation for the projected candidate, whether
// the undecidable guard sits on the method or on one of its distributions.
// The discard is recorded by name, never silent. A decidable but ambiguous
// mirror still fails: only undecidability is discarded.
func TestValidateFrozenChecksumDiscardsUndecidableMirrorWithRecord(t *testing.T) {
	facts := &platform.Facts{DistroID: "debian", OS: "linux", TargetArch: "x86_64"}
	firstSum := "sha256:" + strings.Repeat("a", 64)
	secondSum := "sha256:" + strings.Repeat("b", 64)
	android := true
	for _, tc := range []struct {
		name   string
		second *config.MethodCandidate
		wantOK bool
	}{
		{"undecidable distribution", &config.MethodCandidate{
			Kind: "http", Label: "second",
			Config:        map[string]any{"url": "https://example.test/second", "checksum": secondSum},
			Distributions: []config.Distribution{{When: &config.Condition{IsAndroid: &android}}},
		}, true},
		{"undecidable method guard", &config.MethodCandidate{
			Kind: "http", Label: "second",
			Config: map[string]any{"url": "https://example.test/second", "checksum": secondSum},
			When:   &config.Condition{IsAndroid: &android},
		}, true},
		{"ambiguous distributions", &config.MethodCandidate{
			Kind: "http", Label: "second",
			Config: map[string]any{"url": "https://example.test/second", "checksum": secondSum},
			Distributions: []config.Distribution{
				{When: &config.Condition{OS: []string{"linux"}}},
				{When: &config.Condition{Arch: []string{"x86_64"}}},
			},
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := &config.Schema{Tools: map[string]*config.Tool{
				"demo": {Name: "demo", Methods: []*config.MethodCandidate{
					{Kind: "http", Label: "first", Config: map[string]any{"url": "https://example.test/first", "checksum": firstSum}},
					tc.second,
				}},
			}}
			methods, sources, err := SnapshotIntentMetadata(schema)
			if err != nil {
				t.Fatal(err)
			}
			resolved := plan.New("demo", "http", true)
			resolved.Identity.Version = "1.0.0"
			resolved.Artifacts = []plan.Artifact{{URL: "https://example.test/first", Checksum: firstSum}}
			doc, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{resolved})
			if err != nil {
				t.Fatal(err)
			}
			frozen, err := NewUniversal(doc, methods, sources)
			if err != nil {
				t.Fatal(err)
			}
			frozen.AndroidFacts = SnapshotAndroid(schema, facts)

			var logBuf bytes.Buffer
			saved := deplog.Default
			deplog.Default = deplog.New(&logBuf, deplog.LevelInfo)
			t.Cleanup(func() { deplog.Default = saved })

			err = ValidateFrozenForHost(schema, frozen, facts, newHostSelector(schema, facts))
			if tc.wantOK && err != nil {
				t.Fatalf("ValidateFrozenForHost() = %v, want undecidable mirror discarded", err)
			}
			if !tc.wantOK && err == nil {
				t.Fatal("ValidateFrozenForHost() accepted an ambiguous mirror")
			}
			if tc.wantOK {
				record := logBuf.String()
				for _, want := range []string{"demo", "second", "is_android"} {
					if !strings.Contains(record, want) {
						t.Fatalf("discard record %q does not name %q", record, want)
					}
				}
			}
		})
	}
}
