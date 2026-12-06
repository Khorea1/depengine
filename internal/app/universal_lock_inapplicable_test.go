package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
)

// A tool that declares no method applicable to the target is omitted from the
// projection and from coverage, matching how install skips it. Without this,
// one Arch-only tool makes `update` fail on every other distribution.
func TestResolveUniversalLockDocumentOmitsInapplicableTools(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cargo := filepath.Join(binDir, "cargo")
	if err := os.WriteFile(cargo, []byte("#!/bin/sh\nif [ \"$*\" = \"install --list\" ]; then exit 0; fi\nexit 1\n"), 0o700); err != nil { // #nosec G306 -- executable test fixture requires owner execute permission.
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	schemaPath := filepath.Join(root, "schema.toml")
	const schemaText = `schema_version = 1

[tools.portable]
method_only = ["cargo"]

[tools.portable.cargo]
pkg = "portable"
version = "1.2.3"

[tools.arch-only]
method_only = ["cargo"]

[tools.arch-only.cargo]
pkg = "arch-only"
version = "1.2.3"
when = { distro_family = ["arch"] }
`
	if err := os.WriteFile(schemaPath, []byte(schemaText), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := config.ParseProjectSchema(schemaPath, nil)
	if err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	document, err := resolveUniversalLockDocument(context.Background(), universalLockInput{schema: schema, clan: "macos", facts: nil, schemaPath: schemaPath, logger: logger, previous: nil, previousDocument: plan.LockDocument{}, expectedTools: universalLockCoverageNames(schema.Tools), methodsHash: nil})
	if err != nil {
		t.Fatalf("resolve universal lock: %v", err)
	}

	if len(document.Entries) != 1 {
		t.Fatalf("projection entries = %d, want only the applicable tool: %+v", len(document.Entries), document.Entries)
	}
	if name := document.Entries[0].Tool.Name; name != "portable" {
		t.Fatalf("projection tool = %q, want %q", name, "portable")
	}
}
