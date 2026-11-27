package state

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/Khorea1/depengine/internal/privatepath"
)

// mutationLocks holds the cross-root host lock (when available), the legacy
// temp-root host lock, and the state-root lock. Close releases them in reverse
// acquisition order. All callers must acquire them in the same order.
type mutationLocks struct {
	shared  io.Closer
	host    io.Closer
	state   io.Closer
	warning string
}

// Warning reports why the cross-root host lock could not be established, or
// the empty string when it was. A degraded lock still serializes processes
// that share the temp namespace, never more.
func (m *mutationLocks) Warning() string { return m.warning }

func (m *mutationLocks) Close() error {
	var errs []error
	if m.state != nil {
		errs = append(errs, m.state.Close())
	}
	if m.host != nil {
		errs = append(errs, m.host.Close())
	}
	if m.shared != nil {
		errs = append(errs, m.shared.Close())
	}
	return errors.Join(errs...)
}

// LockMutationsContext serializes CLI mutations across independent state roots
// and temp namespaces that share a per-user configuration directory, then
// holds the legacy temp-root host lock for older clients, then the state-root
// lock. The first lock is best-effort: without a usable config directory the
// caller gets a warning and only the temp/state namespaces are serialized.
// These are serialization guards, not resource ownership or crash recovery.
// Acquire before any state/lockfile locks, and hold through final persistence.
func LockMutationsContext(ctx context.Context) (*mutationLocks, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	locks := &mutationLocks{}
	shared, sharedErr := lockSharedHostMutations(ctx)
	if sharedErr == nil {
		locks.shared = shared
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	} else {
		locks.warning = fmt.Sprintf("config-root host mutation lock unavailable; cross-root serialization is limited to the temp namespace: %v", sharedErr)
	}

	// Legacy temp-root host lock: older clients and any process that shares
	// TMPDIR still serialize against this one.
	root, err := privatepath.TempRoot()
	if err != nil {
		_ = locks.Close()
		return nil, fmt.Errorf("resolve per-user mutation lock location: %w", err)
	}
	host, err := lockFilePathContext(ctx, filepath.Join(root, "host.mutations.lock"), exclusiveLockMode, "acquire per-user host mutation lock")
	if err != nil {
		_ = locks.Close()
		return nil, fmt.Errorf("per-user host mutation lock: %w", err)
	}
	locks.host = host

	path, err := defaultPath()
	if err != nil {
		_ = locks.Close()
		return nil, fmt.Errorf("resolve state mutation lock location: %w", err)
	}
	local, err := lockFilePathContext(ctx, path+".mutations.lock", exclusiveLockMode, "acquire state mutation lock")
	if err != nil {
		_ = locks.Close()
		return nil, fmt.Errorf("state mutation lock: %w", err)
	}
	locks.state = local
	return locks, nil
}

// lockSharedHostMutations locks the host namespace shared with the durable
// host registry, so roots with different TMPDIR values still serialize their
// registry reads and publications.
func lockSharedHostMutations(ctx context.Context) (io.Closer, error) {
	dir, err := hostConfigDir()
	if err != nil {
		return nil, err
	}
	return lockFilePathContext(ctx, filepath.Join(dir, "host.mutations.lock"), exclusiveLockMode, "acquire cross-root host mutation lock")
}
