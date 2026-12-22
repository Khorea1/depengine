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

// Housekeeping must not prompt for elevation or sync the native index for a
// fallback install can never reach: an unguarded native candidate (or an
// elevation-requiring source) after an undecidable is_android candidate is
// unreachable, because install aborts at the first candidate. Reachable
// native candidates — before the terminal one, or after a definite target
// exclusion — still justify housekeeping.
func TestHousekeepingIgnoresFallbackAfterUndecidableAndroidGuard(t *testing.T) {
	wantAndroid := true
	guarded := func() *config.MethodCandidate {
		return &config.MethodCandidate{
			Kind:   "github",
			When:   &config.Condition{IsAndroid: &wantAndroid},
			Config: map[string]any{"repo": "owner/repo", "asset": "demo.tar.gz"},
		}
	}
	nativeMethod := func() *config.MethodCandidate {
		return &config.MethodCandidate{Kind: "native", Config: map[string]any{"pkg": "demo"}}
	}
	cases := []struct {
		name    string
		order   []string
		methods []*config.MethodCandidate
		want    bool
	}{
		{"native after undecidable guard", []string{"github", "native"}, []*config.MethodCandidate{guarded(), nativeMethod()}, false},
		{"native before undecidable guard", []string{"native", "github"}, []*config.MethodCandidate{nativeMethod(), guarded()}, true},
		{"native after definite exclusion", []string{"github", "native"}, []*config.MethodCandidate{
			{Kind: "github", When: &config.Condition{OS: []string{"windows"}}, Config: map[string]any{"repo": "owner/repo", "asset": "demo.tar.gz"}},
			nativeMethod(),
		}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			schema := &config.Schema{
				Defaults: config.Defaults{MethodOrder: tc.order},
				Tools:    map[string]*config.Tool{"demo": {Name: "demo", Methods: tc.methods}},
			}
			ex := New()
			WithFacts(&platform.Facts{OS: "linux", DistroID: "debian", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
			WithDefaultMethodOrder(schema.Defaults.MethodOrder)(ex)
			rc := ex.newRunContext(t.Context(), schema, "debian")
			if got := ex.hasApplicableNativeMethod(rc); got != tc.want {
				t.Fatalf("hasApplicableNativeMethod = %v, want %v (index sync justification)", got, tc.want)
			}
			if got := ex.needsElevation(rc); got != tc.want {
				t.Fatalf("needsElevation = %v, want %v (elevation prompt justification)", got, tc.want)
			}
		})
	}

	// Same rule for the non-native elevation path: an apt-ppa source on a
	// candidate after the terminal one must not prompt either.
	schema := &config.Schema{
		Defaults: config.Defaults{MethodOrder: []string{"github", "cargo"}},
		Tools: map[string]*config.Tool{"demo": {Name: "demo", Methods: []*config.MethodCandidate{
			guarded(),
			{Kind: "cargo", Config: map[string]any{"pkg": "demo"}, Sources: []config.Source{{Kind: "apt-ppa", Name: "ppa:vendor/tools"}}},
		}}},
	}
	ex := New()
	WithFacts(&platform.Facts{OS: "linux", DistroID: "debian", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	WithDefaultMethodOrder(schema.Defaults.MethodOrder)(ex)
	if ex.needsElevation(ex.newRunContext(t.Context(), schema, "debian")) {
		t.Fatal("needsElevation = true for apt-ppa source on unreachable fallback after undecidable is_android guard")
	}
}

// Issue #207: the android clan itself depends on the missing fact. A guard
// combining distro_family=[android] with is_android=true is undecidable on a
// host with no distro identity, so selection must diagnose is_android instead
// of skipping to the fallback. A known incompatible clan is a definite
// exclusion and keeps the fallback.
func TestAndroidClanGuardSelection(t *testing.T) {
	wantAndroid := true
	tool := func() *config.Tool {
		return &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{
			{Kind: "github", When: &config.Condition{DistroFamily: []string{"android"}, IsAndroid: &wantAndroid},
				Config: map[string]any{"repo": "owner/repo", "asset": "demo.tar.gz"}},
			{Kind: "cargo", Config: map[string]any{"pkg": "demo"}},
		}}
	}
	cases := []struct {
		name       string
		raw        string
		distroID   string
		wantFirst  string // status of the guarded candidate
		wantErrSub string
		wantSecond string // kind selected after a definite skip; "" when blocked/selected first
	}{
		{"omitted", `{}`, "", "failed", "is_android", ""},
		{"null", `{"is_android":null}`, "", "failed", "is_android", ""},
		{"true", `{"is_android":true}`, "", "selected", "", ""},
		{"false", `{"is_android":false}`, "", "skip_when", "", "cargo"},
		{"known clan excludes", `{}`, "debian", "skip_when", "", "cargo"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &platform.Facts{OS: "linux", DistroID: tc.distroID, TargetArch: "x86_64", TargetFamily: "unix"}
			if err := json.Unmarshal([]byte(tc.raw), f); err != nil {
				t.Fatal(err)
			}
			ex := New()
			WithRunner(&run.FakeRunner{})(ex)
			WithAdapters(&testMockAdapter{kindValue: "github"}, &testMockAdapter{kindValue: "cargo"})(ex)
			WithDefaultMethodOrder([]string{"github", "cargo"})(ex)
			WithFacts(f)(ex)
			attempts := ex.ExplainTool(t.Context(), tool(), "")
			if len(attempts) == 0 || attempts[0].Kind != "github" {
				t.Fatalf("attempts = %+v, want guarded github first", attempts)
			}
			if tc.wantFirst == "selected" {
				if attempts[0].Status == "skip_when" || attempts[0].Status == "failed" {
					t.Fatalf("attempts[0] = %+v, want github selected", attempts[0])
				}
			} else if attempts[0].Status != tc.wantFirst {
				t.Fatalf("attempts[0] = %+v, want status %q", attempts[0], tc.wantFirst)
			}
			if tc.wantErrSub != "" && !strings.Contains(attempts[0].Error, tc.wantErrSub) {
				t.Fatalf("attempts[0].Error = %q, want mention of %q", attempts[0].Error, tc.wantErrSub)
			}
			if tc.wantSecond != "" {
				if len(attempts) < 2 || attempts[1].Kind != tc.wantSecond || attempts[1].Status == "failed" {
					t.Fatalf("attempts = %+v, want %s fallback selected", attempts, tc.wantSecond)
				}
			}
			if tc.wantFirst == "failed" {
				if len(attempts) < 2 || attempts[1].Status != "failed" || attempts[1].ReasonCode != ReasonBlockedByTerminal {
					t.Fatalf("attempts = %+v, want fallback blocked, never selected", attempts)
				}
				if decision := ex.TargetDecision(tool(), ""); decision.Err == nil || decision.Applies {
					t.Fatalf("fallback hid unknown: %+v", decision)
				}
			}
		})
	}
}
