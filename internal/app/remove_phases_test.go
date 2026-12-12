package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/ghrelease"
	"github.com/Khorea1/depengine/internal/httpdownload"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/source"
	"github.com/Khorea1/depengine/internal/state"
)

type recordingRemoveAdapter struct {
	run.Runner
	err       error
	presence  plan.PresenceState
	packageID string
	version   string
	called    bool
	gotTool   *config.Tool
	gotMethod *config.MethodCandidate
}

func (a *recordingRemoveAdapter) Kind() string { return "cargo" }

func (a *recordingRemoveAdapter) Available(context.Context, run.Runner) bool { return true }

func (a *recordingRemoveAdapter) Check(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return false
}

func (a *recordingRemoveAdapter) Install(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) error {
	return nil
}

func (a *recordingRemoveAdapter) Remove(_ context.Context, rn run.Runner, tool *config.Tool, method *config.MethodCandidate) error {
	a.called = true
	a.Runner = rn
	a.gotTool = tool
	a.gotMethod = method
	return a.err
}

func (a *recordingRemoveAdapter) CanRemove() bool { return true }

func (a *recordingRemoveAdapter) ResolvePlan(_ context.Context, _ run.Runner, _ *config.Tool, _ *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	resolved := intent.Clone()
	return &resolved, nil
}

func (a *recordingRemoveAdapter) Observe(_ context.Context, _ run.Runner, _ *config.Tool, method *config.MethodCandidate) (plan.Observation, error) {
	pkg, _ := method.Config["pkg"].(string)
	if a.packageID != "" {
		pkg = a.packageID
	}
	presence := a.presence
	if presence == "" {
		presence = plan.PresencePresent
	}
	observation := plan.Observation{Presence: presence, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}
	if a.version != "" {
		observation.Identity.Version = a.version
		observation.KnownFields = append(observation.KnownFields, plan.FieldVersion)
	}
	return observation, nil
}

type githubRemoveAdapter struct{ recordingRemoveAdapter }

func (*githubRemoveAdapter) Kind() string { return "github" }

func TestRemoveUsesRecordedGitHubArtifact(t *testing.T) {
	adapter := &githubRemoveAdapter{}
	st := &state.State{Tools: map[string]state.ToolState{
		"tool": {
			Method: "github-windows", MethodKind: "github", OwnerSchemaPath: "/project/schema.toml",
			Config: map[string]any{"repo": "example/tool", "asset": "tool.zip", "url": "https://example.test/releases/v1/tool.zip", "scope": "user", "entrypoints": map[string]any{"tool": "tool.exe"}},
		},
	}}
	sess := testRemoveSession(st, "tool")
	exec.WithAdapters(adapter)(sess.executor)
	if !sess.removeTrackedTool(context.Background(), "tool") || !adapter.called {
		t.Fatal("tracked GitHub artifact was not removed")
	}
	if adapter.gotMethod.Config["url"] != "https://example.test/releases/v1/tool.zip" {
		t.Fatalf("removal targeted %v", adapter.gotMethod.Config["url"])
	}
	if _, exists := st.Tools["tool"]; exists {
		t.Fatal("removed tool remains tracked")
	}
}

type rejectRemovalHTTP struct {
	t *testing.T
}

func (r rejectRemovalHTTP) RoundTrip(req *http.Request) (*http.Response, error) {
	r.t.Errorf("unexpected release HTTP request: %s", req.URL)
	return nil, errors.New("unexpected release HTTP request")
}

func TestRemoveRecordedGitHubArtifactWithRealAdapter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected artifact HTTP request: %s", r.URL)
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer server.Close()

	previous := ghrelease.Default
	resolver := ghrelease.NewResolver()
	resolver.SetHTTPClient(&http.Client{Transport: rejectRemovalHTTP{t: t}})
	ghrelease.Default = resolver
	t.Cleanup(func() { ghrelease.Default = previous })

	dir := t.TempDir()
	payload := []byte("installed executable")
	path := filepath.Join(dir, "tool")
	if err := os.WriteFile(path, payload, 0o700); err != nil {
		t.Fatal(err)
	}
	checksum := sha256.Sum256(payload)
	st := &state.State{Tools: map[string]state.ToolState{
		"tool": {
			Method: "github-release", MethodKind: "github", OwnerSchemaPath: "/project/schema.toml",
			Config: map[string]any{
				"repo": "example/tool", "asset": "tool-linux", "url": server.URL + "/tool-linux",
				"extract_to": dir, "checksum": fmt.Sprintf("sha256:%x", checksum),
			},
		},
	}}
	sess := testRemoveSession(st, "tool")
	exec.WithAdapters(httpdownload.NewGitHubAdapter())(sess.executor)
	if !sess.removeTrackedTool(context.Background(), "tool") {
		t.Fatal("tracked GitHub artifact was not removed")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("payload still exists or could not be inspected: %v", err)
	}
	if _, exists := st.Tools["tool"]; exists {
		t.Fatal("removed tool remains tracked")
	}
}

