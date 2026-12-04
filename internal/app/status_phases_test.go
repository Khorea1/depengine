package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

func TestReconcileStatusToolsUsesDesiredState(t *testing.T) {
	for _, tc := range []struct {
		name        string
		observation plan.Observation
		wantStatus  string
	}{
		{"satisfied", plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: "example.test/demo", Version: "v1.0.0"}, KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion}}, "installed"},
		{"absent", plan.Observation{Presence: plan.PresenceAbsent}, "missing"},
		{"drifted", plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: "example.test/demo", Version: "v0.9.0"}, KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion}}, "outdated"},
		{"unknown", plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: "example.test/demo"}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, "unknown"},
		{"broken", plan.Observation{Presence: plan.PresenceBroken, Detail: "invalid probe"}, "broken"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			adapter := &phaseTestAdapter{available: true, observation: &tc.observation}
			tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "example.test/demo", "version": "v1.0.0"}}}}
			ex := exec.New()
			exec.WithAdapters(adapter)(ex)
			exec.WithRunner(&run.FakeRunner{})(ex)
			installed := map[string]state.ToolState{"demo": {Method: "go", MethodKind: "go", Version: "v0.4.0", Config: map[string]any{"pkg": "example.test/demo", "version": "v1.0.0"}, DefinitionHash: state.DefinitionHash(tool), DesiredStateHash: state.DesiredStateHash(tool)}}
			rows := []toolStatus{{Name: "demo", Status: "outdated"}}
			got := reconcileStatusTools(context.Background(), rows, installed, &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}, nil, ex, "unknown")
			if got[0].Status != tc.wantStatus {
				t.Fatalf("status = %q, want %q (verification=%+v)", got[0].Status, tc.wantStatus, got[0].Verification)
			}
			if got[0].Verification == nil {
				t.Fatal("status row has no verification result")
			}
		})
	}
}

func TestReconcileStatusToolsSelectsNativeTrackedMethodOnFirstCall(t *testing.T) {
	native := &config.MethodCandidate{Kind: "native", Config: map[string]any{
		"pkg":           "demo",
		"pkg_overrides": map[string]any{"apt": "demo-debian"},
	}}
	tool := &config.Tool{
		Name:       "demo",
		MethodOnly: []string{"apt"},
		Methods: []*config.MethodCandidate{
			native,
			{Kind: "go", Config: map[string]any{"pkg": "example.test/demo"}},
		},
	}
	observation := plan.Observation{
		Presence:    plan.PresencePresent,
		Identity:    plan.ObservedIdentity{Package: "demo-debian"},
		KnownFields: []plan.IdentityField{plan.FieldPackage},
	}
	adapter := &statusNativeAdapter{phaseTestAdapter: &phaseTestAdapter{available: true, observation: &observation}}
	ex := exec.New()
	exec.WithDefaultMethodOrder([]string{"apt", "go"})(ex)
	exec.WithAdapters(adapter)(ex)
	exec.WithRunner(&run.FakeRunner{})(ex)
	installed := map[string]state.ToolState{"demo": {Method: "native", MethodKind: "native", Config: native.Config}}
	rows := []toolStatus{{Name: "demo", Status: "installed"}}

	got := reconcileStatusTools(context.Background(), rows, installed, &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}, nil, ex, "debian")
	if got[0].Status != "installed" {
		t.Fatalf("status = %q, want installed (verification=%+v)", got[0].Status, got[0].Verification)
	}
	if got[0].Verification == nil || got[0].Verification.State != plan.StateSatisfied {
		t.Fatalf("verification = %+v, want satisfied native package identity", got[0].Verification)
	}
}

type statusNativeAdapter struct {
	*phaseTestAdapter
}

func (*statusNativeAdapter) Kind() string { return "native" }

