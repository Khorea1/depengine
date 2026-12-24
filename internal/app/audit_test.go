package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/state"
)

// auditFixture writes a schema with one static-checksum HTTP tool so the
// lockfile checks stay offline and deterministic.
func auditFixture(t *testing.T, checksum string) (schemaPath string, env func()) {
	t.Helper()
	dir := t.TempDir()
	stateHome := t.TempDir()
	schemaPath = filepath.Join(dir, "schema.toml")
	body := "schema_version = 1\n\n[tools.demo.http]\nurl = \"https://example.com/demo\"\nchecksum = \"sha256:" + checksum + "\"\n"
	if err := os.WriteFile(schemaPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", stateHome)
	t.Setenv("HOME", t.TempDir())
	return schemaPath, func() {}
}

func runAuditForTest(t *testing.T, schemaPath string, format string, strict bool) (auditReport, error) {
	t.Helper()
	manifest, noManifest := "", true
	var report auditReport
	var runErr error
	out := captureStdout(t, func() {
		runErr = runAudit(context.Background(), auditOptions{schema: &schemaPath, manifest: &manifest, noManifest: &noManifest, format: &format, strict: &strict, catalog: nil})
	})
	if out == "" {
		return report, runErr
	}
	envelope := decodeEnvelope(t, out)
	if envelope.Command != "audit" {
		t.Fatalf("envelope command = %q, want audit", envelope.Command)
	}
	if err := json.Unmarshal(envelope.Data, &report); err != nil {
		t.Fatalf("decode audit data: %v\n%s", err, out)
	}
	return report, runErr
}

func findAuditFinding(report auditReport, code string) *auditFinding {
	for i := range report.Findings {
		if report.Findings[i].Code == code {
			return &report.Findings[i]
		}
	}
	return nil
}

func TestAuditReportsMissingLockAndToolWithoutFailing(t *testing.T) {
	schemaPath, _ := auditFixture(t, strings.Repeat("a", 64))

	report, err := runAuditForTest(t, schemaPath, "json", false)
	if err != nil {
		t.Fatalf("audit without --strict should exit 0, got %v", err)
	}
	if findAuditFinding(report, "W_LOCK_MISSING") == nil {
		t.Fatalf("findings missing W_LOCK_MISSING: %+v", report.Findings)
	}
	missing := findAuditFinding(report, "W_TOOL_MISSING")
	if missing == nil || missing.Tool != "demo" {
		t.Fatalf("findings missing W_TOOL_MISSING for demo: %+v", report.Findings)
	}
	if !strings.Contains(missing.Remediation, "why demo") {
		t.Errorf("remediation = %q, want a host inspection before installing", missing.Remediation)
	}
	if !strings.Contains(missing.Remediation, "install --only demo") {
		t.Errorf("remediation = %q, want an install command", missing.Remediation)
	}
	if report.Summary.Errors != 0 || report.Summary.Warnings != 2 {
		t.Errorf("summary = %+v, want 0 errors and 2 warnings", report.Summary)
	}
}

func TestAuditStrictFailsOnWarnings(t *testing.T) {
	schemaPath, _ := auditFixture(t, strings.Repeat("a", 64))

	_, err := runAuditForTest(t, schemaPath, "json", true)
	if code := requireExitCode(t, err); code != 1 {
		t.Fatalf("audit --strict exit = %d, want 1", code)
	}
}

func TestAuditInvalidSchemaExitsTwo(t *testing.T) {
	schemaPath, _ := auditFixture(t, strings.Repeat("a", 64))
	if err := os.WriteFile(schemaPath, []byte("invalid = [toml\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := runAuditForTest(t, schemaPath, "json", false)
	if code := requireExitCode(t, err); code != 2 {
		t.Fatalf("audit invalid schema exit = %d, want 2", code)
	}
	finding := findAuditFinding(report, "E_SCHEMA_INVALID")
	if finding == nil || finding.Severity != "error" {
		t.Fatalf("findings missing E_SCHEMA_INVALID error: %+v", report.Findings)
	}
}

func TestAuditFlagsStaleLockAfterMethodChange(t *testing.T) {
	schemaPath, _ := auditFixture(t, strings.Repeat("a", 64))
	runTestUpdate(t, schemaPath, "")

	clean, err := runAuditForTest(t, schemaPath, "json", false)
	if err != nil {
		t.Fatalf("audit after update: %v", err)
	}
	if clean.Summary.Errors != 0 {
		t.Fatalf("fresh lock should have no errors, got %+v", clean.Findings)
	}
	if clean.LockVersion == 0 {
		t.Fatal("audit did not report a lock version")
	}

	// Adding a method changes the tool's method identity, so the frozen lock
	// must be reported as stale until update rewrites it.
	body := "schema_version = 1\n\n[tools.demo.http]\nurl = \"https://example.com/demo\"\nchecksum = \"sha256:" + strings.Repeat("a", 64) + "\"\n\n[tools.demo.native]\npkg = \"demo\"\n"
	if err := os.WriteFile(schemaPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	stale, err := runAuditForTest(t, schemaPath, "json", false)
	if code := requireExitCode(t, err); code != 1 {
		t.Fatalf("audit stale lock exit = %d, want 1", code)
	}
	if findAuditFinding(stale, "E_LOCK_STALE") == nil {
		t.Fatalf("findings missing E_LOCK_STALE: %+v", stale.Findings)
	}
}

func TestAuditReportsOrphanPrerequisiteOwnership(t *testing.T) {
	schemaPath, _ := auditFixture(t, strings.Repeat("a", 64))
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version:        state.CurrentVersion,
		Tools:          map[string]state.ToolState{},
		OwnedResources: []plan.OwnedResourceState{{Resource: resource, Ownership: plan.OwnershipDepengine}},
	})

	report, err := runAuditForTest(t, schemaPath, "json", false)
	if err != nil {
		t.Fatalf("audit orphan prerequisite should not fail without --strict: %v", err)
	}
	finding := findAuditFinding(report, "I_ORPHAN_PREREQUISITE")
	if finding == nil || finding.Tool != "helper" || finding.Severity != "info" {
		t.Fatalf("findings missing I_ORPHAN_PREREQUISITE for helper: %+v", report.Findings)
	}
	if !strings.Contains(finding.Remediation, "forget helper") {
		t.Fatalf("remediation = %q, want the forget command", finding.Remediation)
	}
}

func TestAuditReportsUntrackedOwnershipDependent(t *testing.T) {
	schemaPath, _ := auditFixture(t, strings.Repeat("a", 64))
	stateHome := t.TempDir()
	t.Setenv("XDG_STATE_HOME", stateHome)
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools:   map[string]state.ToolState{},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"ghost"},
		}},
	})

	report, err := runAuditForTest(t, schemaPath, "json", false)
	if err != nil {
		t.Fatalf("audit untracked dependent should not fail without --strict: %v", err)
	}
	finding := findAuditFinding(report, "W_OWNERSHIP_UNTRACKED_DEPENDENT")
	if finding == nil || finding.Tool != "ghost" || finding.Severity != "warning" {
		t.Fatalf("findings missing W_OWNERSHIP_UNTRACKED_DEPENDENT for ghost: %+v", report.Findings)
	}
	if !strings.Contains(finding.Remediation, "forget ghost") {
		t.Fatalf("remediation = %q, want the forget command", finding.Remediation)
	}
}

