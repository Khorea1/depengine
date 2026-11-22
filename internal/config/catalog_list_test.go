package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCatalogListSortedAndShadowed(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	writeRecipe(t, first, "zed", "[packages.zed.native]\npkg = \"zed\"\n")
	win := writeRecipe(t, first, "golang", "[packages.golang.native]\npkg = \"first\"\n")
	writeRecipe(t, second, "alpha", "[packages.alpha.native]\npkg = \"alpha\"\n")
	writeRecipe(t, second, "golang", "[packages.golang.native]\npkg = \"second\"\n")

	cat := NewCatalogWithBuiltins([]string{first, second})
	entries, err := cat.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("List() returned %d recipes: %+v", len(entries), entries)
	}
	if entries[0].Name != "alpha" || entries[0].RootIndex != 1 ||
		entries[1].Name != "golang" || entries[1].Path != win || entries[1].RootIndex != 0 ||
		entries[2].Name != "zed" || entries[2].RootIndex != 0 {
		t.Fatalf("unexpected order or precedence: %+v", entries)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Digest, "sha256:") || len(entry.Digest) != len("sha256:")+64 {
			t.Errorf("%s has invalid digest %q", entry.Name, entry.Digest)
		}
	}
	// A malformed later recipe must not invalidate a valid higher-priority
	// recipe with the same name: lookup never reads the shadowed file.
	if err := os.WriteFile(filepath.Join(second, "golang.toml"), []byte("not valid TOML = ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := cat.List(); err != nil {
		t.Fatalf("shadowed content affected list: %v", err)
	}
}

func TestCatalogListBuiltinOnlyAndDisabled(t *testing.T) {
	var nilCatalog *Catalog
	if entries, err := nilCatalog.List(); err != nil || len(entries) != 0 {
		t.Fatalf("nil catalog List() = %v, %v", entries, err)
	}
	if entries, err := NewCatalog(nil).List(); err != nil || len(entries) != 0 {
		t.Fatalf("disabled catalog List() = %v, %v", entries, err)
	}
	entries, err := NewCatalogWithBuiltins(nil).List()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name != "golang" || entries[0].RootIndex != -1 || !strings.HasPrefix(entries[0].Path, "builtin:") {
		t.Fatalf("builtin catalog List() = %+v", entries)
	}
}

func TestCatalogListFailClosedOnInvalidFile(t *testing.T) {
	for _, tc := range []struct {
		name, filename, contents, want string
	}{
		{"invalid filename", "bad name.toml", "recipe_version = 1\n", "invalid recipe filename"},
		{"invalid TOML", "bad.toml", "invalid = [", "bad.toml"},
		{"mismatched name", "bad.toml", "recipe_version = 1\n[packages.other.native]\npkg = \"other\"\n", "declares"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, tc.filename), []byte(tc.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := NewCatalog([]string{root}).List()
			var catalogErr *CatalogError
			if !errors.As(err, &catalogErr) || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), root) {
				t.Fatalf("List() error = %v, want CatalogError containing %q and root", err, tc.want)
			}
		})
	}
}

func TestCatalogListRejectsSelectedSymlink(t *testing.T) {
	root := t.TempDir()
	target := writeRecipe(t, t.TempDir(), "thing", "[packages.thing.native]\npkg = \"thing\"\n")
	if err := os.Symlink(target, filepath.Join(root, "thing.toml")); err != nil {
		t.Skipf("symlinks not supported: %v", err)
	}
	if _, err := NewCatalog([]string{root}).List(); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("List() error = %v, want symlink rejection", err)
	}
}