func TestVerifyRemovalTargetKeepsSchemaCandidateMetadata(t *testing.T) {
	adapter := &recordingRemoveAdapter{packageID: "state-pkg"}
	st := &state.State{Tools: map[string]state.ToolState{
		"tool": {Method: "cargo", MethodKind: "cargo", Config: map[string]any{"pkg": "state-pkg"}},
	}}
	sess := testRemoveSession(st, "tool")
	sess.schemaTools = map[string]*config.Tool{
		"tool": {
			Name: "tool",
			Methods: []*config.MethodCandidate{{
				Kind:      "cargo",
				Config:    map[string]any{"pkg": "schema-pkg"},
				SecretRef: &config.SecretReference{Provider: "env", Name: "PRIVATE_TOKEN"},
				Sources:   []config.Source{{Kind: "git", Name: "tap"}},
			}},
		},
	}
	exec.WithAdapters(adapter)(sess.executor)

	target, err := sess.verifyRemovalTarget(context.Background(), "tool", st.Tools["tool"])
	if err != nil {
		t.Fatalf("verifyRemovalTarget: %v", err)
	}
	if got := target.method.Config["pkg"]; got != "state-pkg" {
		t.Fatalf("removal config package = %v, want state value", got)
	}
	if target.method.SecretRef == nil || target.method.SecretRef.Name != "PRIVATE_TOKEN" {
		t.Fatalf("removal candidate lost the schema secret reference: %#v", target.method.SecretRef)
	}
	if len(target.method.Sources) != 1 || target.method.Sources[0].Name != "tap" {
		t.Fatalf("removal candidate lost schema sources: %#v", target.method.Sources)
	}
}

func TestRemoveAbsentTargetReleasesTrackingWithoutCallingRemover(t *testing.T) {
	adapter := &recordingRemoveAdapter{presence: plan.PresenceAbsent}
	st := &state.State{Tools: map[string]state.ToolState{
		"tool": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example/tool"}},
	}}
	sess := testRemoveSession(st, "tool")
	exec.WithAdapters(adapter)(sess.executor)

	if !sess.removeTrackedTool(context.Background(), "tool") {
		t.Fatal("removeTrackedTool returned false for proven-absent target")
	}
	if adapter.called {
		t.Fatal("Remove called for proven-absent target")
	}
	if _, exists := st.Tools["tool"]; exists {
		t.Fatal("tracking retained for proven-absent target")
	}
}

func TestRemoveRetainsReleasedPackageSource(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	identity, err := source.ResourceIdentity(config.Source{Kind: "brew-tap", Name: "vendor/tools"})
	if err != nil {
		t.Fatal(err)
	}
	adapter := &recordingRemoveAdapter{}
	st := &state.State{
		Tools: map[string]state.ToolState{
			"tool": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example/tool"}},
		},
		OwnedResources: []plan.OwnedResourceState{{Resource: identity, Ownership: plan.OwnershipDepengine, Dependents: []string{"tool"}}},
	}
	sess := testRemoveSession(st, "tool")
	exec.WithAdapters(adapter)(sess.executor)
	if !sess.removeTrackedTool(context.Background(), "tool") || !adapter.called {
		t.Fatal("tool removal failed")
	}
	if _, exists := st.Tools["tool"]; exists {
		t.Fatal("removed tool remains tracked")
	}
	if len(st.OwnedResources) != 1 || st.OwnedResources[0].Resource != identity || st.OwnedResources[0].RefCount() != 0 {
		t.Fatalf("source ownership = %#v, want retained zero-reference record", st.OwnedResources)
	}
}

