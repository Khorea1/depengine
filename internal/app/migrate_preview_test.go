package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestMigratePreviewPortableNative(t *testing.T) {
	source := []byte("schema_version = 1\n[tools.demo]\nnative = \"demo-package\"\n")
	output, count, err := previewCandidateMigration("schema.toml", "project", source)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count = %d", count)
	}
	schema, err := config.ParseProjectSchemaBytes("schema.toml", output, nil)
	if err != nil {
		t.Fatal(err)
	}
	selected := config.SelectMethods(schema.Tools["demo"], []string{"go", "native"}, "native")
	if len(selected) != 1 || selected[0].Kind != "native" || selected[0].Config["pkg"] != "demo-package" {
		t.Fatalf("selected = %+v", selected)
	}
}

func TestMigratePreviewRejectsUnsupported(t *testing.T) {
	for _, declaration := range []string{
		"method_only = [\"native\"]\nnative = \"demo\" # retain this comment",
	} {
		_, _, err := previewCandidateMigration("schema.toml", "project", []byte("schema_version = 1\n[tools.demo]\n"+declaration+"\n"))
		if err == nil {
			t.Fatalf("accepted %s", declaration)
		}
		if strings.Contains(err.Error(), "{os}") {
			t.Fatalf("error leaked input: %v", err)
		}
	}
}
func TestMigratePreviewPreservesShorthandInference(t *testing.T) {
	source := []byte("schema_version=1\n[tools.demo]\nmethod_only=[\"native\"]\ngo=\"example.org/demo\"\n")
	output, _, err := previewCandidateMigration("schema.toml", "project", source)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := config.ParseProjectSchemaBytes("schema.toml", output, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range schema.Tools["demo"].Methods {
		if method.Kind == "native" && method.Inferred && method.Config["pkg"] == "demo" {
			return
		}
	}
	t.Fatal("inferred native candidate was lost")
}

func TestMigratePreviewNativeOverridesAndMetadata(t *testing.T) {
	source := []byte("schema_version=1\n[tools.demo]\ndescription=\"example\"\nnative={pkg=\"{os}\", pkg_overrides={apt=\"other\"}, when={os=[\"linux\"]}}\n")
	output, _, err := previewCandidateMigration("schema.toml", "project", source)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := config.ParseProjectSchemaBytes("schema.toml", output, nil)
	if err != nil {
		t.Fatal(err)
	}
	tool := schema.Tools["demo"]
	if tool.Description != "example" || len(tool.Methods) != 1 || tool.Methods[0].Config["pkg"] != "{os}" || tool.Methods[0].When == nil {
		t.Fatalf("migration lost tool metadata or candidate condition: %+v", tool)
	}
	overrides, ok := tool.Methods[0].Config["pkg_overrides"].(map[string]any)
	if !ok || overrides["apt"] != "other" {
		t.Fatalf("migration lost package overrides: %v", overrides)
	}
}

func TestMigratePreviewRetainsUnselectedExplicitCandidate(t *testing.T) {
	source := []byte("schema_version=1\n[tools.demo]\nmethod_only=[\"native\"]\nnative=\"demo\"\ncargo={pkg=\"example\", when={os=[\"linux\"]}}\n")
	output, _, err := previewCandidateMigration("schema.toml", "project", source)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := config.ParseProjectSchemaBytes("schema.toml", output, nil)
	if err != nil {
		t.Fatal(err)
	}
	tool := schema.Tools["demo"]
	selected := config.SelectMethods(tool, schema.Defaults.MethodOrder, "apt")
	if len(selected) != 1 || selected[0].Kind != "native" {
		t.Fatalf("unexpected selection: %+v", selected)
	}
	for _, method := range tool.Methods {
		if method.Kind == "cargo" && method.Config["pkg"] == "example" && method.When != nil {
			return
		}
	}
	t.Fatal("unselected candidate was lost")
}

func TestMigratePreviewRejectsHostDependentOrder(t *testing.T) {
	source := []byte("schema_version=1\n[tools.demo]\ngo=\"example.org/demo\"\n")
	if _, _, err := previewCandidateMigration("schema.toml", "project", source); err == nil {
		t.Fatal("accepted an order that varies with the native manager")
	}
}

func TestMigratePreviewVersionedCandidate(t *testing.T) {
	source := []byte("schema_version=1\n[tools.demo]\nversion=\"1.2.3\"\ncargo={pkg=\"demo\"}\n")
	output, _, err := previewCandidateMigration("schema.toml", "project", source)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := config.ParseProjectSchemaBytes("schema.toml", output, nil)
	if err != nil {
		t.Fatal(err)
	}
	methods := config.SelectMethods(schema.Tools["demo"], schema.Defaults.MethodOrder, "native")
	if len(methods) != 1 || methods[0].Config["version"] != "1.2.3" {
		t.Fatalf("version obligation lost: %+v", methods)
	}
}

func TestMigratePreviewPreservesSimpleTools(t *testing.T) {
	source := []byte("schema_version=1\n[tools]\nsimple=[\"demo\"]\n")
	output, count, err := previewCandidateMigration("schema.toml", "project", source)
	if err != nil {
		t.Fatal(err)
	}
	schema, err := config.ParseProjectSchemaBytes("schema.toml", output, nil)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 || !schema.Tools["demo"].IsSimple || !schema.Tools["demo"].Methods[0].Inferred {
		t.Fatal("simple tool identity changed")
	}
}

func TestMigratePreviewPreservesHeaderAndHashInValue(t *testing.T) {
	source := []byte("# project header\nschema_version=1\n[tools.demo]\nnative=\"package#variant\"\n")
	output, _, err := previewCandidateMigration("schema.toml", "project", source)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(output, []byte("# project header\n")) {
		t.Fatal("leading comment was lost")
	}
	schema, err := config.ParseProjectSchemaBytes("schema.toml", output, nil)
	if err != nil {
		t.Fatal(err)
	}
	if schema.Tools["demo"].Methods[0].Config["pkg"] != "package#variant" {
		t.Fatal("hash in value was changed")
	}
}

func TestMigratePreviewPreservesInternalComments(t *testing.T) {
	source := []byte("# header\nschema_version=1 # version\n[tools.demo] # tool\n# package rationale\nnative=\"demo\" # inline\n")
	output, _, err := previewCandidateMigration("schema.toml", "project", source)
	if err != nil {
		t.Fatal(err)
	}
	line := []byte("candidate_order = [{ kind = 'native' }]\n")
	if !bytes.Contains(output, line) || !bytes.Equal(bytes.Replace(output, line, nil, 1), source) {
		t.Fatalf("original declaration was not preserved: %s", output)
	}
}

func TestMigratePreviewPreservesCommentedControlCharacterLabel(t *testing.T) {
	source := []byte("schema_version=1\n[tools.demo]\n\"odd\\u0001label\" = {kind=\"cargo\", pkg=\"demo\"} # keep\n")
	output, _, err := previewCandidateMigration("schema.toml", "project", source)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(output, []byte("# keep")) || bytes.Contains(output, []byte(`\x01`)) {
		t.Fatalf("comment or TOML escaping was not preserved: %q", output)
	}
	schema, err := config.ParseProjectSchemaBytes("schema.toml", output, nil)
	if err != nil {
		t.Fatal(err)
	}
	selected := config.SelectMethods(schema.Tools["demo"], nil, "native")
	if len(selected) != 1 || selected[0].Label != "odd\x01label" {
		t.Fatalf("selected candidates = %+v", selected)
	}
}

func TestMigratePreviewManifestAndRecipe(t *testing.T) {
	for _, item := range []struct {
		kind, version string
		parse         func(string, []byte, map[string]string) (*config.Schema, error)
	}{
		{"manifest", "schema_version", config.ParseManifestBytes},
		{"recipe", "recipe_version", config.ParseRecipeBytes},
	} {
		t.Run(item.kind, func(t *testing.T) {
			input := []byte(item.version + " = 1\n[packages.demo]\nnative = \"demo\"\n")
			output, _, err := previewCandidateMigration("demo.toml", item.kind, input)
			if err != nil {
				t.Fatal(err)
			}
			schema, err := item.parse("demo.toml", output, nil)
			if err != nil {
				t.Fatal(err)
			}
			selected := config.SelectMethods(schema.Tools["demo"], nil, "native")
			if len(selected) != 1 || selected[0].Config["pkg"] != "demo" {
				t.Fatalf("selected = %+v", selected)
			}
		})
	}
}

func TestMigratePreviewManifestLayerComparison(t *testing.T) {
	project := []byte("schema_version=1\n[tools.demo]\n")
	manifest := []byte("schema_version=1\n[packages.demo]\nnative=\"demo\"\n")
	output, _, err := previewCandidateMigration("manifest.toml", "manifest", manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := verifyIdentityProjectMigration("project.toml", project, "manifest.toml", manifest, output); err != nil {
		t.Fatal(err)
	}
	changedProject := []byte("schema_version=1\n[tools.demo]\nnative=\"other\"\nmethod_only=[\"native\"]\n")
	if err := verifyIdentityProjectMigration("project.toml", changedProject, "manifest.toml", manifest, output); err != nil {
		t.Fatalf("equivalent project override was rejected: %v", err)
	}
	additionalMethod := []byte("schema_version=1\n[tools.demo]\ncargo={pkg=\"demo\"}\n")
	if err := verifyIdentityProjectMigration("project.toml", additionalMethod, "manifest.toml", manifest, output); err == nil {
		t.Fatal("accepted a project fallback excluded by migrated order")
	}
}

func TestMigratePreviewManifestWithProjectMetadata(t *testing.T) {
	dir := t.TempDir()
	projectPath := filepath.Join(dir, "project.toml")
	manifestPath := filepath.Join(dir, "manifest.toml")
	project := []byte("schema_version=1\n[defaults]\nmanager=\"native\"\n[tools.demo]\n# Project comment stays in the original file.\ndescription=\"project description\"\nrequires=[\"dependency\"]\n[tools.dependency]\n")
	manifest := []byte("# manifest header\nschema_version=1\n[packages.demo]\nnative=\"demo-package\"\n[packages.unused]\nnative=\"unused-package\"\n")
	if err := os.WriteFile(projectPath, project, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, manifest, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := newMigratePreviewCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--file", manifestPath, "--kind", "manifest", "--project", projectPath, "--no-catalog"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(stdout.Bytes(), []byte("# manifest header\n")) {
		t.Fatal("manifest header was lost")
	}
	if err := verifyIdentityProjectMigration(projectPath, project, manifestPath, manifest, stdout.Bytes()); err != nil {
		t.Fatal(err)
	}
	afterProject, err := os.ReadFile(projectPath) // #nosec G304 -- path is inside the test's temporary directory
	if err != nil || !bytes.Equal(afterProject, project) {
		t.Fatal("project file was modified")
	}
	afterManifest, err := os.ReadFile(manifestPath) // #nosec G304 -- path is inside the test's temporary directory
	if err != nil || !bytes.Equal(afterManifest, manifest) {
		t.Fatal("manifest file was modified")
	}
}

func TestMigratePreviewManifestWithCatalog(t *testing.T) {
	dir := t.TempDir()
	projectPath := filepath.Join(dir, "project.toml")
	manifestPath := filepath.Join(dir, "manifest.toml")
	recipePath := filepath.Join(dir, "demo.toml")
	for path, data := range map[string]string{
		projectPath:  "schema_version=1\n[tools.demo]\n",
		manifestPath: "schema_version=1\n[packages.demo]\nnative=\"demo\"\n",
		recipePath:   "recipe_version=1\n[packages.demo]\ndescription=\"catalog metadata\"\n",
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := newMigratePreviewCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--file", manifestPath, "--kind", "manifest", "--project", projectPath, "--catalog", dir})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ParseManifestBytes(manifestPath, stdout.Bytes(), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recipePath, []byte("recipe_version=1\n[packages.demo]\nnative=\"catalog-demo\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd = newMigratePreviewCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"--file", manifestPath, "--kind", "manifest", "--project", projectPath, "--catalog", dir})
	if err := cmd.Execute(); err == nil {
		t.Fatal("accepted changed catalog candidate provenance")
	}
}

func TestMigratePreviewCLIReportsRedactedEffectiveDiff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema.toml")
	if err := os.WriteFile(path, []byte("schema_version=1\n[tools.demo]\nnative=\"sensitive-package\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := newMigratePreviewCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--file", path, "--isolated"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ParseProjectSchemaBytes(path, stdout.Bytes(), nil); err != nil {
		t.Fatalf("stdout is not usable TOML: %v", err)
	}
	text := stderr.String()
	if strings.Contains(text, "sensitive-package") || !strings.Contains(text, "config.pkg: unchanged (<redacted>)") || !strings.Contains(text, "closed identity order") {
		t.Fatalf("unexpected effective diff: %s", text)
	}
}
