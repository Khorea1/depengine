//go:build unix

package privatepath

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// isolateTempRoot points os.TempDir at a test-owned directory so the stable
// per-user root can be created and removed without touching the real one.
func isolateTempRoot(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	return dir
}

func TestTempRootPathUsesPerUserDirectory(t *testing.T) {
	dir := isolateTempRoot(t)

	want := filepath.Join(dir, fmt.Sprintf("depengine-%d", os.Getuid()))
	if got := TempRootPath(); got != want {
		t.Fatalf("TempRootPath() = %q, want %q", got, want)
	}
}

func TestTempRootPathRejectsRelativeTempDir(t *testing.T) {
	t.Setenv("TMPDIR", "relative-temp")

	if got := TempRootPath(); got != "" {
		t.Fatalf("TempRootPath() = %q for relative TMPDIR, want empty", got)
	}
}

func TestTempRootCreatesPrivateDirectory(t *testing.T) {
	isolateTempRoot(t)

	path, err := TempRoot()
	if err != nil {
		t.Fatalf("TempRoot() error = %v", err)
	}
	if !IsPrivateDir(path) {
		t.Fatalf("TempRoot() = %q, want a private directory", path)
	}
}

func TestEnsurePrivateDirCreatesNestedPrivateDirectory(t *testing.T) {
	isolateTempRoot(t)

	path := filepath.Join(TempRootPath(), "a", "b")
	if err := EnsurePrivateDir(path); err != nil {
		t.Fatalf("EnsurePrivateDir() error = %v", err)
	}
	if !IsPrivateDir(path) {
		t.Fatalf("EnsurePrivateDir() = %q, want a private directory", path)
	}
}

func TestEnsurePrivateDirRejectsRegularFile(t *testing.T) {
	dir := isolateTempRoot(t)
	file := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := EnsurePrivateDir(file); err == nil {
		t.Fatalf("EnsurePrivateDir(%q) = nil, want an error for a regular file", file)
	}
}

func TestEnsurePrivateDirRejectsSymlink(t *testing.T) {
	dir := isolateTempRoot(t)
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	if err := EnsurePrivateDir(link); err == nil {
		t.Fatalf("EnsurePrivateDir(%q) = nil, want an error for a symlink", link)
	}
}

func TestEnsurePrivateDirRepairsPermissiveMode(t *testing.T) {
	dir := isolateTempRoot(t)
	target := filepath.Join(dir, "permissive")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0o755); err != nil { // #nosec G302 -- deliberately permissive mode to exercise repair.
		t.Fatal(err)
	}

	if err := EnsurePrivateDir(target); err != nil {
		t.Fatalf("EnsurePrivateDir() error = %v", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Fatalf("mode after EnsurePrivateDir = %o, want 700", got)
	}
}

func TestIsPrivateDir(t *testing.T) {
	dir := t.TempDir()
	private := filepath.Join(dir, "private")
	if err := os.Mkdir(private, 0o700); err != nil {
		t.Fatal(err)
	}
	permissive := filepath.Join(dir, "permissive")
	if err := os.Mkdir(permissive, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(permissive, 0o755); err != nil { // #nosec G302 -- deliberately permissive mode to exercise rejection.
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}

	if !IsPrivateDir(private) {
		t.Fatalf("IsPrivateDir(%q) = false, want true", private)
	}
	if IsPrivateDir(permissive) {
		t.Fatalf("IsPrivateDir(%q) = true for group/other-accessible directory", permissive)
	}
	if IsPrivateDir(link) {
		t.Fatalf("IsPrivateDir(%q) = true for a symlink", link)
	}
}

func TestIsPrivateFile(t *testing.T) {
	dir := t.TempDir()
	private := filepath.Join(dir, "private")
	if err := os.WriteFile(private, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	permissive := filepath.Join(dir, "permissive")
	if err := os.WriteFile(permissive, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(permissive, 0o644); err != nil { // #nosec G302 -- deliberately permissive mode to exercise rejection.
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}

	if !IsPrivateFile(private) {
		t.Fatalf("IsPrivateFile(%q) = false, want true", private)
	}
	if IsPrivateFile(permissive) {
		t.Fatalf("IsPrivateFile(%q) = true for group/other-accessible file", permissive)
	}
	if IsPrivateFile(link) {
		t.Fatalf("IsPrivateFile(%q) = true for a symlink", link)
	}
}