func TestReconcileStatusToolsAppliesExactLockPinToDesiredState(t *testing.T) {
	observation := plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: "example.test/demo", Version: "v1.0.0"}, KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion}}
	adapter := &phaseTestAdapter{available: true, observation: &observation}
	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "example.test/demo"}}}}
	ex := exec.New()
	exec.WithAdapters(adapter)(ex)
	exec.WithRunner(&run.FakeRunner{})(ex)
	installed := map[string]state.ToolState{"demo": {Method: "go", MethodKind: "go", Version: "v1.0.0", Config: map[string]any{"pkg": "example.test/demo"}, DefinitionHash: state.DefinitionHash(tool), DesiredStateHash: state.DesiredStateHash(tool)}}
	rows := []toolStatus{{Name: "demo", Status: "installed"}}
	lk := &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{"demo/go/0": {Latest: "v1.1.0"}}}
	got := reconcileStatusTools(context.Background(), rows, installed, &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}, lk, ex, "unknown")
	if got[0].Status != "outdated" {
		t.Fatalf("status = %q, want outdated (verification=%+v)", got[0].Status, got[0].Verification)
	}
	if got[0].Verification == nil || got[0].Verification.State != plan.StateDrifted || len(got[0].Verification.Drift) != 1 || got[0].Verification.Drift[0].Field != plan.FieldVersion {
		t.Fatalf("verification = %+v, want drift against lock-pinned version", got[0].Verification)
	}
}

func TestReconcileStatusToolsUsesV2ProjectionInsteadOfLegacyPin(t *testing.T) {
	for _, tc := range []struct {
		name              string
		projectionVersion string
		legacyPinVersion  string
		wantStatus        string
		wantState         plan.VerificationState
		wantDriftVersion  string
	}{
		{name: "stale legacy pin", projectionVersion: "v1.0.0", legacyPinVersion: "v0.9.0", wantStatus: "installed", wantState: plan.StateSatisfied},
		{name: "stale projection", projectionVersion: "v0.9.0", legacyPinVersion: "v1.0.0", wantStatus: "outdated", wantState: plan.StateDrifted, wantDriftVersion: "v0.9.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observation := plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: "example.test/demo", Version: "v1.0.0"}, KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion}}
			adapter := &phaseTestAdapter{available: true, observation: &observation}
			tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "example.test/demo"}}}}
			resolved, err := exec.CandidatePlanIntent(tool, tool.Methods[0])
			if err != nil {
				t.Fatal(err)
			}
			resolved.Identity.Version = tc.projectionVersion
			document, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{*resolved})
			if err != nil {
				t.Fatal(err)
			}
			lk := &lock.Lock{Version: lock.CurrentVersion, Tools: map[string]lock.ToolPin{"demo/go/0": {Latest: tc.legacyPinVersion}}}
			if err := lk.SetProjection(document); err != nil {
				t.Fatal(err)
			}
			ex := exec.New()
			exec.WithAdapters(adapter)(ex)
			exec.WithRunner(&run.FakeRunner{})(ex)
			exec.WithLockDocument(document)(ex)
			installed := map[string]state.ToolState{"demo": {Method: "go", MethodKind: "go", Version: "v1.0.0", Config: map[string]any{"pkg": "example.test/demo"}, DefinitionHash: state.DefinitionHash(tool), DesiredStateHash: state.DesiredStateHash(tool)}}
			rows := []toolStatus{{Name: "demo", Status: "installed"}}

			got := reconcileStatusTools(context.Background(), rows, installed, &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}, lk, ex, "unknown")
			if got[0].Status != tc.wantStatus {
				t.Fatalf("status = %q, want %q (verification=%+v)", got[0].Status, tc.wantStatus, got[0].Verification)
			}
			if got[0].Verification == nil || got[0].Verification.State != tc.wantState {
				t.Fatalf("verification = %+v, want state %q", got[0].Verification, tc.wantState)
			}
			if tc.wantDriftVersion != "" {
				wantDrift := plan.IdentityDrift{Field: plan.FieldVersion, Desired: tc.wantDriftVersion, Observed: "v1.0.0"}
				if len(got[0].Verification.Drift) != 1 || got[0].Verification.Drift[0] != wantDrift {
					t.Fatalf("verification drift = %+v, want %+v", got[0].Verification.Drift, wantDrift)
				}
			}
		})
	}
}

