package state

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/privatepath"
)

// The helper uses the test executable as another process, not a second
// goroutine. A process-local mutex would pass a goroutine test but would not
// prevent two depengine invocations from interleaving physical operations.
func TestMutationLockChild(t *testing.T) {
	mode := os.Getenv("DEPENGINE_MUTATION_LOCK_CHILD")
	if mode == "" {
		return
	}
	timeout := 200 * time.Millisecond
	if mode == "released" {
		// Other cooperating processes may legitimately hold the user-level lock.
		// Release tests must not depend on them finishing within 200 ms.
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	lock, err := LockMutationsContext(ctx)
	if mode == "unavailable" {
		if lock != nil {
			_ = lock.Close()
			t.Fatal("acquired mutation lock without a usable config namespace")
		}
		if err == nil || !strings.Contains(err.Error(), "config-root host mutation lock") {
			t.Fatalf("expected config-root lock error, got %v", err)
		}
		return
	}
	if mode == "blocked" {
		if lock != nil {
			_ = lock.Close()
			t.Fatal("competing process acquired a held mutation lock")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("waiting for mutation lock: got %v, want deadline exceeded", err)
		}
		return
	}
	if err != nil {
		t.Fatalf("mutation lock after release: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatalf("release mutation lock: %v", err)
	}
}

// Keep process-lock tests isolated from other packages running concurrently
// under `go test ./...` while preserving the shared namespace across their
// parent and child processes. The production lock never has this override.
func isolateMutationLockTestNamespace(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)                // macOS os.UserConfigDir/os.UserCacheDir
	t.Setenv("USERPROFILE", home)         // Windows os.UserHomeDir
	t.Setenv("TMPDIR", t.TempDir())       // Unix privatepath.TempRoot
	t.Setenv("LOCALAPPDATA", t.TempDir()) // Windows privatepath.TempRoot
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("APPDATA", t.TempDir()) // Windows os.UserConfigDir
}

func TestMutationLockSerializesProcessesAndReleases(t *testing.T) {
	isolateMutationLockTestNamespace(t)
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	lock, err := LockMutationsContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(dir, "depengine", "state.json.mutations.lock")
	if fi, err := os.Stat(lockPath); err != nil || !fi.Mode().IsRegular() || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0600) {
		t.Fatalf("mutation lock not an owner-only regular file: %v, %v", fi, err)
	}

	child := func(mode string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestMutationLockChild$") // #nosec G204,G702 -- fixed test helper entry point.
		cmd.Env = append(os.Environ(), "DEPENGINE_MUTATION_LOCK_CHILD="+mode)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("child mode %s: %v\n%s", mode, err, output)
		}
	}
	child("blocked")
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	child("released")
}

// Different temp directories must not create independent host namespaces when
// the configuration directory is shared: the config-root lock, not TMPDIR,
// serializes cooperating processes.
func TestMutationLockSerializesDistinctTempNamespacesForSameConfig(t *testing.T) {
	isolateMutationLockTestNamespace(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	configHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Setenv("APPDATA", configHome)
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	held, err := LockMutationsContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if held != nil {
			_ = held.Close()
		}
	})
	// macOS resolves os.UserConfigDir from HOME, not XDG_CONFIG_HOME, so assert
	// the location the host actually shares instead of the Linux convention.
	configDir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(configDir, "depengine", "host.mutations.lock")); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("config-root host lock missing: %v, %v", fi, err)
	}

	child := func(mode string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestMutationLockChild$") // #nosec G204,G702 -- fixed test helper entry point.
		cmd.Env = append(os.Environ(),
			"TMPDIR="+t.TempDir(),
			"XDG_STATE_HOME="+t.TempDir(),
			"DEPENGINE_MUTATION_LOCK_CHILD="+mode)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("different-temp child %q: %v\n%s", mode, err, output)
		}
	}
	child("blocked")
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	held = nil
	child("released")
}