func TestRemoveRefusesToolWithoutProvenance(t *testing.T) {
	for _, presence := range []plan.PresenceState{plan.PresencePresent, plan.PresenceAbsent} {
		for _, dry := range []bool{false, true} {
			t.Run(fmt.Sprintf("presence=%s/dry=%t", presence, dry), func(t *testing.T) {
				adapter := &recordingRemoveAdapter{presence: presence}
				st := &state.State{Tools: map[string]state.ToolState{
					"tool": {Method: "cargo", MethodKind: "cargo", Config: map[string]any{"pkg": "example/tool"}},
				}}
				sess := testRemoveSession(st, "tool")
				exec.WithAdapters(adapter)(sess.executor)
				var removed bool
				if dry {
					removed = sess.planDryRunRemoval("tool", st.Tools["tool"])
				} else {
					removed = sess.removeTrackedTool(context.Background(), "tool")
				}
				if removed || adapter.called {
					t.Fatal("unproven tool was approved for removal")
				}
				if _, exists := st.Tools["tool"]; !exists {
					t.Fatal("refusal discarded tracking")
				}
			})
		}
	}
}

func TestRemoveDriftedPhysicalIdentityNeverInvokesRemover(t *testing.T) {
	adapter := &recordingRemoveAdapter{presence: plan.PresencePresent, packageID: "another-package"}
	trackedConfig := map[string]any{"pkg": "example/tool"}
	st := &state.State{Tools: map[string]state.ToolState{
		"tool": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: trackedConfig},
	}}
	sess := testRemoveSession(st, "tool")
	exec.WithAdapters(adapter)(sess.executor)

	if sess.removeTrackedTool(context.Background(), "tool") {
		t.Fatal("removeTrackedTool succeeded with changed physical package identity")
	}
	if adapter.called {
		t.Fatal("Remove called for a different physical package")
	}
	if got := trackedConfig["pkg"]; got != "example/tool" {
		t.Fatalf("persisted config package mutated to %v", got)
	}
	if _, exists := st.Tools["tool"]; !exists {
		t.Fatal("tracking deleted despite changed physical package identity")
	}
}

func TestRemoveDriftedVersionPreservesTracking(t *testing.T) {
	adapter := &recordingRemoveAdapter{version: "1.0"}
	st := &state.State{Tools: map[string]state.ToolState{
		"tool": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example/tool", "version": "2.0"}},
	}}
	sess := testRemoveSession(st, "tool")
	exec.WithAdapters(adapter)(sess.executor)

	if sess.removeTrackedTool(context.Background(), "tool") {
		t.Fatal("removed a physical resource with a different observed version")
	}
	if adapter.called {
		t.Fatal("Remove called for a different installed version")
	}
	if _, tracked := st.Tools["tool"]; !tracked {
		t.Fatal("tracking deleted after version mismatch")
	}
	if sess.planDryRunRemoval("tool", st.Tools["tool"]) {
		t.Fatal("dry-run approved removal with version mismatch")
	}
}

func TestRemoveUnknownOrBrokenTargetPreservesTracking(t *testing.T) {
	for _, presence := range []plan.PresenceState{plan.PresenceUnknown, plan.PresenceBroken} {
		t.Run(string(presence), func(t *testing.T) {
			adapter := &recordingRemoveAdapter{presence: presence}
			st := &state.State{Tools: map[string]state.ToolState{
				"tool": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example/tool"}},
			}}
			sess := testRemoveSession(st, "tool")
			exec.WithAdapters(adapter)(sess.executor)

			if sess.removeTrackedTool(context.Background(), "tool") {
				t.Fatal("removeTrackedTool succeeded without a trustworthy observation")
			}
			if adapter.called {
				t.Fatal("Remove called without a trustworthy observation")
			}
			if _, exists := st.Tools["tool"]; !exists {
				t.Fatal("tracking was deleted despite an unverifiable target")
			}
		})
	}
}

func TestRemoveDryRunFailsForUnknownTargetWithoutMutation(t *testing.T) {
	adapter := &recordingRemoveAdapter{presence: plan.PresenceUnknown}
	st := &state.State{Tools: map[string]state.ToolState{
		"tool": {Method: "cargo", MethodKind: "cargo", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example/tool"}},
	}}
	sess := testRemoveSession(st, "tool")
	sess.dryRun = true
	exec.WithAdapters(adapter)(sess.executor)

	if sess.planDryRunRemoval("tool", st.Tools["tool"]) {
		t.Fatal("dry-run claimed a removal plan for an unknown target")
	}
	if adapter.called {
		t.Fatal("dry-run invoked Remove")
	}
	if _, exists := st.Tools["tool"]; !exists {
		t.Fatal("dry-run changed state")
	}
}

func (a *recordingRemoveAdapter) InstallResolved(context.Context, run.Runner, *config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan) error {
	return nil
}

func (a *recordingRemoveAdapter) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

func (a *recordingRemoveAdapter) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

var _ exec.AdapterV2 = (*recordingRemoveAdapter)(nil)

// requireExitCode unwraps an ExitError to its code, failing the test when
// err carries none. (Named to avoid colliding with undo_phases_test.go's
// non-fatal exitCodeOf helper in the same package.)
func requireExitCode(t *testing.T, err error) int {
	t.Helper()
	var ee *ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("expected ExitError, got %v", err)
	}
	return ee.Code
}