func TestReconcileStatusDelegatedEntryChecksPresenceNotVersion(t *testing.T) {
	observation := plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: "example.test/demo", Version: "v9.0.0"}, KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion}}
	tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "go", Config: map[string]any{"pkg": "example.test/demo"}}}}
	desired, err := exec.CandidatePlanIntent(tool, tool.Methods[0])
	if err != nil {
		t.Fatal(err)
	}
	desired.LockDelegated = true
	document, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{*desired})
	if err != nil {
		t.Fatal(err)
	}
	lk, err := lock.NewUniversal(document, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ex := exec.New()
	exec.WithAdapters(&phaseTestAdapter{available: true, observation: &observation, version: "v1.0.0"})(ex)
	exec.WithRunner(&run.FakeRunner{})(ex)
	exec.WithLockDocument(document)(ex)
	installed := map[string]state.ToolState{"demo": {Method: "go", MethodKind: "go", Config: map[string]any{"pkg": "example.test/demo"}, DefinitionHash: state.DefinitionHash(tool), DesiredStateHash: state.DesiredStateHash(tool)}}
	rows := []toolStatus{{Name: "demo", Status: "installed"}}
	got := reconcileStatusTools(context.Background(), rows, installed, &config.Schema{Tools: map[string]*config.Tool{"demo": tool}}, lk, ex, "unknown")
	if got[0].Status != "installed" || got[0].Verification == nil || got[0].Verification.State != plan.StateSatisfied {
		t.Fatalf("status = %+v, want presence satisfied without a version pin", got[0])
	}
}

func TestResolveStatusSchemaPath_FlagOverride(t *testing.T) {
	st := &state.State{SchemaPath: "state.toml"}
	flag := "flag.toml"
	path, stop := resolveStatusSchemaPath(st, &flag)
	if stop || path != "flag.toml" {
		t.Fatalf("path = %q stop = %v, want %q false", path, stop, "flag.toml")
	}
}

func TestResolveStatusSchemaPath_StatePath(t *testing.T) {
	st := &state.State{SchemaPath: "state.toml"}
	flag := ""
	path, stop := resolveStatusSchemaPath(st, &flag)
	if stop || path != "state.toml" {
		t.Fatalf("path = %q stop = %v, want %q false", path, stop, "state.toml")
	}
}

func TestResolveStatusSchemaPath_EmptyStops(t *testing.T) {
	st := &state.State{}
	flag := ""
	path, stop := resolveStatusSchemaPath(st, &flag)
	if !stop || path != "" {
		t.Fatalf("path = %q stop = %v, want %q true", path, stop, "")
	}
}

func TestResolveStatusSchemaPath_EmptyPathWithToolsContinues(t *testing.T) {
	st := &state.State{Tools: map[string]state.ToolState{"a": {}}}
	flag := ""
	path, stop := resolveStatusSchemaPath(st, &flag)
	if stop || path != "" {
		t.Fatalf("path = %q stop = %v, want %q false", path, stop, "")
	}
}

func TestStatusToolOutdated_DefinitionDrift(t *testing.T) {
	tool := &config.Tool{Name: "foo"}
	ts := state.ToolState{DefinitionHash: "legacy-full-hash", DesiredStateHash: "stale-hash"}
	if !statusToolOutdated(ts, tool, nil, "foo") {
		t.Fatal("statusToolOutdated = false, want true for definition drift")
	}
}

func TestStatusToolOutdated_Fresh(t *testing.T) {
	tool := &config.Tool{Name: "foo"}
	ts := state.ToolState{DefinitionHash: state.DefinitionHash(tool), DesiredStateHash: state.DesiredStateHash(tool)}
	if statusToolOutdated(ts, tool, nil, "foo") {
		t.Fatal("statusToolOutdated = true, want false for fresh install")
	}
}

