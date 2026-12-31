package exec

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	depstate "github.com/Khorea1/depengine/internal/state"
)

// beginOrdinaryInstallAttempt persists the boundary BEFORE entering an external
// installer when the caller does not already hold the state lock.
// This marker deliberately makes no claims about the package inventory.
func (ex *Executor) beginOrdinaryInstallAttempt(ctx context.Context, tool, method, kind string) error {
	return ex.beginInstallAttempts(ctx, installEntry{tool: tool, method: method, kind: kind})
}

type installEntry struct {
	tool, method, kind string
}

// One manager invocation needs one durable snapshot of all its members.
// A collision must neither replace prior evidence nor publish a partial set.
func (ex *Executor) beginInstallAttempts(ctx context.Context, entries ...installEntry) error {
	if ex.schemaPath == "" {
		return nil // state-less library execution has no crash-recovery contract
	}
	locked, err := depstate.LoadLockedContext(context.WithoutCancel(ctx))
	if err != nil {
		return fmt.Errorf("persist install entry boundary: %w", err)
	}
	defer func() { _ = locked.Close() }()
	return persistInstallAttempts(locked, entries...)
}

func persistInstallAttempts(locked *depstate.LockedState, entries ...installEntry) error {
	if err := stageInstallAttempts(locked.State(), entries...); err != nil {
		return err
	}
	if err := locked.Save(); err != nil {
		return fmt.Errorf("persist install entry boundary: %w", err)
	}
	return nil
}

// stageInstallAttempts lets a preparation commit publish its journal and
// installer boundary in one save. Discard the snapshot on failure.
func stageInstallAttempts(st *depstate.State, entries ...installEntry) error {
	if st.InstallAttempts == nil {
		st.InstallAttempts = make(map[string]depstate.InstallAttempt)
	}
	started := time.Now().UTC().Format(time.RFC3339)
	for _, entry := range entries {
		if _, exists := st.InstallAttempts[entry.tool]; exists {
			return fmt.Errorf("install attempt %q is already unresolved", entry.tool)
		}
		st.InstallAttempts[entry.tool] = depstate.InstallAttempt{
			Method: entry.method, MethodKind: entry.kind, StartedAt: started,
		}
	}
	return nil
}

// discardUnstartedInstallAttempt is allowed only after an adapter positively
// proves the installer was never entered AND no other effects can have occurred.
func (ex *Executor) discardUnstartedInstallAttempt(ctx context.Context, tool string) error {
	if ex.schemaPath == "" {
		return nil
	}
	locked, err := depstate.LoadLockedContext(context.WithoutCancel(ctx))
	if err != nil {
		return err
	}
	defer func() { _ = locked.Close() }()
	delete(locked.State().InstallAttempts, tool)
	return locked.Save()
}

// blockUnresolvedInstallAttempts intentionally does not trust inventory or
// version probes: an interrupted postinstall can leave an apparently complete
// package. Only explicit operator inspection followed by forget can release it.
func (ex *Executor) blockUnresolvedInstallAttempts(ctx context.Context) error {
	if ex.dryRun || ex.schemaPath == "" {
		return nil
	}
	locked, err := depstate.LoadLockedContext(ctx)
	if err != nil {
		return fmt.Errorf("load unresolved install attempts: %w", err)
	}
	defer func() { _ = locked.Close() }()
	return UnresolvedInstallAttemptError(locked.State())
}

// UnresolvedInstallAttemptError checks an already loaded state snapshot before
// host mutation. Callers performing mutations must hold the mutation lock and
// use the state loaded under that lock. A logical name cannot bound arbitrary
// installer effects, so any unresolved attempt blocks new mutations.
func UnresolvedInstallAttemptError(st *depstate.State) error {
	if len(st.InstallAttempts) == 0 {
		return nil
	}
	tools := make([]string, 0, len(st.InstallAttempts))
	for tool := range st.InstallAttempts {
		tools = append(tools, tool)
	}
	sort.Strings(tools)
	name := tools[0]
	attempt := st.InstallAttempts[name]
	return fmt.Errorf("unresolved install attempt for %q via %s (kind %s): previous installer may have changed the host without completing; ensure the previous installer and its child processes have stopped, inspect the physical installation and side effects, clean up manually if needed, then explicitly run 'depengine forget %s' to release the blocked attempt; no automatic retry or adoption", name, attempt.Method, attempt.MethodKind, name)
}

// planInstallCommit applies only to installs. Replacement owns its own WAL.
// A completed pre-hook already left a marker, possibly before this transaction
// was opened for method prerequisites.
func (ac *candidateAttempt) planInstallCommit() error {
	tx := ac.prepared.tx
	if tx == nil {
		return nil
	}
	if tx.locked == nil {
		return fmt.Errorf("preparation state lock is not held")
	}
	st := tx.locked.State()
	name := ac.tool.Name
	if ac.hookAttemptPersisted {
		a, ok := st.InstallAttempts[name]
		if !ok || a.Method != ac.displayKind || a.MethodKind != ac.method.Kind {
			return fmt.Errorf("missing or conflicting before-hook attempt for %q", name)
		}
	} else if err := stageInstallAttempts(st, installEntry{tool: name, method: ac.displayKind, kind: ac.method.Kind}); err != nil {
		return err
	}
	err := ac.prepared.planCommit(ac.resources)
	if err != nil && !ac.hookAttemptPersisted && !errors.Is(err, depstate.ErrPublicationIndeterminate) {
		// Rollback may still save this snapshot. Only undo our unpublished edit.
		delete(st.InstallAttempts, name)
	}
	return err
}