func testRemoveSession(st *state.State, requested ...string) *removeSession {
	req := make(map[string]bool)
	for _, name := range requested {
		req[name] = true
	}
	return &removeSession{
		ctx:              context.Background(),
		runner:           &run.FakeRunner{},
		executor:         exec.New(),
		state:            st,
		requestedRemoval: req,
		removedThisRun:   make(map[string]bool),
	}
}

func ownedPrerequisite(t *testing.T, helper string, dependents ...string) plan.OwnedResourceState {
	t.Helper()
	resource, err := plan.PrerequisiteResource(helper)
	if err != nil {
		t.Fatal(err)
	}
	return plan.OwnedResourceState{
		Resource:   resource,
		Ownership:  plan.OwnershipDepengine,
		Dependents: dependents,
	}
}

func TestValidateRemoveFlagsConflict(t *testing.T) {
	all, only := true, "tool"
	if err := validateRemoveFlags(&all, &only); requireExitCode(t, err) != 2 {
		t.Fatalf("expected exit 2, got %v", err)
	}
}

func TestValidateRemoveFlagsOK(t *testing.T) {
	no, yes, empty, one := false, true, "", "tool"
	for _, tc := range []struct {
		name string
		all  *bool
		only *string
	}{
		{"neither", &no, &empty},
		{"all", &yes, &empty},
		{"only", &no, &one},
	} {
		if err := validateRemoveFlags(tc.all, tc.only); err != nil {
			t.Errorf("%s: expected nil, got %v", tc.name, err)
		}
	}
}

