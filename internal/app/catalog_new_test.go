package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/run"
)

func executeCatalogNew(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	cmd := newRootCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(append([]string{"catalog", "new"}, args...))
	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

func TestCatalogNewValidatesAndAuditsGeneratedAquaRecipe(t *testing.T) {
	setEnglishLocale(t)
	out, stderr, err := executeCatalogNew(t, "ripgrep", "--from", "aqua:BurntSushi/ripgrep", "--version", "14.1.1")
	if err != nil || stderr != "" {
		t.Fatalf("scaffold: %v, %s", err, stderr)
	}
	if !strings.Contains(out, "method_only = [\"asdf\"]") || !strings.Contains(out, "backend = \"aqua\"") || !strings.Contains(out, "version = \"14.1.1\"") {
		t.Fatalf("scaffold omitted backend or exact version: %s", out)
	}
	parsed, err := config.ParseRecipeBytes("ripgrep.toml", []byte(out), nil)
	if err != nil || len(parsed.Tools) != 1 || len(parsed.Tools["ripgrep"].Methods) != 1 {
		t.Fatalf("not one portable recipe: %v, %v", parsed, err)
	}
	if err := validateCatalogRecipe(parsed); err != nil {
		t.Fatalf("generated recipe cannot be imported: %v", err)
	}
	preview, err := inspectImportRecipe("ripgrep.toml", "ripgrep", parsed.Tools["ripgrep"], []byte(out))
	if err != nil || len(preview.Candidates) != 1 || !strings.Contains(strings.Join(preview.Candidates[0].Origins, " "), "aqua:BurntSushi/ripgrep") {
		t.Fatalf("Aqua source not auditable: %+v, %v", preview, err)
	}
	dir := t.TempDir()
	outPath := filepath.Join(dir, "ripgrep.toml")
	out, stderr, err = executeCatalogNew(t, "ripgrep", "--from", "aqua:BurntSushi/ripgrep", "--version", "14.1.1", "--output", outPath)
	if err != nil || stderr != "" || !strings.Contains(out, outPath) {
		t.Fatalf("write: %v %s %s", err, out, stderr)
	}
	contents, err := os.ReadFile(outPath) //nolint:gosec // G304: outPath is created inside this test's t.TempDir().
	if err != nil || !strings.Contains(string(contents), "pkg = \"BurntSushi/ripgrep\"") {
		t.Fatalf("contents: %q, %v", contents, err)
	}
	report, err := auditCatalogRoots([]string{dir}, false)
	if err != nil || report.Checked != 1 || report.Failed != 0 {
		t.Fatalf("audit = %+v, %v", report, err)
	}
	// The command must not silently overwrite prior curator edits.
	if _, _, err := executeCatalogNew(t, "ripgrep", "--from", "aqua:BurntSushi/ripgrep", "--version", "14.2.0", "--output", outPath); err == nil {
		t.Fatal("existing recipe overwritten")
	}
	reloaded, _ := os.ReadFile(outPath) //nolint:gosec // G304: outPath is created inside this test's t.TempDir().
	if !bytes.Equal(contents, reloaded) {
		t.Fatal("existing recipe changed")
	}
}

func TestCatalogNewRejectsBadIdentifiersAndUnsafeVersion(t *testing.T) {
	for _, tc := range []struct{ name, source, version string }{
		{"../traverse", "aqua:owner/repo", "v1.2.3"},
		{"CON", "aqua:owner/repo", "v1.2.3"},
		{"tool", "github:owner/repo", "v1.2.3"},
		{"tool", "aqua:owner/../repo", "v1.2.3"},
		{"tool", "aqua:owner/repo/..", "v1.2.3"},
		{"tool", "aqua:owner/repo//tool", "v1.2.3"},
		{"tool", "aqua:owner/repo/tool/extra", "v1.2.3"},
		{"tool", "aqua:owner/repo/tool@latest", "v1.2.3"},
		{"tool", "aqua:owner/repo;touch /tmp/pwned", "v1.2.3"},
		{"tool", "aqua:owner/repo", "latest"},
		{"tool", "aqua:owner/repo", "stable"},
		{"tool", "aqua:owner/repo", "v1.2.3\n[packages.evil]"},
	} {
		t.Run(tc.name+"_"+tc.source, func(t *testing.T) {
			if raw, err := scaffoldAquaRecipe(tc.name, tc.source, tc.version, ""); err == nil {
				t.Fatalf("accepted %q: %s", tc.source, raw)
			}
		})
	}
	if _, _, err := executeCatalogNew(t, "tool", "--from", "aqua:owner/repo"); err == nil {
		t.Fatal("must request an explicit version mode")
	}
	if _, _, err := executeCatalogNew(t, "tool", "--from", "aqua:owner/repo", "--latest", "--version", "1.2.3"); err == nil {
		t.Fatal("conflicting version flags accepted")
	}
	if _, _, err := executeCatalogNew(t, "tool", "--from", "aqua:owner/repo", "--version", "1.2.3", "--output", filepath.Join(t.TempDir(), "other.toml")); err == nil {
		t.Fatal("mismatched catalog filename accepted")
	}
}

func TestAquaLatestVersionUsesReadOnlyMiseLookup(t *testing.T) {
	invalidRunner := &run.FakeRunner{Stdout: "v1.2.3"}
	if _, err := aquaLatestVersion(context.Background(), invalidRunner, "aqua:../repo"); err == nil || len(invalidRunner.Calls) != 0 {
		t.Fatal("invalid source must fail before contacting mise")
	}
	runner := &run.FakeRunner{Stdout: "v15.1.0\n", ExitCode: 0}
	got, err := aquaLatestVersion(context.Background(), runner, "aqua:BurntSushi/ripgrep")
	if err != nil || got != "v15.1.0" {
		t.Fatalf("latest = %q, %v", got, err)
	}
	if len(runner.Calls) != 1 || runner.Calls[0].Name != "mise" || len(runner.Calls[0].Args) != 2 ||
		runner.Calls[0].Args[0] != "latest" || runner.Calls[0].Args[1] != "aqua:BurntSushi/ripgrep" {
		t.Fatalf("unsafe mise calls: %+v", runner.Calls)
	}
	for _, tc := range []struct {
		name   string
		result *run.FakeRunner
	}{
		{"missing", &run.FakeRunner{}},
		{"multi-line", &run.FakeRunner{Stdout: "v1.0\nv2.0\n"}},
		{"unresolved", &run.FakeRunner{Stdout: "latest\n"}},
		{"channel", &run.FakeRunner{Stdout: "stable\n"}},
		{"nonzero", &run.FakeRunner{ExitCode: 1}},
		{"transport", &run.FakeRunner{Err: errors.New("no mise")}},
		{"incomplete", &run.FakeRunner{Stdout: "v1.0", WaitErr: errors.New("pipe incomplete")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := aquaLatestVersion(context.Background(), tc.result, "aqua:owner/repo"); err == nil {
				t.Fatalf("unverifiable version accepted: %q", got)
			}
		})
	}
}

func TestCatalogNewDoesNotOverwriteSymlink(t *testing.T) {
	root := t.TempDir()
	victim := filepath.Join(root, "outside")
	if err := os.WriteFile(victim, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "example.toml")
	if err := os.Symlink(victim, path); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	raw, err := scaffoldAquaRecipe("example", "aqua:owner/repo", "v1.0.0", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeNewCatalogRecipe(path, "example", raw); err == nil {
		t.Fatal("must not follow or overwrite symlink")
	}
	got, _ := os.ReadFile(victim) //nolint:gosec // G304: victim is created inside this test's t.TempDir().
	if string(got) != "untouched" {
		t.Fatalf("symlink target modified: %q", got)
	}
}

func TestCatalogNewAquaSubtool(t *testing.T) {
	const source = "aqua:kubernetes/kubernetes/kubectl"
	const version = "1.37.2"
	out, stderr, err := executeCatalogNew(t, "kubectl", "--from", source, "--version", version)
	if err != nil || stderr != "" {
		t.Fatalf("scaffold: %v, %s", err, stderr)
	}
	parsed, err := config.ParseRecipeBytes("kubectl.toml", []byte(out), nil)
	if err != nil {
		t.Fatal(err)
	}
	method := parsed.Tools["kubectl"].Methods[0]
	if method.Kind != "asdf" || method.Config["pkg"] != "kubernetes/kubernetes/kubectl" || method.Config["backend"] != "aqua" || method.Config["version"] != version {
		t.Fatalf("scaffold changed subtool identity: %+v", method)
	}
	preview, err := inspectImportRecipe("kubectl.toml", "kubectl", parsed.Tools["kubectl"], []byte(out))
	if err != nil || len(preview.Candidates) != 1 || !strings.Contains(strings.Join(preview.Candidates[0].Origins, " "), source) {
		t.Fatalf("subtool origin not auditable: %+v, %v", preview, err)
	}
	runner := &run.FakeRunner{Stdout: version + "\n"}
	got, err := aquaLatestVersion(context.Background(), runner, source)
	if err != nil || got != version || len(runner.Calls) != 1 || runner.Calls[0].Name != "mise" || strings.Join(runner.Calls[0].Args, " ") != "latest "+source {
		t.Fatalf("subtool lookup = %q, %v; calls = %+v", got, err, runner.Calls)
	}
}

func TestCatalogNewPackageSources(t *testing.T) {
	setEnglishLocale(t)
	out, stderr, err := executeCatalogNew(t, "fd.demo", "--description", "Fast file finder", "--from", "pacman:fd", "--from", "apt:fd-find", "--from", "cargo:fd-find")
	if err != nil || stderr != "" {
		t.Fatalf("scaffold: %v, %s", err, stderr)
	}
	parsed, err := config.ParseRecipeBytes("fd.demo.toml", []byte(out), nil)
	if err != nil {
		t.Fatal(err)
	}
	tool := parsed.Tools["fd.demo"]
	if tool == nil || tool.Description != "Fast file finder" || len(tool.Methods) != 3 {
		t.Fatalf("unexpected tool: %+v", tool)
	}
	selected := config.SelectMethods(tool, parsed.Defaults.MethodOrder, "apt")
	if len(selected) != 3 || selected[0].Kind != "pacman" || selected[1].Kind != "apt" || selected[2].Kind != "cargo" {
		t.Fatalf("method selection lost explicit managers: %+v", selected)
	}
	if selected[1].When == nil || !slices.Contains(selected[1].When.DistroFamily, "mint") || !slices.Contains(selected[1].When.DistroFamily, "debian") {
		t.Fatalf("apt gate misses supported clans: %+v", selected[1].When)
	}
	if selected[0].When == nil || !slices.Contains(selected[0].When.DistroFamily, "arch") {
		t.Fatalf("pacman gate: %+v", selected[0].When)
	}
	if err := validateCatalogRecipe(parsed); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogNewPackageSourcesRejectInvalidInput(t *testing.T) {
	for _, args := range [][]string{
		{"--from", "go:-flag"}, {"--from", "npm:foo;bar"}, {"--from", "http:https://example.org"},
		{"--from", "cargo:fd", "--from", "cargo:fd-find"}, {"--from", "go:example.org/tool", "--latest"},
		{"--from", "aqua:owner/repo", "--from", "cargo:fd"}, {"--from", "cargo:fd", "--description", "bad\nline"},
	} {
		if out, _, err := executeCatalogNew(t, append([]string{"demo"}, args...)...); err == nil || out != "" {
			t.Fatalf("accepted %v: %s, %v", args, out, err)
		}
	}
}
