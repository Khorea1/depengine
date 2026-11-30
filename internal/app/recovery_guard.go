package app

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/state"
)

// pendingTransactionError protects the state and ownership evidence needed by
// executor recovery. Call only with the state loaded under the mutation and
// state locks. A transaction may involve shared resources, so checking only
// the requested tool is insufficient.
func pendingTransactionError(st *state.State) error {
	if len(st.ReplacementTransactions) != 0 {
		name := slices.Sorted(maps.Keys(st.ReplacementTransactions))[0]
		return fmt.Errorf("unresolved replacement transaction for %q (phase %s): %s", name, st.ReplacementTransactions[name].Journal.Phase, exec.TransactionRecoveryGuidance)
	}
	if len(st.PreparationJournals) != 0 {
		key := slices.Sorted(maps.Keys(st.PreparationJournals))[0]
		return fmt.Errorf("unresolved preparation transaction %q (status %s): %s", key, st.PreparationJournals[key].Status, exec.TransactionRecoveryGuidance)
	}
	return nil
}

// destructiveRecoveryError follows executor recovery ordering: ordinary
// attempts first, then replacement and preparation transactions.
func destructiveRecoveryError(st *state.State) error {
	if err := exec.UnresolvedInstallAttemptError(st); err != nil {
		return err
	}
	return pendingTransactionError(st)
}
