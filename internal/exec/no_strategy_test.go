package exec

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

// B0 (dep-1a5): the shared no_strategy consumer reason. A present empty
// closed order (Lua v0 strategies = {}) is a declaration that nothing may
// install the tool, in three shapes: standalone (both lists empty),
// over retained lower definitions, and -- as the control that must not
// be captured -- absent, which stays a virtual dependency group. Every
// consumer (why, install, update/lock resolution, frozen via
// TargetDecision) names the same reason; an empty selection from any
// other policy keeps candidate_order.

func noStrategySchema(t *testing.T, body string) *config.Schema {
	t.Helper()
	schema, err := config.ParseProjectSchemaBytes("schema.toml", []byte(body), nil)
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func noStrategyExecutor() *Executor {
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithOutput(io.Discard)(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	return ex
}

var noStrategyBodies = []struct {
	name string
	body string
}{
	{"standalone", "schema_version=1\n[tools.probe]\ncandidate_order=[]\n"},
	{"retained", "schema_version=1\n[tools.probe]\ncandidates=[{kind=\"native\",config={pkg=\"probe\"}}]\ncandidate_order=[]\n"},
}

func TestNoStrategySharedReasonAcrossConsumers(t *testing.T) {
	for _, tc := range noStrategyBodies {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			schema := noStrategySchema(t, tc.body)
			tool := schema.Tools["probe"]
			if !tool.DeclaresNoStrategy() {
				t.Fatal("empty closed order must declare no strategy")
			}
			ex := noStrategyExecutor()

			// why
			attempts := ex.ExplainTool(context.Background(), tool, "debian")
			if len(attempts) == 0 {
				t.Fatal("why reported no attempts")
			}
			for _, attempt := range attempts {
				if attempt.ReasonCode != ReasonNoStrategy {
					t.Fatalf("why attempt = %+v, want reason %s", attempt, ReasonNoStrategy)
				}
			}
			if _, ok := FirstSelectableAttempt(attempts); ok {
				t.Fatal("why must not select a no_strategy tool")
			}

			// install
			report, err := ex.Execute(context.Background(), schema, "debian")
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Tools) != 1 || report.Tools[0].Status != StatusFailed ||
				!strings.Contains(report.Tools[0].Error, ReasonNoStrategy) {
				t.Fatalf("install = %+v, want failed/%s", report.Tools, ReasonNoStrategy)
			}
			if len(report.Tools[0].Methods) != 1 || report.Tools[0].Methods[0].ReasonCode != ReasonNoStrategy {
				t.Fatalf("install methods = %+v, want one %s attempt", report.Tools[0].Methods, ReasonNoStrategy)
			}

			// update / lock resolution
			if _, err := ex.ResolveLockCandidate(context.Background(), tool, "debian"); err == nil ||
				!strings.Contains(err.Error(), ReasonNoStrategy) {
				t.Fatalf("ResolveLockCandidate err = %v, want %s", err, ReasonNoStrategy)
			}
			if _, err := ex.StaticLockCandidate(tool, "debian"); err == nil ||
				!strings.Contains(err.Error(), ReasonNoStrategy) {
				t.Fatalf("StaticLockCandidate err = %v, want %s", err, ReasonNoStrategy)
			}

			// frozen / status decision surface
			decision := ex.TargetDecision(tool, "debian")
			if decision.Applies || decision.Err == nil ||
				len(decision.Reasons) != 1 || decision.Reasons[0] != ReasonNoStrategy {
				t.Fatalf("TargetDecision = %+v, want not-applies with [%s]", decision, ReasonNoStrategy)
			}
			if applies, err := ex.LockToolApplies(tool, "debian"); applies || err == nil ||
				!strings.Contains(err.Error(), ReasonNoStrategy) {
				t.Fatalf("LockToolApplies = %v, %v; want false, %s", applies, err, ReasonNoStrategy)
			}

			// check / status verification surface
			checked, err := ex.CheckDesiredState(context.Background(), tool, "debian", false)
			if err != nil || checked.Verification.State != plan.StateBroken ||
				!strings.Contains(checked.Verification.Detail, ReasonNoStrategy) {
				t.Fatalf("CheckDesiredState = %+v, %v; want broken/%s", checked, err, ReasonNoStrategy)
			}
		})
	}
}

func TestNoStrategyControlsStayDistinct(t *testing.T) {
	// Virtual group: no methods, no closed order. Not no_strategy.
	virtual := noStrategySchema(t, "schema_version=1\n[tools.group]\nrequires=[\"probe\"]\n[tools.probe]\nnative={pkg=\"probe\"}\n")
	group := virtual.Tools["group"]
	if group.DeclaresNoStrategy() {
		t.Fatal("virtual group must not declare no strategy")
	}
	ex := noStrategyExecutor()
	attempts := ex.ExplainTool(context.Background(), group, "debian")
	if len(attempts) != 1 || attempts[0].Status != "virtual" || attempts[0].ReasonCode != ReasonVirtual {
		t.Fatalf("virtual why = %+v", attempts)
	}
	if decision := ex.TargetDecision(group, "debian"); !decision.Applies || decision.Err != nil {
		t.Fatalf("virtual TargetDecision = %+v, want applies", decision)
	}

	// Empty selection from method_only keeps candidate_order, not no_strategy.
	only := noStrategySchema(t, "schema_version=1\n[tools.probe]\nmethod_only=[\"cargo\"]\nnative={pkg=\"probe\"}\n")
	tool := only.Tools["probe"]
	if tool.DeclaresNoStrategy() {
		t.Fatal("method_only tool must not declare no strategy")
	}
	decision := ex.TargetDecision(tool, "debian")
	if decision.Err == nil || len(decision.Reasons) != 1 || decision.Reasons[0] != ReasonCandidateOrder {
		t.Fatalf("method_only TargetDecision = %+v, want [%s]", decision, ReasonCandidateOrder)
	}
}

// Recovery blocks candidates, not declarations: why under pending
// recovery still names no_strategy for a retained definition instead of
// returning zero attempts.
func TestNoStrategyWhyUnderRecovery(t *testing.T) {
	schema := noStrategySchema(t, noStrategyBodies[1].body)
	ex := noStrategyExecutor()
	recovery := []RecoveryFinding{{ReasonCode: ReasonInstallAttemptUnresolved, Tool: "other", Message: "pending", Remediation: "resolve"}}
	attempts := ex.ExplainToolWithRecovery(context.Background(), schema.Tools["probe"], "debian", nil, recovery)
	if len(attempts) == 0 {
		t.Fatal("why under recovery reported no attempts")
	}
	for _, attempt := range attempts {
		if attempt.ReasonCode != ReasonNoStrategy {
			t.Fatalf("attempt = %+v, want %s", attempt, ReasonNoStrategy)
		}
	}
}
