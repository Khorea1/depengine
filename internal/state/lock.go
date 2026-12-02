package state

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"github.com/Khorea1/depengine/internal/filelock"
)

const exclusiveLockMode = filelock.Exclusive
const sharedLockMode = filelock.Shared

func lock() (io.Closer, error) { return lockContext(context.Background()) }
func lockContext(ctx context.Context) (io.Closer, error) {
	return lockWithModeContext(ctx, exclusiveLockMode, "acquire lock")
}
func lockShared() (io.Closer, error) { return lockSharedContext(context.Background()) }
func lockSharedContext(ctx context.Context) (io.Closer, error) {
	return lockWithModeContext(ctx, sharedLockMode, "acquire shared lock")
}

func lockWithModeContext(ctx context.Context, mode filelock.Mode, desc string) (io.Closer, error) {
	return lockFilePathContext(ctx, DefaultPath()+".lock", mode, desc)
}

// lockSharedFilePathContext acquires a shared lock on an arbitrary private
// lock file. Journal queries use it to exclude rotation and in-flight appends.
func lockSharedFilePathContext(ctx context.Context, path, desc string) (io.Closer, error) {
	return lockFilePathContext(ctx, path, sharedLockMode, desc)
}

// lockFilePathContext locks an arbitrary private lock file. Journal writes use
// their own lock so appending cannot deadlock against a held state lock.
func lockFilePathContext(ctx context.Context, path string, mode filelock.Mode, desc string) (io.Closer, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := ensurePrivateDir(filepath.Dir(path)); err != nil {
		return nil, fmt.Errorf("create private lock dir: %w", err)
	}
	return filelock.Acquire(ctx, path, mode, desc)
}
