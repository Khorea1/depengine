package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestAddTools(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.toml")
	original := "schema_version = 1\n\n[tools]\nsimple = [\"bat\"] # keep this comment\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	initialInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd := newAddCmd()
	var out, stderr bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&stderr)
	if err := addTools(path, []string{"bat", "ripgrep", "ripgrep", "tool.name"}, true, cmd); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path) // #nosec G304 -- path is under t.TempDir
	if err != nil || string(got) != original {
		t.Fatalf("preview modified schema: %s (%v)", got, err)
	}
	if !strings.Contains(out.String(), "[tools.ripgrep]") {
		t.Fatalf("preview missing tool: %s", out.String())
	}
	if err := addTools(path, []string{"bat", "ripgrep", "ripgrep", "tool.name"}, false, cmd); err != nil {
		t.Fatal(err)
	}
	parsed, err := config.ParseProjectSchema(path, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bat", "ripgrep", "tool.name"} {
		if _, ok := parsed.Tools[name]; !ok {
			t.Fatalf("tool %q missing", name)
		}
	}
	for _, name := range []string{"ripgrep", "tool.name"} {
		if len(parsed.Tools[name].Methods) != 0 {
			t.Errorf("tool %q unexpectedly declares an installation method", name)
		}
	}
	resolved, err := config.ResolveLayers(parsed, nil, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.Schema.Tools["ripgrep"].Methods) != 0 {
		t.Fatal("an identity without a recipe or manifest must remain inert")
	}
	warned := false
	for _, warning := range resolved.Warnings {
		warned = warned || warning.Tool == "ripgrep"
	}
	if !warned {
		t.Fatal("inert identity did not produce a warning")
	}
	catalogRoot := t.TempDir()
	recipe := "recipe_version = 1\n[packages.ripgrep.native]\npkg = \"rg-native\"\n[packages.ripgrep.pip]\npkg = \"rg-pip\"\n"
	if err := os.WriteFile(filepath.Join(catalogRoot, "ripgrep.toml"), []byte(recipe), 0o600); err != nil {
		t.Fatal(err)
	}
	resolved, err = config.ResolveLayers(parsed, nil, config.NewCatalog([]string{catalogRoot}), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved.Schema.Tools["ripgrep"].Methods) != 2 {
		t.Fatalf("recipe candidates were not preserved: %+v", resolved.Schema.Tools["ripgrep"].Methods)
	}
	manifestPath := filepath.Join(t.TempDir(), "manifest.toml")
	if err := os.WriteFile(manifestPath, []byte("schema_version = 1\n[packages]\nripgrep = { pip = \"ripgrep-package\" }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manifest, err := config.ParseManifest(manifestPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err = config.ParseProjectSchema(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err = config.ResolveLayers(parsed, manifest, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	methods := resolved.Schema.Tools["ripgrep"].Methods
	found := false
	for _, method := range methods {
		found = found || (method.Kind == "pip" && method.Config["pkg"] == "ripgrep-package")
	}
	if !found || len(methods) != len(manifest.Tools["ripgrep"].Methods) {
		t.Fatalf("manifest candidates were not preserved: %+v", methods)
	}
	got, err = os.ReadFile(path) // #nosec G304 -- path is under t.TempDir
	if err != nil || !strings.Contains(string(got), "# keep this comment") {
		t.Fatalf("existing comment lost: %s (%v)", got, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != initialInfo.Mode().Perm() {
		t.Fatalf("permissions changed: %v (%v)", info, err)
	}
	if err := addTools(path, []string{"invalid/name"}, false, cmd); err == nil {
		t.Fatal("invalid tool name accepted")
	}
	after, err := os.ReadFile(path) // #nosec G304 -- path is under t.TempDir
	if err != nil || !bytes.Equal(after, got) {
		t.Fatal("invalid input changed schema")
	}
}

func TestAddToolsRejectsInlineToolsTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.toml")
	original := "schema_version = 1\ntools = { bat = {} }\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := addTools(path, []string{"ripgrep"}, false, newAddCmd()); err == nil {
		t.Fatal("accepted an inline table that cannot be extended")
	}
	got, err := os.ReadFile(path) // #nosec G304 -- path is under t.TempDir
	if err != nil || string(got) != original {
		t.Fatalf("schema changed: %s (%v)", got, err)
	}
}
