package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// ErrPublicationIndeterminate means rename succeeded but directory durability was not confirmed.
var ErrPublicationIndeterminate = errors.New("state publication durability is indeterminate")

type syncDirectory interface {
	Sync() error
	Close() error
}

func atomicWritePrivateFile(path string, data []byte, mode fs.FileMode) error {
	return atomicWritePrivateFileWithSync(path, data, mode, func(f *os.File) error { return f.Sync() })
}

func atomicWritePrivateFileWithSync(path string, data []byte, mode fs.FileMode, syncFile func(*os.File) error) error {
	return atomicWritePrivateFileWithDirectory(path, data, mode, syncFile, func(path string) (syncDirectory, error) {
		return os.Open(path) // #nosec G304 -- private generated directory.
	})
}

func atomicWritePrivateFileWithDirectory(path string, data []byte, mode fs.FileMode, syncFile func(*os.File) error, openDir func(string) (syncDirectory, error)) error {
	dir := filepath.Dir(path)
	if err := ensurePrivateDir(dir); err != nil {
		return fmt.Errorf("create private file dir: %w", err)
	}
	f, err := os.CreateTemp(dir, ".atomic-write-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmp := f.Name()
	published := false
	defer func() {
		if !published {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(mode); err != nil {
		return fmt.Errorf("set temp file mode: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := syncFile(f); err != nil {
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("publish temp file: %w", err)
	}
	published = true
	if runtime.GOOS != "windows" {
		d, err := openDir(dir)
		if err != nil {
			return fmt.Errorf("%w: open private file dir for sync: %w", ErrPublicationIndeterminate, err)
		}
		if err := d.Sync(); err != nil {
			_ = d.Close()
			return fmt.Errorf("%w: sync private file dir: %w", ErrPublicationIndeterminate, err)
		}
		if err := d.Close(); err != nil {
			return fmt.Errorf("%w: close private file dir: %w", ErrPublicationIndeterminate, err)
		}
	}
	return nil
}
