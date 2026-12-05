package state

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

type failingDirectory struct {
	syncErr  error
	closeErr error
}

func (d failingDirectory) Sync() error  { return d.syncErr }
func (d failingDirectory) Close() error { return d.closeErr }

func TestAtomicWritePublicationBoundary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory sync is not used on Windows")
	}
	failure := errors.New("injected failure")
	for _, stage := range []string{"file sync", "directory open", "directory sync", "directory close"} {
		t.Run(stage, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state")
			if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
				t.Fatal(err)
			}
			syncFile := func(f *os.File) error {
				if stage == "file sync" {
					return failure
				}
				return f.Sync()
			}
			openDir := func(string) (syncDirectory, error) {
				if stage == "directory open" {
					return nil, failure
				}
				d := failingDirectory{}
				if stage == "directory sync" {
					d.syncErr = failure
				}
				if stage == "directory close" {
					d.closeErr = failure
				}
				return d, nil
			}
			err := atomicWritePrivateFileWithDirectory(path, []byte("new"), 0o600, syncFile, openDir)
			if !errors.Is(err, failure) {
				t.Fatalf("lost cause: %v", err)
			}
			published := stage != "file sync"
			if errors.Is(err, ErrPublicationIndeterminate) != published {
				t.Fatalf("wrong publication status: %v", err)
			}
			data, err := os.ReadFile(path) // #nosec G304 -- path is in a test-owned temporary directory.
			if err != nil {
				t.Fatal(err)
			}
			want := "old"
			if published {
				want = "new"
			}
			if string(data) != want {
				t.Fatalf("disk = %q, want %q", data, want)
			}
		})
	}
}

func TestIndeterminatePublicationBlocksSameProcess(t *testing.T) {
	if os.Getenv("DEPENGINE_DURABILITY_CHILD") == "1" {
		locked, err := LoadLockedContext(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := locked.Close(); err != nil {
				t.Error(err)
			}
		}()
		if err := locked.Save(); err != nil {
			t.Fatal(err)
		}
		return
	}
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	path := filepath.Join(root, "depengine", "state.json")
	st := &State{Version: CurrentVersion, Tools: map[string]ToolState{}}
	failure := errors.New("directory sync failed")
	write := func(path string, data []byte, mode fs.FileMode) error {
		if err := atomicWritePrivateFile(path, data, mode); err != nil {
			return err
		}
		return errors.Join(ErrPublicationIndeterminate, failure)
	}
	if err := saveState(path, st, write); !errors.Is(err, failure) || !errors.Is(err, ErrPublicationIndeterminate) {
		t.Fatalf("save: %v", err)
	}
	if _, err := LoadFrom(path); err != nil {
		t.Fatalf("published state unreadable: %v", err)
	}
	st.Tools["later"] = ToolState{Method: "cargo"}
	if err := Save(st); !errors.Is(err, ErrPublicationIndeterminate) {
		t.Fatalf("second save: %v", err)
	}
	if _, err := LoadLockedContext(context.Background()); !errors.Is(err, ErrPublicationIndeterminate) {
		t.Fatalf("second lock: %v", err)
	}
	if err := PublicationFailure(); !errors.Is(err, ErrPublicationIndeterminate) {
		t.Fatalf("barrier: %v", err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestIndeterminatePublicationBlocksSameProcess$") // #nosec G204 G702 -- reruns this test binary.
	cmd.Env = append(os.Environ(), "DEPENGINE_DURABILITY_CHILD=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("new process recovery: %v\n%s", err, output)
	}
}

func TestPrepublicationFailureDoesNotBlockRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := &State{Version: CurrentVersion, Tools: map[string]ToolState{}}
	failure := errors.New("before rename")
	if err := saveState(path, st, func(string, []byte, fs.FileMode) error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err := saveState(path, st, atomicWritePrivateFile); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestPreparationPublicationPreservesMemoryAndDisk(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	locked, err := LoadLocked()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := locked.Close(); err != nil {
			t.Error(err)
		}
	}()
	p := preparationTransactionPlan("repo:durability")
	locked.write = func(path string, data []byte, mode fs.FileMode) error {
		if err := atomicWritePrivateFile(path, data, mode); err != nil {
			return err
		}
		return ErrPublicationIndeterminate
	}
	if _, err := locked.BeginPreparation("tool", p); !errors.Is(err, ErrPublicationIndeterminate) {
		t.Fatalf("begin: %v", err)
	}
	if _, ok := locked.State().PreparationJournals["tool"]; !ok {
		t.Fatal("published journal discarded from memory")
	}
	disk, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := disk.PreparationJournals["tool"]; !ok {
		t.Fatal("published journal missing on disk")
	}
	if _, err := locked.PlanPreparationApply("tool", p, "source-add"); !errors.Is(err, ErrPublicationIndeterminate) {
		t.Fatalf("second transition: %v", err)
	}
	if !errors.Is(locked.PublicationError(), ErrPublicationIndeterminate) {
		t.Fatal("handle did not retain indeterminate publication")
	}
}