func TestStatusToolOutdated_VersionDrift(t *testing.T) {
	candidate := &config.MethodCandidate{Kind: "go"}
	tool := &config.Tool{Name: "foo", Methods: []*config.MethodCandidate{candidate}}
	ts := state.ToolState{
		Method:         "go",
		Version:        "1.0.0",
		DefinitionHash: state.DefinitionHash(tool), DesiredStateHash: state.DesiredStateHash(tool),
	}
	lk := &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{"foo/go/0": {Latest: "2.0.0"}}}
	if !statusToolOutdated(ts, tool, lk, "foo") {
		t.Fatal("statusToolOutdated = false, want true for version drift")
	}
}

func TestStatusToolOutdated_VersionMatchesPin(t *testing.T) {
	candidate := &config.MethodCandidate{Kind: "go"}
	tool := &config.Tool{Name: "foo", Methods: []*config.MethodCandidate{candidate}}
	ts := state.ToolState{
		Method:         "go",
		Version:        "2.0.0",
		DefinitionHash: state.DefinitionHash(tool), DesiredStateHash: state.DesiredStateHash(tool),
	}
	lk := &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{"foo/go/0": {Latest: "2.0.0"}}}
	if statusToolOutdated(ts, tool, lk, "foo") {
		t.Fatal("statusToolOutdated = true, want false when version matches pin")
	}
}

func statusTestSchema(tools ...string) *config.Schema {
	s := &config.Schema{Tools: map[string]*config.Tool{}}
	for _, name := range tools {
		s.Tools[name] = &config.Tool{Name: name}
	}
	return s
}

func statusOf(tools []toolStatus, name string) (toolStatus, bool) {
	for _, ts := range tools {
		if ts.Name == name {
			return ts, true
		}
	}
	return toolStatus{}, false
}

func TestClassifyStatusTools_AllStatuses(t *testing.T) {
	a := &config.Tool{Name: "a"}
	s := statusTestSchema("a", "c")
	installed := map[string]state.ToolState{
		"a": {Method: "native", DefinitionHash: state.DefinitionHash(a), DesiredStateHash: state.DesiredStateHash(a)},
		"b": {Method: "cargo"},
	}
	got := classifyStatusTools(installed, s, nil, false)
	if ts, ok := statusOf(got, "a"); !ok || ts.Status != "installed" {
		t.Errorf("a = %+v, want installed", ts)
	}
	if ts, ok := statusOf(got, "b"); !ok || ts.Status != "orphaned" {
		t.Errorf("b = %+v, want orphaned", ts)
	}
	if ts, ok := statusOf(got, "c"); !ok || ts.Status != "missing" {
		t.Errorf("c = %+v, want missing", ts)
	}
	if len(got) != 3 {
		t.Errorf("len = %d, want 3", len(got))
	}
}

func TestStatusHumanSeparatesProvenanceAndCountsObserved(t *testing.T) {
	s := statusTestSchema("managed", "external", "legacy", "missing")
	rows := classifyStatusTools(map[string]state.ToolState{
		"managed":  {Method: "native", OwnerSchemaPath: "/project/schema.toml"},
		"external": {Method: "native", ObservedOnly: true},
		"legacy":   {Method: "native"},
	}, s, nil, false)
	out := captureStderr(t, func() {
		if err := renderStatusTable(rows, false); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{"Provenance", "1 observed", "not tracked"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q: %s", want, out)
		}
	}
	for name, want := range map[string]string{"managed": "recorded", "external": "external", "legacy": "unknown", "missing": "not tracked"} {
		found := false
		for _, line := range strings.Split(out, "\n") {
			if strings.Contains(line, name) && strings.Contains(line, want) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s missing provenance %s: %s", name, want, out)
		}
	}
	data, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "provenance") {
		t.Fatalf("human-only provenance changed JSON: %s", data)
	}
}

func TestClassifyStatusTools_OrphansOnly(t *testing.T) {
	s := statusTestSchema("a")
	installed := map[string]state.ToolState{
		"a": {Method: "native"},
		"b": {Method: "cargo"},
	}
	got := classifyStatusTools(installed, s, nil, true)
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
	if got[0].Name != "b" || got[0].Status != "orphaned" {
		t.Fatalf("got = %+v, want orphaned b", got[0])
	}
}

