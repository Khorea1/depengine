//go:build windows

package filelock

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func openLockFile(path string) (*os.File, os.FileInfo, error) {
	// Reject pre-existing reparse points and directories rather than locking
	// an unrelated file through a symlink.
	if prior, err := os.Lstat(path); err == nil {
		if !prior.Mode().IsRegular() {
			return nil, nil, fmt.Errorf("lock file is not regular: %s", path)
		}
	} else if !os.IsNotExist(err) {
		return nil, nil, fmt.Errorf("inspect lock file: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, fmt.Errorf("open lock file: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, fmt.Errorf("stat lock file: %w", err)
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil, fmt.Errorf("lock file is not regular: %s", path)
	}
	// Lstat sees the link itself, unlike the opened handle. Comparing their
	// identities catches a link swapped in during open, and a removed path.
	current, err := os.Lstat(path)
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(info, current) {
		_ = f.Close()
		return nil, nil, fmt.Errorf("lock file path changed during open: %s", path)
	}
	return f, info, nil
}

func tryLock(f *os.File, mode Mode) (bool, error) {
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if mode == Exclusive {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, &windows.Overlapped{})
	if err == nil {
		return true, nil
	}
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return false, err
}

func unlock(f *os.File, _ Mode) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &windows.Overlapped{})
}