func TestRemoveAllPreviewShowsScopedTargetsWithoutClaimingRemoval(t *testing.T) {
	schema := filepath.Join(t.TempDir(), "schema.toml")
	st := &state.State{Tools: map[string]state.ToolState{
		"z":      {Method: "cargo", OwnerSchemaPath: schema},
		"a":      {Method: "native", OwnerSchemaPath: schema, ObservedOnly: true},
		"legacy": {Method: "native"},
	}}
	all, only := true, ""
	targets := collectRemovalTargets(st, &all, &only, nil, schema)
	var out bytes.Buffer
	if err := renderRemoveAllTargets(&out, st, targets, true); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.Contains(text, fmt.Sprintf(`"a": method="native", provenance=externally observed, schema=%q; consequence=refused: externally observed; tracking remains`, schema)) ||
		!strings.Contains(text, fmt.Sprintf(`"z": method="cargo", provenance=recorded installation; ownership not yet verified, schema=%q; consequence=unknown until identity and presence are verified`, schema)) ||
		strings.Contains(text, `"legacy"`) || strings.Index(text, `"a"`) > strings.Index(text, `"z"`) ||
		!strings.Contains(text, "checks can refuse") || !strings.Contains(text, "state snapshot") {
		t.Fatalf("unexpected preview: %s", text)
	}
	out.Reset()
	if err := renderRemoveAllTargets(&out, st, collectRemovalTargets(st, &all, &only, nil, ""), false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"legacy": method="native", provenance=installation provenance unknown, schema=""; consequence=refused: no recorded installation provenance; tracking remains`) {
		t.Fatalf("missing legacy refusal: %s", out.String())
	}
}

type confirmPreviewReader struct {
	t      *testing.T
	stderr *bytes.Buffer
}

func (r confirmPreviewReader) Read(p []byte) (int, error) {
	if !strings.Contains(r.stderr.String(), `"probe": method="native", provenance=externally observed, schema=""; consequence=refused: externally observed; tracking remains`) {
		r.t.Error("target preview was not written before requesting consent")
	}
	return strings.NewReader("y\n").Read(p)
}

func TestConfirmRemoveAllJSONShowsTargetsBeforeConsent(t *testing.T) {
	st := &state.State{Tools: map[string]state.ToolState{
		"probe": {Method: "native", ObservedOnly: true},
	}}
	all, force := true, false
	var stderr bytes.Buffer
	proceed, err := confirmRemoveAllPreviewWith(&all, &force, true, true, confirmPreviewReader{t, &stderr}, &stderr, st, map[string]bool{"probe": true}, false)
	if err != nil || !proceed {
		t.Fatalf("confirmation: proceed=%v err=%v", proceed, err)
	}
	if got := stderr.String(); !strings.Contains(got, `"probe": method="native", provenance=externally observed`) || !strings.Contains(got, "checks can refuse") {
		t.Fatalf("JSON confirmation omitted target preview: %q", got)
	}
	stderr.Reset()
	force = true
	proceed, err = confirmRemoveAllPreviewWith(&all, &force, true, false, strings.NewReader(""), &stderr, st, map[string]bool{"probe": true}, false)
	if err != nil || !proceed || stderr.Len() != 0 {
		t.Fatalf("forced noninteractive JSON changed: proceed=%v err=%v stderr=%q", proceed, err, stderr.String())
	}
}

func TestConfirmRemoveAllAborts(t *testing.T) {
	all, force := true, false
	proceed, err := confirmRemoveAllWith(&all, &force, true, strings.NewReader("n\n"))
	if err != nil {
		t.Fatalf("abort should not return an error: %v", err)
	}
	if proceed {
		t.Fatal("abort should not proceed")
	}
}

func TestConfirmRemoveAllForceSkipsPrompt(t *testing.T) {
	all, force := true, true
	proceed, err := confirmRemoveAllWith(&all, &force, false, strings.NewReader(""))
	if err != nil || !proceed {
		t.Fatalf("force should proceed without prompting: proceed=%v err=%v", proceed, err)
	}
}

func TestCollectRemovalTargets(t *testing.T) {
	st := &state.State{Tools: map[string]state.ToolState{
		"a": {}, "b": {},
	}}
	all, no := true, false
	only, empty := "b", ""

	if got := collectRemovalTargets(st, &all, &empty, nil, ""); len(got) != 2 || !got["a"] || !got["b"] {
		t.Errorf("--all: got %v", got)
	}
	if got := collectRemovalTargets(st, &no, &only, []string{"a"}, ""); len(got) != 1 || !got["b"] {
		t.Errorf("--only: got %v", got)
	}
	if got := collectRemovalTargets(st, &no, &empty, []string{"a"}, ""); len(got) != 1 || !got["a"] {
		t.Errorf("args: got %v", got)
	}
	if got := collectRemovalTargets(st, &no, &empty, nil, ""); len(got) != 0 {
		t.Errorf("default: got %v", got)
	}
}

func TestResolveRemoverUnknownMethod(t *testing.T) {
	remover, _, removable := testRemoveSession(&state.State{}).resolveRemover("tool", state.ToolState{Method: "no-such-method", MethodKind: "no-such-method"})
	if removable || remover != nil {
		t.Errorf("expected manual-remove path, got removable=%v remover=%v", removable, remover)
	}
}

func TestResolveRemoverMethodFallback(t *testing.T) {
	// Empty MethodKind falls back to Method for explicitly constructed state.
	remover, kind, removable := testRemoveSession(&state.State{}).resolveRemover("tool", state.ToolState{Method: "go"})
	if !removable || remover == nil || kind != "go" {
		t.Errorf("expected removable go remover, got removable=%v kind=%q remover=%v", removable, kind, remover)
	}
}

func TestInvokeRemoverUsesInjectedRunnerAndPropagatesFailure(t *testing.T) {
	runner := &run.FakeRunner{}
	wantErr := errors.New("remove failed")
	adapter := &recordingRemoveAdapter{err: wantErr}
	sess := testRemoveSession(&state.State{})
	sess.runner = runner
	toolState := state.ToolState{Method: "cargo", Config: map[string]any{"pkg": "example/tool"}}
	exec.WithAdapters(adapter)(sess.executor)
	resolved := plan.New("tool", "cargo", true)
	resolved.Identity.Package = "example/tool"
	target := verifiedRemovalTarget{
		tool:         &config.Tool{Name: "tool"},
		method:       &config.MethodCandidate{Kind: "cargo", Config: toolState.Config},
		resolvedPlan: &resolved,
	}

	if sess.invokeRemover(context.Background(), "tool", toolState, target) {
		t.Fatal("failed adapter removal should return false")
	}
	if !adapter.called {
		t.Fatal("Remove was not called through the Remover interface")
	}
	if adapter.Runner != runner {
		t.Fatal("Remove received a different runner than the injected runner")
	}
	if adapter.gotTool == nil || adapter.gotTool.Name != "tool" {
		t.Fatalf("Remove received tool %#v, want tool name %q", adapter.gotTool, "tool")
	}
	if adapter.gotMethod == nil || adapter.gotMethod.Kind != "cargo" || adapter.gotMethod.Config["pkg"] != "example/tool" {
		t.Fatalf("Remove received method %#v", adapter.gotMethod)
	}
	if sess.removedThisRun["tool"] {
		t.Fatal("failed removal must not be marked successful")
	}
}

func TestPrerequisiteBlockers(t *testing.T) {
	newState := func() *state.State {
		return &state.State{
			Tools:          map[string]state.ToolState{"helper": {}, "owner": {}},
			OwnedResources: []plan.OwnedResourceState{ownedPrerequisite(t, "helper", "owner")},
		}
	}

	sess := testRemoveSession(newState(), "helper")
	blockers, err := sess.prerequisiteBlockers("helper")
	if err != nil {
		t.Fatal(err)
	}
	if len(blockers) != 1 || blockers[0] != "owner" {
		t.Errorf("expected [owner] blocker, got %v", blockers)
	}

	sess = testRemoveSession(newState(), "helper", "owner")
	blockers, err = sess.prerequisiteBlockers("helper")
	if err != nil {
		t.Fatal(err)
	}
	if len(blockers) != 0 {
		t.Errorf("expected no blockers when dependent is also scheduled, got %v", blockers)
	}

	sess = testRemoveSession(newState(), "helper")
	blockers, err = sess.prerequisiteBlockers("plain")
	if err != nil {
		t.Fatal(err)
	}
	if len(blockers) != 0 {
		t.Errorf("expected no blockers for non-helper tool, got %v", blockers)
	}
}

func TestFinalizeRemovedPrerequisiteNoop(t *testing.T) {
	st := &state.State{Tools: map[string]state.ToolState{"tool": {}}}
	sess := testRemoveSession(st, "tool")
	if err := sess.finalizeRemovedPrerequisite("tool"); err != nil {
		t.Errorf("expected nil for untracked prerequisite, got %v", err)
	}
}

func TestFindOwnedResourceMiss(t *testing.T) {
	sess := testRemoveSession(&state.State{})
	resource, err := plan.PrerequisiteResource("ghost")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := sess.findOwnedResource(resource); ok {
		t.Error("expected miss for untracked resource")
	}
}

func TestPlanDryRunRemovalManualMethod(t *testing.T) {
	st := &state.State{Tools: map[string]state.ToolState{
		"tool": {Method: "no-such-method", MethodKind: "no-such-method"},
	}}
	sess := testRemoveSession(st, "tool")
	sess.dryRun = true
	if sess.planDryRunRemoval("tool", st.Tools["tool"]) {
		t.Error("expected false for manual-remove-required tool")
	}
}

func TestPlanDryRunRemovalGoTool(t *testing.T) {
	// Dry-run planning never invokes the adapter: resolver lookup plus
	// ownership planning only, so no binary is spawned.
	st := &state.State{Tools: map[string]state.ToolState{
		"tool": {Method: "go", MethodKind: "go", OwnerSchemaPath: "/project/schema.toml", Config: map[string]any{"pkg": "example.com/tool"}},
	}}
	sess := testRemoveSession(st, "tool")
	sess.dryRun = true
	if !sess.planDryRunRemoval("tool", st.Tools["tool"]) {
		t.Error("expected true for removable tool with no owned resources")
	}
}

func TestRemoveSingleToolUntracked(t *testing.T) {
	sess := testRemoveSession(&state.State{Tools: map[string]state.ToolState{}}, "ghost")
	if sess.removeSingleTool("ghost") {
		t.Error("expected false for untracked tool")
	}
}

func TestRemoveSingleToolBlockedByDependent(t *testing.T) {
	st := &state.State{
		Tools:          map[string]state.ToolState{"helper": {}, "owner": {}},
		OwnedResources: []plan.OwnedResourceState{ownedPrerequisite(t, "helper", "owner")},
	}
	sess := testRemoveSession(st, "helper")
	if sess.removeSingleTool("helper") {
		t.Error("expected false when a live dependent blocks removal")
	}
	if _, ok := st.Tools["helper"]; !ok {
		t.Error("blocked tool must stay tracked")
	}
}

func TestPersistRemoveStateDryRunNilLock(t *testing.T) {
	if err := persistRemoveState(nil, true); err != nil {
		t.Errorf("expected nil for dry-run with nil lock, got %v", err)
	}
}
