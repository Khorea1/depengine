//go:build !windows

package filelock

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func openLockFile(path string) (*os.File, os.FileInfo, error) {
	// A lock path is a stable synchronization object, not arbitrary content.
	// Never follow a symlink into another file and never block opening a FIFO.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0o600) // #nosec G304 -- caller-selected lock path; no symlink traversal.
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
		return nil, nil, fmt.Errorf("lock file is not a regular file: %s", path)
	}
	// chmod on a hardlinked lock would silently chmod an unrelated file.
	if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Nlink != 1 {
		_ = f.Close()
		return nil, nil, fmt.Errorf("lock file must have exactly one link: %s", path)
	}
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return nil, nil, fmt.Errorf("tighten lock file permissions: %w", err)
	}
	return f, info, nil
}

func tryLock(f *os.File, mode Mode) (bool, error) {
	how := unix.LOCK_SH
	if mode == Exclusive {
		how = unix.LOCK_EX
	}
	err := unix.Flock(int(f.Fd()), how|unix.LOCK_NB)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, unix.EINTR) {
		return false, nil
	}
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return false, nil
	}
	return false, err
}

func unlock(f *os.File, _ Mode) error {
	return unix.Flock(int(f.Fd()), unix.LOCK_UN)
}
