//go:build unix

package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestCopyRegularRootFileRejectsFIFOReplacement(t *testing.T) {
	src := t.TempDir()
	name := filepath.Join(src, "tool")
	if err := os.WriteFile(name, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	expected, err := os.Lstat(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(name, 0o600); err != nil {
		t.Fatal(err)
	}
	source, err := os.OpenRoot(src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := source.Close(); err != nil {
			t.Errorf("close source: %v", err)
		}
	}()
	destination, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := destination.Close(); err != nil {
			t.Errorf("close destination: %v", err)
		}
	}()

	done := make(chan error, 1)
	go func() { done <- copyRegularRootFile(source, destination, "tool", "tool", expected) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "changed during copy") {
			t.Fatalf("FIFO replacement error = %v", err)
		}
	case <-time.After(2 * time.Second):
		fd, err := unix.Open(name, unix.O_RDWR|unix.O_NONBLOCK, 0)
		if err != nil {
			t.Fatalf("unblock FIFO: %v", err)
		}
		err = <-done
		_ = unix.Close(fd)
		t.Fatalf("copy blocked opening a substituted FIFO: %v", err)
	}
	if _, err := destination.Lstat("tool"); !os.IsNotExist(err) {
		t.Fatalf("destination created after FIFO replacement: %v", err)
	}
}
