package exec

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

// TransactionRecoveryGuidance applies to both kinds of durable WAL. Recovery
// may reconcile automatically, but must not guess an ambiguous host outcome.
const TransactionRecoveryGuidance = "ensure previous installers and their child processes have stopped; inspect the host, then resume recovery with install using the original schema and matching lockfile when applicable; do not discard the journal or retry if the outcome remains ambiguous"

func replacementNeedsConsent(phase plan.ReplacementPhase) bool {
	return phase == plan.ReplacementRemoving || phase == plan.ReplacementInstalling
}

func replacementGuidance(name string, phase plan.ReplacementPhase) string {
	if replacementNeedsConsent(phase) {
		return fmt.Sprintf("ensure previous installers and their child processes have stopped, inspect external effects and use depengine install --resume-replacement %q with the original schema and matching lockfile only if safe to retry", name)
	}
	return TransactionRecoveryGuidance
}

// RecoveryFinding describes a persisted recovery boundary, not the result of
// a live recovery probe. The state root, not a particular tool, is blocked
// from starting new work until these boundaries have been resolved.
type RecoveryFinding struct {
	ReasonCode  string `json:"reason_code"`
	Tool        string `json:"tool,omitempty"`
	Message     string `json:"message"`
	Remediation string `json:"remediation"`
}

// PendingRecoveries reports every pending boundary in executor recovery order
// (ordinary attempts, replacements, preparations), without probing the host
// or exposing persisted operations, configurations, or resource payloads.
func PendingRecoveries(st *state.State) []RecoveryFinding {
	var findings []RecoveryFinding
	add := func(code, tool, message, remediation string) {
		findings = append(findings, RecoveryFinding{
			ReasonCode: code, Tool: run.RedactSensitiveText(tool),
			Message: run.RedactSensitiveText(message), Remediation: run.RedactSensitiveText(remediation),
		})
	}
	for _, name := range slices.Sorted(maps.Keys(st.InstallAttempts)) {
		attempt := st.InstallAttempts[name]
		method := attempt.Method
		if attempt.MethodKind != "" && attempt.MethodKind != method {
			if method != "" {
				method += "/"
			}
			method += attempt.MethodKind
		}
		if method == "" {
			method = "an unknown method"
		}
		message := fmt.Sprintf("unresolved installer entry for %q via %s was never confirmed to complete", name, method)
		if attempt.StartedAt != "" {
			message += " (started " + attempt.StartedAt + ")"
		}
		remediation := fmt.Sprintf("ensure the previous installer and its child processes have stopped, inspect the physical installation and any side effects, clean up manually if needed, then run 'depengine forget %s' to release the blocked attempt; no automatic retry or adoption", name)
		if len(st.ReplacementTransactions) != 0 || len(st.PreparationJournals) != 0 {
			remediation += "; forget acknowledges only this attempt while a transaction remains pending; preserve tracking and ownership"
		}
		add(ReasonInstallAttemptUnresolved, name, message, remediation)
	}
	for _, name := range slices.Sorted(maps.Keys(st.ReplacementTransactions)) {
		add(ReasonReplacementRecoveryPending, name,
			fmt.Sprintf("unresolved replacement transaction for %q (phase %s)", name, st.ReplacementTransactions[name].Journal.Phase), replacementGuidance(name, st.ReplacementTransactions[name].Journal.Phase))
	}
	for _, key := range slices.Sorted(maps.Keys(st.PreparationJournals)) {
		name, method, err := candidatePreparationSubject(key)
		message := fmt.Sprintf("unresolved preparation transaction %q (status %s)", key, st.PreparationJournals[key].Status)
		if err == nil {
			message = fmt.Sprintf("unresolved preparation transaction for %q via %s (status %s; journal %q)", name, method, st.PreparationJournals[key].Status, key)
		}
		add(ReasonPreparationRecoveryPending, name, message, TransactionRecoveryGuidance)
	}
	return findings
}
