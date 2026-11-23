package exec

import (
	"context"
	"fmt"
	"sort"
	"time"

	depstate "github.com/Khorea1/depengine/internal/state"
)

// beginOrdinaryInstallAttempt persists the boundary BEFORE entering an external
// installer. Source-prepared and replacement installs use their own journals.
// This marker deliberately makes no claims about the package inventory.
func (ex *Executor) beginOrdinaryInstallAttempt(ctx context.Context, tool, method, kind string) error {
	if ex.schemaPath == "" {
		return nil // state-less library execution has no crash-recovery contract
	}
	locked, err := depstate.LoadLockedContext(context.WithoutCancel(ctx))
	if err != nil {
		return fmt.Errorf("persist install entry boundary: %w", err)
	}
	defer func() { _ = locked.Close() }()
	st := locked.State()
	if st.InstallAttempts == nil {
		st.InstallAttempts = make(map[string]depstate.InstallAttempt)
	}
	if _, exists := st.InstallAttempts[tool]; exists {
		return fmt.Errorf("install attempt %q is already unresolved", tool)
	}
	st.InstallAttempts[tool] = depstate.InstallAttempt{
		Method: method, MethodKind: kind, StartedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := locked.Save(); err != nil {
		return fmt.Errorf("persist install entry boundary: %w", err)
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
	if len(locked.State().InstallAttempts) == 0 {
		return nil
	}
	tools := make([]string, 0, len(locked.State().InstallAttempts))
	for tool := range locked.State().InstallAttempts {
		tools = append(tools, tool)
	}
	sort.Strings(tools)
	name := tools[0]
	attempt := locked.State().InstallAttempts[name]
	return fmt.Errorf("unresolved install attempt for %q via %s (kind %s): previous installer may have changed the host without completing; inspect the physical installation and side effects, clean up manually if needed, then explicitly run 'depengine forget %s' to release the blocked attempt; no automatic retry or adoption", name, attempt.Method, attempt.MethodKind, name)
}
