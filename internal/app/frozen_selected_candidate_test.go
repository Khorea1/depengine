package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

func TestUniversalLockFrozenSelectedCandidate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses POSIX executables")
	}
	root := t.TempDir()
	marker := filepath.Join(root, "probed")
	for name, script := range map[string]string{
		"cargo": "#!/bin/sh\nexit 0\n",
		"go":    "#!/bin/sh\necho probed >> \"$PROBE_MARKER\"\nexit 1\n",
		"npm":   "#!/bin/sh\necho probed >> \"$PROBE_MARKER\"\nexit 1\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(script), 0o700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", root)
	t.Setenv("PROBE_MARKER", marker)
	facts := &platform.Facts{DistroID: "linuxmint", OS: "linux", TargetArch: "x86_64"}
	schema := &config.Schema{Tools: map[string]*config.Tool{
		"foreign": {Name: "foreign", MethodOnly: []string{"go"}, Methods: []*config.MethodCandidate{
			{Kind: "go", Config: map[string]any{"pkg": "example.test/foreign"}, When: &config.Condition{DistroFamily: []string{"arch"}}},
			{Kind: "npm", Config: map[string]any{"pkg": "foreign", "version": "1.2.3"}},
		}},
		"portable": {Name: "portable", Methods: []*config.MethodCandidate{
			{Kind: "cargo", Config: map[string]any{"pkg": "portable", "version": "1.2.3"}},
		}},
	}}
	methods, sources, err := lock.SnapshotIntentMetadata(schema)
	if err != nil {
		t.Fatal(err)
	}
	document, err := resolveUniversalLockDocument(context.Background(), universalLockInput{schema: schema, clan: "debian", facts: facts, schemaPath: filepath.Join(root, "schema.toml"), logger: slog.New(slog.NewTextHandler(io.Discard, nil)), previous: nil, previousDocument: plan.LockDocument{}, expectedTools: universalLockCoverageNames(schema.Tools), methodsHash: methods})
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Entries) != 1 || document.Entries[0].Tool.Name != "portable" {
		t.Fatalf("unexpected projection: %+v", document.Entries)
	}
	frozen, err := lock.NewUniversal(document, methods, sources)
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.ValidateFrozenForHost(schema, frozen, facts, lockCoverageSelector(schema, facts)); err != nil {
		t.Fatal(err)
	}
	probe := &run.FakeRunner{}
	executor := exec.New()
	exec.WithFacts(facts)(executor)
	exec.WithRunner(probe)(executor)
	if _, err := executor.ResolveLockCandidate(context.Background(), schema.Tools["foreign"], "debian"); !errors.Is(err, exec.ErrToolNotApplicable) {
		t.Fatalf("inapplicable candidate: %v", err)
	}
	if len(probe.Calls) != 0 {
		t.Fatalf("inapplicable candidate was probed: %+v", probe.Calls)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("inapplicable or excluded candidate was probed: %v", err)
	}
	if err := lock.ValidateFrozen(schema, frozen); err == nil {
		t.Fatal("strict validation accepted missing tool")
	}
	if err := os.Remove(filepath.Join(root, "go")); err != nil {
		t.Fatal(err)
	}
	schema.Tools["foreign"].Methods[0].When = nil
	if _, err := resolveUniversalLockDocument(context.Background(), universalLockInput{schema: schema, clan: "debian", facts: facts, schemaPath: filepath.Join(root, "schema.toml"), logger: slog.New(slog.NewTextHandler(io.Discard, nil)), previous: nil, previousDocument: plan.LockDocument{}, expectedTools: universalLockCoverageNames(schema.Tools), methodsHash: methods}); err == nil {
		t.Fatal("lock resolution accepted an unavailable required adapter")
	}
}
