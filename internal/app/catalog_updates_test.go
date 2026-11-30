package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/run"
)

func writeAquaScaffold(t *testing.T, root, name, source, version string) {
	t.Helper()
	raw, err := scaffoldAquaRecipe(name, source, version, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, name+".toml"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogCheckUpdatesUsesMiseOnlyForAquaAndDeduplicates(t *testing.T) {
	root := t.TempDir()
	writeAquaScaffold(t, root, "one", "aqua:owner/repo", "v1.2.3")
	writeAquaScaffold(t, root, "two", "aqua:owner/repo", "v1.3.0")
	if err := os.WriteFile(filepath.Join(root, "native.toml"), []byte("recipe_version = 1\n[packages.native.native]\npkg = \"native\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := &run.FakeRunner{Stdout: "v1.3.0\n"}
	rows, failed, err := checkCatalogAquaUpdates(context.Background(), config.NewCatalog([]string{root}, validateCatalogRecipe), runner)
	if err != nil || failed != 0 || len(rows) != 2 {
		t.Fatalf("rows=%+v failed=%d err=%v", rows, failed, err)
	}
	if rows[0].Name != "one" || rows[0].Status != "different" || rows[0].Latest != "v1.3.0" || rows[1].Name != "two" || rows[1].Status != "current" {
		t.Fatalf("unexpected versions: %+v", rows)
	}
	if len(runner.Calls) != 1 || runner.Calls[0].Name != "mise" || runner.Calls[0].Args[0] != "latest" {
		t.Fatalf("read-only lookup not reused: %+v", runner.Calls)
	}
}

func TestCatalogCheckUpdatesFailsClosedOnMiseError(t *testing.T) {
	root := t.TempDir()
	writeAquaScaffold(t, root, "one", "aqua:owner/repo", "v1.2.3")
	for _, tc := range []struct {
		name   string
		runner *run.FakeRunner
	}{
		{"no-result", &run.FakeRunner{}},
		{"bad-version", &run.FakeRunner{Stdout: "latest\n"}},
		{"nonzero", &run.FakeRunner{ExitCode: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows, failed, err := checkCatalogAquaUpdates(context.Background(), config.NewCatalog([]string{root}, validateCatalogRecipe), tc.runner)
			if err != nil || failed != 1 || len(rows) != 1 || rows[0].Status != "unknown" || rows[0].Error == "" {
				t.Fatalf("error swallowed: rows=%+v failed=%d err=%v", rows, failed, err)
			}
		})
	}
}