func TestClassifyStatusTools_NilSchema(t *testing.T) {
	installed := map[string]state.ToolState{
		"a": {Method: "native"},
	}
	got := classifyStatusTools(installed, nil, nil, false)
	if len(got) != 1 || got[0].Status != "installed" {
		t.Fatalf("got = %+v, want single installed tool", got)
	}
}

func TestClassifyStatusTools_Outdated(t *testing.T) {
	s := statusTestSchema("a")
	installed := map[string]state.ToolState{
		"a": {Method: "native", DefinitionHash: "legacy", DesiredStateHash: "stale"},
	}
	got := classifyStatusTools(installed, s, nil, false)
	ts, ok := statusOf(got, "a")
	if !ok || ts.Status != "outdated" {
		t.Fatalf("a = %+v, want outdated", ts)
	}
}

func TestStatusRank_Order(t *testing.T) {
	order := []string{"outdated", "missing", "orphaned", "installed"}
	for i := 1; i < len(order); i++ {
		if statusRank(order[i-1]) >= statusRank(order[i]) {
			t.Fatalf("rank(%q) = %d, rank(%q) = %d: want strictly increasing",
				order[i-1], statusRank(order[i-1]), order[i], statusRank(order[i]))
		}
	}
	if statusRank("bogus") != statusRank("installed") {
		t.Fatalf("rank(bogus) = %d, want %d", statusRank("bogus"), statusRank("installed"))
	}
}

func TestSortStatusTools_RankThenName(t *testing.T) {
	tools := []toolStatus{
		{Name: "b", Status: "installed"},
		{Name: "a", Status: "missing"},
		{Name: "c", Status: "installed"},
		{Name: "d", Status: "outdated"},
	}
	sortStatusTools(tools)
	want := []string{"d", "a", "b", "c"}
	for i, name := range want {
		if tools[i].Name != name {
			t.Fatalf("position %d = %q, want %q (full: %+v)", i, tools[i].Name, name, tools)
		}
	}
}

func TestRenderStatusTable_Empty(t *testing.T) {
	if err := renderStatusTable(nil, false); err != nil {
		t.Fatalf("renderStatusTable(nil, false) = %v, want nil", err)
	}
	if err := renderStatusTable(nil, true); err != nil {
		t.Fatalf("renderStatusTable(nil, true) = %v, want nil", err)
	}
}

func TestStatusToolOutdated_IgnoresLifecycleHookChanges(t *testing.T) {
	installed := &config.Tool{Name: "foo", Methods: []*config.MethodCandidate{{Kind: "native", Config: map[string]any{"pkg": "foo"}}}}
	current := &config.Tool{
		Name:        "foo",
		PreInstall:  []config.Hook{{Run: []string{"echo", "new-pre"}}},
		PostInstall: []config.Hook{{Run: []string{"echo", "new-post"}}},
		Methods: []*config.MethodCandidate{{
			Kind:        "native",
			Config:      map[string]any{"pkg": "foo"},
			PreInstall:  []config.Hook{{Run: []string{"echo", "candidate-pre"}}},
			PostInstall: []config.Hook{{Run: []string{"echo", "candidate-post"}}},
		}},
	}
	ts := state.ToolState{
		DefinitionHash:   state.DefinitionHash(installed),
		DesiredStateHash: state.DesiredStateHash(installed),
	}
	if statusToolOutdated(ts, current, nil, "foo") {
		t.Fatal("status must not become outdated solely because one-shot hooks changed")
	}
}

func TestStatusToolOutdated_LegacyFullHashIsNotHealthEvidence(t *testing.T) {
	tool := &config.Tool{Name: "foo", PreInstall: []config.Hook{{Run: []string{"echo", "pre"}}}}
	ts := state.ToolState{DefinitionHash: "stale-hook-sensitive-hash"}
	if statusToolOutdated(ts, tool, nil, "foo") {
		t.Fatal("legacy hook-sensitive DefinitionHash must not drive current health")
	}
}
