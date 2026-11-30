package exec

import (
	"context"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

func TestExplainToolWithRecoveryDoesNotProbe(t *testing.T) {
	for _, finding := range []RecoveryFinding{
		{ReasonCode: ReasonInstallAttemptUnresolved, Tool: "other", Message: "ordinary pending"},
		{ReasonCode: ReasonReplacementRecoveryPending, Tool: "other", Message: "replacement pending"},
		{ReasonCode: ReasonPreparationRecoveryPending, Tool: "other", Message: "preparation pending"},
	} {
		t.Run(finding.ReasonCode, func(t *testing.T) {
			runner := &run.FakeRunner{}
			ex := New()
			WithRunner(runner)(ex)
			tool := &config.Tool{Name: "demo", Methods: []*config.MethodCandidate{{Kind: "npm", Label: "primary"}, {Kind: "http", Label: "fallback"}}}
			attempts := ex.ExplainToolWithRecovery(context.Background(), tool, "linux", nil, []RecoveryFinding{finding})
			if len(attempts) != 2 || len(runner.Calls) != 0 {
				t.Fatalf("attempts=%+v calls=%+v", attempts, runner.Calls)
			}
			for _, a := range attempts {
				if a.Status != "failed" || a.ReasonCode != finding.ReasonCode || !a.CandidateKnown || a.Label == "" || !strings.Contains(a.Error, finding.Message) {
					t.Fatalf("attempt: %+v", a)
				}
			}
		})
	}
}

func TestPendingRecoveriesSortsEveryKind(t *testing.T) {
	st := &state.State{
		InstallAttempts:         map[string]state.InstallAttempt{"z": {}, "a": {}},
		ReplacementTransactions: map[string]state.ReplacementTransaction{"y": {}, "b": {}},
		PreparationJournals:     map[string]plan.PreparationJournal{"legacy-z": {}, "legacy-a": {}},
	}
	findings := PendingRecoveries(st)
	if len(findings) != 6 {
		t.Fatalf("findings: %+v", findings)
	}
	for i, name := range []string{"a", "z", "b", "y"} {
		if findings[i].Tool != name {
			t.Fatalf("findings: %+v", findings)
		}
	}
	if !strings.Contains(findings[4].Message, "legacy-a") || !strings.Contains(findings[5].Message, "legacy-z") {
		t.Fatalf("findings: %+v", findings)
	}
}
