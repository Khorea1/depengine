package exec

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

func TestAndroidExclusiveSelection(t *testing.T) {
	for _, raw := range []string{`{}`, `{"is_android":null}`, `{"is_android":true}`, `{"is_android":false}`} {
		t.Run(raw, func(t *testing.T) {
			var f platform.Facts
			if err := json.Unmarshal([]byte(raw), &f); err != nil {
				t.Fatal(err)
			}
			ex := New()
			WithFacts(&f)(ex)
			for _, want := range []bool{false, true} {
				guard := &config.Condition{IsAndroid: &want}
				m := &config.MethodCandidate{Kind: "native", When: guard, Config: map[string]any{"pkg": "demo"}}
				tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{m}}
				applies, err := ex.LockToolApplies(tool, "debian")
				if raw == "{}" || strings.Contains(raw, "null") {
					if applies || err == nil || !strings.Contains(err.Error(), "is_android") {
						t.Fatalf("guard %v: applies=%v, err=%v", want, applies, err)
					}
					attempts := ex.ExplainTool(t.Context(), tool, "debian")
					if len(attempts) != 1 || attempts[0].Status != "failed" || !strings.Contains(attempts[0].Error, "is_android") {
						t.Fatalf("why: %+v", attempts)
					}
					if check, err := ex.CheckDesiredState(t.Context(), tool, "debian", false); err != nil || !strings.Contains(check.Verification.Detail, "is_android") {
						t.Fatalf("check: %+v, %v", check, err)
					}
					tool.Methods = append(tool.Methods, &config.MethodCandidate{Kind: "go", Config: map[string]any{"pkg": "example.org/demo"}})
					if decision := ex.TargetDecision(tool, "debian"); decision.Err == nil || decision.Applies {
						t.Fatalf("fallback hid unknown: %+v", decision)
					}
				} else if err != nil || applies != (want == strings.Contains(raw, "true")) {
					t.Fatalf("guard %v: applies=%v, err=%v", want, applies, err)
				}
			}
		})
	}
}

// A candidate already excluded by capability must not block check on an
// undecidable is_android guard: install and why apply the capability gate
// before the guard (staticCandidateSelection), so check must fall through
// to the next candidate instead of reporting the guard as broken.
func TestCheckDesiredStateCapabilityExclusionBeatsAndroidGuard(t *testing.T) {
	wantAndroid := true
	tool := &config.Tool{
		Name:    "demo",
		Version: "1.2.3",
		Methods: []*config.MethodCandidate{
			{
				Kind:   "http",
				When:   &config.Condition{IsAndroid: &wantAndroid},
				Config: map[string]any{"url": "https://example.invalid/demo.tar.gz"},
			},
			{Kind: "cargo", Config: map[string]any{"pkg": "demo"}},
		},
	}
	cargo := &executorAdapterV2Double{
		testMockAdapter: testMockAdapter{kindValue: "cargo"},
		presence:        plan.PresencePresent,
		observed:        plan.ObservedIdentity{Package: "demo", Version: "1.2.3"},
		knownFields:     []plan.IdentityField{plan.FieldPackage, plan.FieldVersion},
	}
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(&testMockAdapter{kindValue: "http"}, cargo)(ex)
	WithDefaultMethodOrder([]string{"http", "cargo"})(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)

	checked, err := ex.CheckDesiredState(t.Context(), tool, "", true)
	if err != nil {
		t.Fatalf("CheckDesiredState error = %v", err)
	}
	if checked.Method != "cargo" || checked.Verification.State != plan.StateSatisfied {
		t.Fatalf("checked = %+v, want satisfied cargo fallback; the http candidate is capability-excluded (exact version without version_source) and its undecidable is_android guard must not block check", checked)
	}
}

// Install stops at the first candidate whose is_android guard is undecidable,
// so why must not select a later fallback — not even one whose desired state
// is already satisfied. Selecting it would also make the resolved graph
// activate that fallback's prerequisites for a tool install will abort.
func TestExplainToolBlocksFallbackAfterUndecidableAndroidGuard(t *testing.T) {
	for _, presence := range []plan.PresenceState{plan.PresencePresent, plan.PresenceAbsent} {
		t.Run(string(presence), func(t *testing.T) {
			wantAndroid := true
			tool := &config.Tool{
				Name: "demo",
				Methods: []*config.MethodCandidate{
					{
						Kind:   "github",
						When:   &config.Condition{IsAndroid: &wantAndroid},
						Config: map[string]any{"repo": "owner/repo", "asset": "demo.tar.gz"},
					},
					{Kind: "cargo", Config: map[string]any{"pkg": "demo"}},
				},
			}
			cargo := &executorAdapterV2Double{
				testMockAdapter: testMockAdapter{kindValue: "cargo"},
				presence:        presence,
				observed:        plan.ObservedIdentity{Package: "demo"},
				knownFields:     []plan.IdentityField{plan.FieldPackage},
			}
			ex := New()
			WithRunner(&run.FakeRunner{})(ex)
			WithAdapters(&testMockAdapter{kindValue: "github"}, cargo)(ex)
			WithDefaultMethodOrder([]string{"github", "cargo"})(ex)
			WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)

			attempts := ex.ExplainTool(t.Context(), tool, "")
			if len(attempts) != 2 {
				t.Fatalf("attempts = %+v, want both candidates diagnosed", attempts)
			}
			if attempts[0].Status != "failed" || attempts[0].ReasonCode != ReasonSpecializationFailed || !strings.Contains(attempts[0].Error, "is_android") {
				t.Fatalf("attempts[0] = %+v, want undecidable is_android terminal failure", attempts[0])
			}
			if attempts[1].Status != "failed" || attempts[1].ReasonCode != ReasonBlockedByTerminal || !strings.Contains(attempts[1].Error, "is_android") {
				t.Fatalf("attempts[1] = %+v, want blocked fallback, never already_installed/would_install", attempts[1])
			}
		})
	}
}
