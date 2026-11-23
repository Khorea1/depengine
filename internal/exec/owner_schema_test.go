package exec

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	depstate "github.com/Khorea1/depengine/internal/state"
)

func TestInstalledToolRecordsOwnerSchemaAndObservationPreservesIt(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	installer := New()
	installer.schemaPath = filepath.Join(t.TempDir(), "project-a", "schema.toml")
	schema := &config.Schema{Tools: map[string]*config.Tool{"demo": {Name: "demo"}}}
	installed := ToolResult{Tool: "demo", Status: StatusInstalled, Method: "npm", MethodKind: "npm", InstallCommitted: true, Config: map[string]any{"pkg": "demo"}}
	if err := installer.writeState(context.Background(), schema, &ExecReport{Tools: []ToolResult{installed}}); err != nil {
		t.Fatal(err)
	}
	stored, err := depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := depstate.CanonicalSchemaPath(installer.schemaPath)
	if got := stored.Tools["demo"].OwnerSchemaPath; got != want {
		t.Fatalf("owner = %q, want %q", got, want)
	}

	// A different project observing the same satisfied tool must not rewrite
	// the provenance: only a real installation or commit creates an owner.
	observer := New()
	observer.schemaPath = filepath.Join(t.TempDir(), "project-b", "schema.toml")
	already := ToolResult{Tool: "demo", Status: StatusAlready, Method: "npm", MethodKind: "npm", Config: map[string]any{"pkg": "demo"}}
	if err := observer.writeState(context.Background(), schema, &ExecReport{Tools: []ToolResult{already}}); err != nil {
		t.Fatal(err)
	}
	stored, err = depstate.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := stored.Tools["demo"].OwnerSchemaPath; got != want {
		t.Fatalf("observation rewrote owner: %q, want %q", got, want)
	}
	if stored.Tools["demo"].ObservedOnly {
		t.Fatal("already-managed tool was demoted by an observation")
	}
}
