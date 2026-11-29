package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/state"
)

// Exercise the CLI and real adapter with an isolated mise command double.
// This proves delegation and bookkeeping, not upstream registry verification.
func TestUpdateMiseAquaDelegationLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX command double")
	}
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(key, filepath.Join(home, key))
	}
	bin := filepath.Join(home, "bin")
	if err := os.Mkdir(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	inventory := filepath.Join(home, "inventory")
	calls := filepath.Join(home, "calls")
	t.Setenv("TEST_MISE_INVENTORY", inventory)
	t.Setenv("TEST_MISE_CALLS", calls)
	const script = `#!/bin/sh
printf '%s\n' "$*" >> "$TEST_MISE_CALLS"
case "$*" in
  'ls aqua:owner/demo --installed --json')
    if [ -f "$TEST_MISE_INVENTORY" ]; then
      printf '%s\n' '[{"version":"1.2.3","installed":true}]'
    else
      printf '%s\n' '[]'
    fi ;;
  'install aqua:owner/demo@1.2.3')
    : > "$TEST_MISE_INVENTORY" ;;
  'uninstall aqua:owner/demo@1.2.3')
    rm "$TEST_MISE_INVENTORY" ;;
  *) exit 97 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "mise"), []byte(script), 0o700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatal(err)
	}
	schemaPath := writeUpdateTestSchema(t, t.TempDir(), `schema_version = 1
[tools.demo]
method_only = ["asdf"]
tags = ["dev"]
asdf = { pkg = "owner/demo", backend = "aqua", version = "1.2.3" }
`)
	runTestUpdate(t, schemaPath, "")
	runTestUpdate(t, schemaPath, "dev")
	lockPath := lock.DefaultPath(schemaPath)
	lk, err := lock.Load(lockPath)
	if err != nil || lk == nil || lk.Version != lock.CurrentVersion {
		t.Fatalf("lock = %+v, %v", lk, err)
	}
	document, err := lk.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := document.EntryForTool("demo")
	if !ok || entry.Stability != plan.LockImmutable || entry.Identity.Version != "1.2.3" || entry.Identity.Package != "owner/demo" || entry.Identity.Source != "aqua" || entry.RequestedIntent == nil || entry.RequestedIntent.Value != "1.2.3" {
		t.Fatalf("unexpected delegated entry: %+v", entry)
	}
	if _, err := os.Stat(inventory); !os.IsNotExist(err) {
		t.Fatalf("update mutated the mise inventory: %v", err)
	}
	before, err := os.ReadFile(lockPath) // #nosec G304 -- test-owned lock path.
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := installFrozen(t, schemaPath); err != nil {
			t.Fatalf("frozen delegated install: %v", err)
		}
	}
	st, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if tracked, ok := st.Tools["demo"]; !ok || tracked.MethodKind != "asdf" || tracked.Version != "1.2.3" {
		t.Fatalf("tracked delegated installation = %+v", tracked)
	}
	cmd := newRemoveCmd()
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetArgs([]string{"demo", "--schema", schemaPath, "--quiet"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("remove delegated install: %v", err)
	}
	if _, err := os.Stat(inventory); !os.IsNotExist(err) {
		t.Fatalf("remove did not clear mise inventory: %v", err)
	}
	st, err = state.Load()
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := st.Tools["demo"]; exists {
		t.Fatal("removed tool is still tracked")
	}
	after, err := os.ReadFile(lockPath) // #nosec G304 -- test-owned lock path.
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("lifecycle changed the lock: %v", err)
	}
	trace, err := os.ReadFile(calls) // #nosec G304 -- test-owned command trace.
	if err != nil {
		t.Fatal(err)
	}
	installs, removes := 0, 0
	for _, call := range strings.Split(strings.TrimSpace(string(trace)), "\n") {
		switch call {
		case "ls aqua:owner/demo --installed --json":
		case "install aqua:owner/demo@1.2.3":
			installs++
		case "uninstall aqua:owner/demo@1.2.3":
			removes++
		default:
			t.Fatalf("unexpected mise command: %q", call)
		}
	}
	if installs != 1 || removes != 1 {
		t.Fatalf("expected one install and one remove: %s", trace)
	}
}
