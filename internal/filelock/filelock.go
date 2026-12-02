// Package filelock provides advisory inter-process locks on persistent files.
// Locks are released by the operating system if the process exits.
package filelock

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

const pollInterval = 50 * time.Millisecond

// Mode selects shared (reader) or exclusive (writer) locking.
type Mode int

const (
	Shared Mode = iota
	Exclusive
)

// Lock is a held advisory file lock.
type Lock struct {
	file *os.File
	mode Mode
}

// Acquire locks path in the requested mode, polling until the lock is
// available or ctx ends. The caller must create the parent directory. The lock
// file is opened without following symlinks and must be a regular file.
func Acquire(ctx context.Context, path string, mode Mode, description string) (*Lock, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if mode != Shared && mode != Exclusive {
		return nil, fmt.Errorf("invalid lock mode %d", mode)
	}
	f, info, err := openLockFile(path)
	if err != nil {
		return nil, err
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		acquired, err := tryLock(f, mode)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("%s: %w", description, err)
		}
		if acquired {
			// Reject a pathname swapped while waiting. File locks protect
			// inodes, so locking an orphaned inode is not exclusion.
			current, statErr := os.Lstat(path)
			if statErr != nil || !current.Mode().IsRegular() || !os.SameFile(info, current) {
				_ = unlock(f, mode)
				_ = f.Close()
				return nil, fmt.Errorf("%s: lock file path changed during acquisition", description)
			}
			return &Lock{file: f, mode: mode}, nil
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

// Close releases the lock and closes the lock file.
func (l *Lock) Close() error {
	return errors.Join(unlock(l.file, l.mode), l.file.Close())
}
