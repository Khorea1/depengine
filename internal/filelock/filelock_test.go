package filelock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExclusiveLockRejectsSecondWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	first, err := Acquire(context.Background(), path, Exclusive, "first")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if second, err := Acquire(ctx, path, Exclusive, "second"); !errors.Is(err, context.DeadlineExceeded) {
		if err == nil {
			_ = second.Close()
		}
		t.Fatalf("second exclusive acquisition = %v, want deadline exceeded", err)
	}
}

func TestSharedLocksCoexistAndBlockWriter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	first, err := Acquire(context.Background(), path, Shared, "first")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Close() }()

	second, err := Acquire(context.Background(), path, Shared, "second")
	if err != nil {
		t.Fatalf("second shared acquisition: %v", err)
	}
	defer func() { _ = second.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if writer, err := Acquire(ctx, path, Exclusive, "writer"); !errors.Is(err, context.DeadlineExceeded) {
		if err == nil {
			_ = writer.Close()
		}
		t.Fatalf("writer acquisition = %v, want deadline exceeded", err)
	}
}

func TestCloseReleasesLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	first, err := Acquire(context.Background(), path, Exclusive, "first")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := Acquire(context.Background(), path, Exclusive, "second")
	if err != nil {
		t.Fatalf("acquisition after close: %v", err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCancelledAcquireDoesNotCreateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Acquire(ctx, path, Exclusive, "cancelled"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled acquisition = %v, want context canceled", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("cancelled acquisition created lock file: %v", err)
	}
}

func TestInvalidModeRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.lock")
	if _, err := Acquire(context.Background(), path, Mode(99), "invalid"); err == nil {
		t.Fatal("invalid mode accepted")
	}
}
