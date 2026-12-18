package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
)

func writeExecutableFixture(t testing.TB, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o700); err != nil { //nolint:gosec // executable test fixture, not production data
		t.Fatal(err)
	}
}

// A native-only schema cannot expose concrete versions. Its v2 entry must be
// delegated: complete coverage without pretending the package name is a pin,
// and reinstall re-executes the declared method.
func TestRunUpdateWritesDelegatedEntryForNativeOnlySchema(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake native manager fixture is a POSIX shell script")
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("FAKE_PACMAN_INSTALLED", filepath.Join(dir, "installed"))
	mutationLog := filepath.Join(dir, "mutations")
	t.Setenv("FAKE_PACMAN_LOG", mutationLog)

	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	pacman := filepath.Join(binDir, "pacman")
	writeExecutableFixture(t, pacman, `#!/bin/sh
case "$1" in
  -Si) exit 0 ;;
  -Qi) test -f "$FAKE_PACMAN_INSTALLED" ;;
  -S)
    [ "$*" = "-S --noconfirm --needed zsh" ] || exit 91
    printf '%s\n' "$*" >> "$FAKE_PACMAN_LOG"
    : > "$FAKE_PACMAN_INSTALLED"
    ;;
  *) exit 92 ;;
esac
`)
	// Use the fixture's sudo, independent of any cached host elevator.
	run.OverrideElevation("sudo")
	t.Cleanup(func() { run.OverrideElevation("") })
	writeExecutableFixture(t, filepath.Join(binDir, "sudo"), `#!/bin/sh
case "$1" in -v) exit 0 ;; -n) shift ;; esac
[ "$1" = pacman ] || exit 91
exec "$@"
`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	detector := filepath.Join(dir, "detect.sh")
	writeExecutableFixture(t, detector, `#!/bin/sh
cat <<'EOF'
{"target_arch":"x86_64","distro_id":"arch","distro_name":"Arch Linux","distro_version":"2026.09","distro_id_like":"","target_family":"unix","detection_method":"os-release","confidence":"high","is_wsl":false,"is_container":false,"is_android":false}
EOF
`)
	t.Setenv("DEPENGINE_DETECT_SCRIPT", detector)

	schemaPath := writeUpdateTestSchema(t, dir, `schema_version = 1

[tools.zsh]
method_only = ["native"]

[tools.zsh.native]
pkg = "zsh"
`)

	if err := runTestUpdateResult(t, schemaPath, ""); err != nil {
		t.Fatalf("runUpdate native-only schema: %v", err)
	}

	got, err := lock.Load(lock.DefaultPath(schemaPath))
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("runUpdate did not write a lock")
	}
	if got.Version != lock.CurrentVersion {
		t.Fatalf("lock version = %d, want %d", got.Version, lock.CurrentVersion)
	}
	document, err := got.ProjectionDocument()
	if err != nil {
		t.Fatalf("ProjectionDocument() error: %v", err)
	}
	entry, ok := document.EntryForTool("zsh")
	if !ok {
		t.Fatal("projection does not contain zsh")
	}
	if entry.Stability != plan.LockDelegated {
		t.Fatalf("stability = %q, want delegated", entry.Stability)
	}
	if entry.Identity.Package != "zsh" {
		t.Fatalf("package = %q, want zsh", entry.Identity.Package)
	}
	if entry.Identity.Version != "" || entry.Identity.Revision != "" || entry.Identity.Digest != "" {
		t.Fatalf("delegated entry carries concrete identity: %+v", entry.Identity)
	}
	if err := entry.RequireImmutable(); err == nil {
		t.Fatal("RequireImmutable() accepted a delegated entry")
	}

	intent := plan.New("zsh", "native", true)
	intent.Identity.Package = "zsh"
	pinned, err := document.PinnedPlanFor(intent)
	if err != nil {
		t.Fatalf("PinnedPlanFor() error: %v", err)
	}
	if !pinned.LockDelegated {
		t.Fatal("PinnedPlanFor() did not preserve the delegated declaration")
	}
	before, err := os.ReadFile(lock.DefaultPath(schemaPath))
	if err != nil {
		t.Fatal(err)
	}
	if err := runFrozenInstallDryRun(t, schemaPath, ""); err != nil {
		t.Fatalf("frozen delegated install: %v", err)
	}
	runFrozenInstall := func() error {
		cmd := newInstallCmd()
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		for _, pair := range [][2]string{{"schema", schemaPath}, {"no-manifest", "true"}, {"no-catalog", "true"}, {"frozen-lockfile", "true"}} {
			if err := cmd.Flags().Set(pair[0], pair[1]); err != nil {
				t.Fatal(err)
			}
		}
		return cmd.ExecuteContext(context.Background())
	}
	if err := os.WriteFile(schemaPath, []byte("schema_version = 1\n[tools.zsh]\nmethod_only = [\"native\"]\n[tools.zsh.native]\npkg = \"other\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runFrozenInstall(); err == nil {
		t.Fatal("real frozen install accepted a changed delegated package")
	}
	if _, err := os.Stat(mutationLog); !os.IsNotExist(err) {
		t.Fatalf("changed package ran an install: %v", err)
	}
	if err := os.WriteFile(schemaPath, []byte("schema_version = 1\n[tools.zsh]\nmethod_only = [\"native\"]\n[tools.zsh.native]\npkg = \"zsh\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runFrozenInstall(); err != nil {
		t.Fatalf("real frozen delegated install: %v", err)
	}
	mutations, err := os.ReadFile(mutationLog) //nolint:gosec // path is inside t.TempDir
	if err != nil || string(mutations) != "-S --noconfirm --needed zsh\n" {
		t.Fatalf("install mutations = %q, error = %v", mutations, err)
	}
	after, err := os.ReadFile(lock.DefaultPath(schemaPath))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("frozen dry run changed the lock")
	}
}