func TestMutationLockRefusesUnusableConfigNamespaceAndRecovers(t *testing.T) {
	isolateMutationLockTestNamespace(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	// os.UserConfigDir ignores XDG_CONFIG_HOME on macOS and uses APPDATA on
	// Windows, so make the platform's resolved directory unusable as a file.
	configPath := filepath.Join(t.TempDir(), "not-a-directory")
	t.Setenv("XDG_CONFIG_HOME", configPath)
	t.Setenv("APPDATA", configPath)
	if runtime.GOOS == "darwin" {
		configPath = filepath.Join(home, "Library", "Application Support")
		if err := os.MkdirAll(filepath.Dir(configPath), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(configPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	child := func(mode string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestMutationLockChild$") // #nosec G204,G702 -- fixed test helper entry point.
		cmd.Env = append(os.Environ(),
			"TMPDIR="+t.TempDir(),
			"XDG_STATE_HOME="+t.TempDir(),
			"DEPENGINE_MUTATION_LOCK_CHILD="+mode)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("child mode %s: %v\n%s", mode, err, output)
		}
	}
	child("unavailable")
	if err := os.Remove(configPath); err != nil {
		t.Fatal(err)
	}
	child("released")
}

// Different XDG state roots do not mean different host package inventories.
// A second CLI process in the same user profile must not bypass the host
// mutation boundary merely by selecting a different state directory.
func TestMutationLockSerializesDistinctStateRootsForSameUser(t *testing.T) {
	isolateMutationLockTestNamespace(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	firstRoot := t.TempDir()
	secondRoot := t.TempDir()
	t.Setenv("XDG_STATE_HOME", firstRoot)

	held, err := LockMutationsContext(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if held != nil {
			_ = held.Close()
		}
	})

	child := func(mode string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestMutationLockChild$") // #nosec G204,G702 -- fixed test helper entry point.
		cmd.Env = append(os.Environ(),
			"XDG_STATE_HOME="+secondRoot,
			"DEPENGINE_MUTATION_LOCK_CHILD="+mode)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("different-root child %q: %v\n%s", mode, err, output)
		}
	}
	child("blocked")
	// Waiting on the per-user boundary should not reach the second root's
	// own lock. In particular, it must not create a second state document.
	if _, err := os.Stat(filepath.Join(secondRoot, "depengine", "state.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blocked child touched second state: %v", err)
	}
	if err := held.Close(); err != nil {
		t.Fatal(err)
	}
	held = nil
	child("released")
}

// A client that predates the config-root lock holds only the temp-root lock.
// New clients must still wait for it when they share TMPDIR, then proceed.
func TestMutationLockWaitsForLegacyTempOnlyClient(t *testing.T) {
	isolateMutationLockTestNamespace(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, err := privatepath.TempRoot()
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := lockFilePathContext(context.Background(), filepath.Join(root, "host.mutations.lock"), exclusiveLockMode, "legacy temp-only client")
	if err != nil {
		t.Fatal(err)
	}

	short, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	blocked, err := LockMutationsContext(short)
	if blocked != nil {
		_ = blocked.Close()
		t.Fatal("new lock bypassed a legacy temp-only client")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting for legacy client: got %v, want deadline exceeded", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	lock, err := LockMutationsContext(ctx)
	if err != nil {
		t.Fatalf("lock after legacy client released: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
}

// A failed acquisition of the legacy state-root lock must not strand the
// already-acquired host lock and block unrelated state roots indefinitely.
func TestMutationLockReleasesUserLockWhenStateRootLockFails(t *testing.T) {
	isolateMutationLockTestNamespace(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	localLockPath := DefaultPath() + ".mutations.lock"
	if err := os.MkdirAll(localLockPath, 0700); err != nil {
		t.Fatal(err)
	}
	lock, err := LockMutationsContext(context.Background())
	if lock != nil {
		_ = lock.Close()
		t.Fatal("accepted directory in place of state lock")
	}
	if err == nil {
		t.Fatal("state lock failure not reported")
	}

	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	other, err := LockMutationsContext(ctx)
	if err != nil {
		t.Fatalf("host lock was leaked after state-root lock failure: %v", err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestMutationLockCanceledBeforeAcquisitionDoesNotCreateFile(t *testing.T) {
	isolateMutationLockTestNamespace(t)
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", dir)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	lock, err := LockMutationsContext(ctx)
	if lock != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled lock = (%v, %v), want nil and canceled", lock, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "depengine", "state.json.mutations.lock")); !os.IsNotExist(err) {
		t.Fatalf("canceled acquisition created lock file: %v", err)
	}
}