func TestAuditUnreadableLockIsAnError(t *testing.T) {
	schemaPath, _ := auditFixture(t, strings.Repeat("a", 64))
	if err := os.WriteFile(filepath.Join(filepath.Dir(schemaPath), "depengine.lock"), []byte("not = [toml\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	report, err := runAuditForTest(t, schemaPath, "json", false)
	if code := requireExitCode(t, err); code != 1 {
		t.Fatalf("audit unreadable lock exit = %d, want 1", code)
	}
	if findAuditFinding(report, "E_LOCK_UNREADABLE") == nil {
		t.Fatalf("findings missing E_LOCK_UNREADABLE: %+v", report.Findings)
	}
}

func TestAuditFlagsRecordsOwnedByAnotherSchema(t *testing.T) {
	schemaPath, _ := auditFixture(t, strings.Repeat("b", 64))
	foreign := state.CanonicalSchemaPath(filepath.Join(t.TempDir(), "other", "schema.toml"))
	if err := state.SaveLocked(&state.State{Version: state.CurrentVersion, Tools: map[string]state.ToolState{
		"demo": {Method: "http", MethodKind: "http", OwnerSchemaPath: foreign, Config: map[string]any{"url": "https://example.com/demo"}},
	}}); err != nil {
		t.Fatal(err)
	}

	report, err := runAuditForTest(t, schemaPath, "json", false)
	if err != nil {
		t.Fatalf("audit should report, not fail: %v", err)
	}
	finding := findAuditFinding(report, "W_OWNERSHIP_FOREIGN_SCHEMA")
	if finding == nil || finding.Tool != "demo" {
		t.Fatalf("findings missing foreign-schema warning: %+v", report.Findings)
	}
	if !strings.Contains(finding.Message, foreign) {
		t.Fatalf("finding does not name the foreign schema: %+v", finding)
	}
}

// Install, upgrade and repair remediation all pass through the same guard; a
// tracked tool can be outdated or broken while an unresolved attempt exists.
func TestAuditTransitionRemediationRespectsUnresolvedAttempt(t *testing.T) {
	attempts := map[string]state.InstallAttempt{
		"demo": {Method: "http", MethodKind: "http", StartedAt: "2026-11-26T00:00:00Z"},
	}
	for _, blocked := range []bool{true, false} {
		pending := map[string]state.InstallAttempt{}
		if blocked {
			pending = attempts
		}
		for _, action := range []string{"install --only demo", "upgrade --only demo"} {
			defaultRemediation := "run 'depengine " + action + "'"
			got := auditTransitionRemediation(defaultRemediation, exec.PendingRecoveries(&state.State{InstallAttempts: pending}))
			if blocked {
				if strings.Contains(got, action) {
					t.Errorf("remediation = %q must not recommend %q while an attempt is unresolved", got, action)
				}
				if !strings.Contains(got, "forget demo") {
					t.Errorf("remediation = %q does not name the release command", got)
				}
				continue
			}
			if got != defaultRemediation {
				t.Errorf("remediation = %q, want the unchanged default %q", got, defaultRemediation)
			}
		}
	}
	other := auditTransitionRemediation("default", exec.PendingRecoveries(&state.State{InstallAttempts: attempts}))
	if !strings.Contains(other, "forget demo") {
		t.Errorf("an unrelated tool must acknowledge the state-root-wide fence: %q", other)
	}
}

func TestAuditReportsUnresolvedInstallAttempt(t *testing.T) {
	schemaPath, _ := auditFixture(t, strings.Repeat("c", 64))
	if err := state.SaveLocked(&state.State{
		Version: state.CurrentVersion,
		InstallAttempts: map[string]state.InstallAttempt{
			"demo": {Method: "http", MethodKind: "http", StartedAt: "2026-11-23T00:00:00Z"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	report, err := runAuditForTest(t, schemaPath, "json", false)
	if code := requireExitCode(t, err); code != 1 {
		t.Fatalf("audit with an unresolved attempt exit = %d, want 1", code)
	}
	finding := findAuditFinding(report, "E_INSTALL_ATTEMPT_UNRESOLVED")
	if finding == nil || finding.Tool != "demo" || finding.Severity != "error" {
		t.Fatalf("findings missing unresolved install attempt: %+v", report.Findings)
	}
	if !strings.Contains(finding.Message, "2026-11-23T00:00:00Z") {
		t.Errorf("message does not name the attempt start: %+v", finding)
	}
	if strings.Contains(finding.Message, "http/http") {
		t.Errorf("message repeats the method as kind: %+v", finding)
	}
	if !strings.Contains(finding.Remediation, "child processes have stopped") {
		t.Errorf("remediation omits process termination prerequisite: %+v", finding)
	}
	if !strings.Contains(finding.Remediation, "forget demo") {
		t.Errorf("remediation does not name the release command: %+v", finding)
	}

	// The same report must not also tell the operator to install a tool that
	// the unresolved attempt guarantees will be refused.
	missing := findAuditFinding(report, "W_TOOL_MISSING")
	if missing == nil || missing.Tool != "demo" {
		t.Fatalf("findings missing W_TOOL_MISSING for demo: %+v", report.Findings)
	}
	if strings.Contains(missing.Remediation, "install --only") {
		t.Errorf("W_TOOL_MISSING remediation contradicts the blocked attempt: %+v", missing)
	}
	if !strings.Contains(missing.Remediation, "child processes have stopped") {
		t.Errorf("remediation omits process termination prerequisite: %+v", missing)
	}
	if !strings.Contains(missing.Remediation, "forget demo") {
		t.Errorf("W_TOOL_MISSING remediation does not name the release command: %+v", missing)
	}
}

// Audit names the deliberate no_strategy declaration instead of
// reporting an unverifiable host identity.
func TestAuditStateNamesNoStrategy(t *testing.T) {
	schema, err := config.ParseProjectSchemaBytes("schema.toml", []byte(
		"schema_version=1\n[tools.probe]\ncandidates=[{kind=\"native\",config={pkg=\"probe\"}}]\ncandidate_order=[]\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	project := &loadedProject{
		Schema: schema, Clan: "debian",
		Facts: &platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"},
	}
	report := &auditReport{}
	auditState(context.Background(), report, project, nil, map[string]state.ToolState{}, nil)
	for _, finding := range report.Findings {
		if finding.Tool == "probe" && strings.Contains(finding.Message, config.ReasonNoStrategy) {
			return
		}
	}
	t.Fatalf("findings = %+v, want a %s finding for probe", report.Findings, config.ReasonNoStrategy)
}
