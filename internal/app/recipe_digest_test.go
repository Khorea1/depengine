package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/lock"
)

func writeCatalogRecipe(t *testing.T, root, name, body string) {
	t.Helper()
	path := filepath.Join(root, name+".toml")
	if !strings.HasPrefix(body, "recipe_version") {
		body = "recipe_version = 1\n" + body
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func catalogRecipeBody(url, checksum string) string {
	return "[packages.%s]\nmethod_only = [\"http\"]\n[packages.%s.http]\nurl = \"" + url + "\"\nchecksum = \"" + checksum + "\"\n"
}

// A changed catalog recipe requires a full refresh even if its method
// slot and package-source list have not changed.
func TestRunUpdateProfileRejectsRetainedRecipeDrift(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	dir := t.TempDir()
	catalogRoot := filepath.Join(dir, "catalog")
	if err := os.Mkdir(catalogRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	oldChecksum := "sha256:" + strings.Repeat("a", 64)
	newChecksum := "sha256:" + strings.Repeat("b", 64)
	profiledChecksum := "sha256:" + strings.Repeat("c", 64)

	writeCatalogRecipe(t, catalogRoot, "profiled", strings.ReplaceAll(catalogRecipeBody("https://example.com/profiled", profiledChecksum), "%s", "profiled"))
	writeCatalogRecipe(t, catalogRoot, "outside", strings.ReplaceAll(catalogRecipeBody("https://example.com/outside-v1", oldChecksum), "%s", "outside"))

	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n[tools.profiled]\ntags = [\"dev\"]\n\n[tools.outside]\ntags = [\"other\"]\n")

	catalog := config.NewCatalog([]string{catalogRoot})
	oldRecipe, err := catalog.Lookup("outside")
	if err != nil {
		t.Fatal(err)
	}
	profiledRecipe, err := catalog.Lookup("profiled")
	if err != nil {
		t.Fatal(err)
	}
	profile, manifest, lockFlag := "", "", ""
	noManifest, frozen, dryRun, verbose, quiet := true, false, false, false, false
	opts := updateOptions{schema: &schemaPath, manifest: &manifest, noManifest: &noManifest, lock: &lockFlag, profile: &profile, frozen: &frozen, dryRun: &dryRun, verbose: &verbose, quiet: &quiet, json: new(bool), prune: new(bool), catalog: catalog}
	refresh := func() error { return runUpdate(context.Background(), opts) }
	if err := refresh(); err != nil {
		t.Fatalf("initial update: %v", err)
	}
	lockPath := lock.DefaultPath(schemaPath)
	before, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil {
		t.Fatal(err)
	}
	writeCatalogRecipe(t, catalogRoot, "outside", strings.ReplaceAll(catalogRecipeBody("https://example.com/outside-v2", newChecksum), "%s", "outside"))
	profile = "dev"
	if err := refresh(); err == nil {
		t.Fatal("profile accepted stale recipe")
	}
	after, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("profile changed lock on recipe drift: %v", err)
	}
	profile = ""
	if err := refresh(); err != nil {
		t.Fatalf("full update after recipe change: %v", err)
	}

	got, err := lock.Load(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Version != lock.CurrentVersion {
		t.Fatalf("lock = %#v, want v%d", got, lock.CurrentVersion)
	}
	newRecipe, err := catalog.Lookup("outside")
	if err != nil {
		t.Fatal(err)
	}
	if newRecipe.Digest == oldRecipe.Digest {
		t.Fatal("test fixture did not change the recipe digest")
	}
	if got.RecipeDigest["outside"] != newRecipe.Digest {
		t.Fatalf("outside recipe digest = %q, want refreshed %q", got.RecipeDigest["outside"], newRecipe.Digest)
	}
	if got.RecipeDigest["profiled"] != profiledRecipe.Digest {
		t.Fatalf("profiled recipe digest = %q, want unchanged %q", got.RecipeDigest["profiled"], profiledRecipe.Digest)
	}
	projection, err := got.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	entry, ok := projection.EntryForTool("outside")
	if !ok {
		t.Fatal("outside entry missing from refreshed projection")
	}
	if len(entry.Identity.Artifacts) != 1 || entry.Identity.Artifacts[0].URL != "https://example.com/outside-v2" {
		t.Fatalf("outside artifacts = %#v, want the new recipe URL", entry.Identity.Artifacts)
	}
}
