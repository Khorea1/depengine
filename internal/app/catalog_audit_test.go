package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

const auditAlphaRecipe = "recipe_version = 1\n[packages.alpha.native]\npkg = \"alpha\"\n"

func writeAuditRecipe(t *testing.T, root, filename, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, filename), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func executeCatalogAudit(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	cmd := newRootCmd()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs(append([]string{"catalog", "audit"}, args...))
	err := cmd.Execute()
	return stdout.String(), stderr.String(), err
}

func decodeCatalogAudit(t *testing.T, raw string) catalogAuditReport {
	t.Helper()
	var envelope struct {
		Version int                `json:"version"`
		Command string             `json:"command"`
		Data    catalogAuditReport `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatalf("invalid audit JSON: %v, raw: %s", err, raw)
	}
	if envelope.Version != 1 || envelope.Command != "catalog-audit" {
		t.Fatalf("wrong machine envelope: %+v", envelope)
	}
	return envelope.Data
}

func expectCatalogAuditExit(t *testing.T, err error, code int) {
	t.Helper()
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != code {
		t.Fatalf("audit error %v, want exit %d", err, code)
	}
}

func TestCatalogAuditCLIValidAndShadowed(t *testing.T) {
	setEnglishLocale(t)
	first, second := t.TempDir(), t.TempDir()
	writeAuditRecipe(t, first, "alpha.toml", auditAlphaRecipe)
	writeAuditRecipe(t, second, "alpha.toml", "recipe_version = 1\n[packages.alpha.native]\npkg = \"alpha-alt\"\n")
	writeAuditRecipe(t, second, "beta.toml", "recipe_version = 1\n[packages.beta.native]\npkg = \"beta\"\n")

	stdout, stderr, err := executeCatalogAudit(t, "--catalog", first, "--catalog", second, "--json")
	if err != nil || stderr != "" {
		t.Fatalf("audit failed: %v, stderr=%q", err, stderr)
	}
	report := decodeCatalogAudit(t, stdout)
	if report.Checked != 3 || report.Failed != 0 || len(report.Recipes) != 3 || len(report.Roots) != 2 {
		t.Fatalf("wrong audit counts: %+v", report)
	}
	if report.Recipes[0].Name != "alpha" || report.Recipes[0].Status != "valid" || report.Recipes[0].RootIndex != 0 || report.Recipes[0].ShadowedBy != "" {
		t.Fatalf("wrong winner: %+v", report.Recipes[0])
	}
	if report.Recipes[1].Name != "alpha" || report.Recipes[1].RootIndex != 1 || report.Recipes[1].ShadowedBy != report.Recipes[0].Source {
		t.Fatalf("shadowed file not inspected separately: %+v", report.Recipes[1])
	}
	if report.Recipes[0].Digest == report.Recipes[1].Digest || !strings.HasPrefix(report.Recipes[0].Digest, "sha256:") {
		t.Fatalf("digest not computed from each independent recipe: %+v", report.Recipes)
	}
	want, err := config.CanonicalRecipeDigest([]byte(auditAlphaRecipe))
	if err != nil || want != report.Recipes[0].Digest {
		t.Fatalf("canonical digest mismatch: got %q, want %q (err %v)", report.Recipes[0].Digest, want, err)
	}
	if len(report.Recipes[0].Candidates) != 1 || report.Recipes[0].Candidates[0].Kind != "native" || len(report.Recipes[0].Warnings) == 0 {
		t.Fatalf("audit must provide candidates and disclose unverified origins: %+v", report.Recipes[0])
	}
	text, stderr, err := executeCatalogAudit(t, "--catalog", first)
	if err != nil || stderr != "" || !strings.Contains(text, "Audited 1 recipes: 1 valid, 0 invalid") {
		t.Fatalf("text audit = %q, stderr=%q, err=%v", text, stderr, err)
	}
}

func TestCatalogAuditRejectsBadRecipesWithoutSkippingOthers(t *testing.T) {
	setEnglishLocale(t)
	first, second := t.TempDir(), t.TempDir()
	writeAuditRecipe(t, first, "alpha.toml", auditAlphaRecipe)
	writeAuditRecipe(t, second, "alpha.toml", "recipe_version = 1\nnot valid TOML = [\n")
	writeAuditRecipe(t, second, "beta.toml", "recipe_version = 1\n[packages.gamma.native]\npkg = \"gamma\"\n")
	writeAuditRecipe(t, second, "bad name.toml", auditAlphaRecipe)
	writeAuditRecipe(t, second, "delta.toml", "recipe_version = 1\n[packages.delta.http]\nurl = \"https://example.com/delta\"\n")
	writeAuditRecipe(t, second, "epsilon.toml", "recipe_version = 1\n[packages.epsilon]\npre_install = \"echo unsafe\"\n")
	writeAuditRecipe(t, second, "alpha2.txt", "ignored by catalog")

	stdout, stderr, err := executeCatalogAudit(t, "--catalog", first, "--catalog", second, "--json")
	expectCatalogAuditExit(t, err, 2)
	if !strings.Contains(stderr, "5 of 6 catalog recipes failed audit") {
		t.Fatalf("missing failure summary: %q", stderr)
	}
	report := decodeCatalogAudit(t, stdout)
	if report.Checked != 6 || report.Failed != 5 || len(report.Recipes) != 6 {
		t.Fatalf("did not report all recipes: %+v", report)
	}
	if report.Recipes[1].ShadowedBy != report.Recipes[0].Source || len(report.Recipes[1].Errors) == 0 {
		t.Fatalf("invalid shadowed recipe was ignored: %+v", report.Recipes[1])
	}
	for _, item := range report.Recipes {
		if item.Candidates == nil || item.Warnings == nil || item.Errors == nil || (item.Status != "valid" && item.Status != "invalid") {
			t.Fatalf("null fields in machine output: %+v", item)
		}
	}
}

func TestCatalogAuditRejectsNonRegularFilesAndCaseCollisions(t *testing.T) {
	setEnglishLocale(t)
	root := t.TempDir()
	writeAuditRecipe(t, root, "alpha.toml", auditAlphaRecipe)
	writeAuditRecipe(t, root, "ALPHA.toml", "recipe_version = 1\n[packages.ALPHA.native]\npkg = \"alpha\"\n")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	// A case-insensitive filesystem (APFS and NTFS defaults) stores both names
	// as one file, so the collision never reaches the auditor. Keep asserting
	// the non-regular-file rejections there instead of failing on the host.
	caseInsensitive := len(entries) == 1
	if err := os.Mkdir(filepath.Join(root, "directory.toml"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "alpha.toml"), filepath.Join(root, "linked.toml")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	stdout, _, err := executeCatalogAudit(t, "--catalog", root, "--json")
	expectCatalogAuditExit(t, err, 2)
	report := decodeCatalogAudit(t, stdout)
	wantChecked, wantFailed := 4, 3
	if caseInsensitive {
		wantChecked, wantFailed = 3, 3
	}
	if report.Checked != wantChecked || report.Failed != wantFailed {
		t.Fatalf("invalid files did not fail: %+v", report)
	}
	joined := ""
	for _, item := range report.Recipes {
		joined += strings.Join(item.Errors, " ")
	}
	if !strings.Contains(joined, "regular file") {
		t.Fatalf("missing non-regular error: %s", joined)
	}
	if !caseInsensitive && !strings.Contains(joined, "case-insensitively") {
		t.Fatalf("missing collision error: %s", joined)
	}
}

func TestCatalogAuditFlagsAndEmptyDefault(t *testing.T) {
	setEnglishLocale(t)
	t.Setenv("DEPENGINE_CATALOG", "")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stdout, stderr, err := executeCatalogAudit(t, "--json")
	if err != nil || stderr != "" || decodeCatalogAudit(t, stdout).Checked != 0 {
		t.Fatalf("missing default catalog must be empty: %q %q %v", stdout, stderr, err)
	}
	for _, tc := range []struct {
		flags []string
		want  string
	}{
		{[]string{"--catalog", filepath.Join(t.TempDir(), "missing"), "--json"}, `"error":`},
		{[]string{"--catalog", t.TempDir(), "--no-catalog", "--json"}, `"error":`},
		{[]string{"--format", "xml"}, ""},
	} {
		out, stderr, err := executeCatalogAudit(t, tc.flags...)
		expectCatalogAuditExit(t, err, 2)
		if stderr == "" || !strings.Contains(out, tc.want) {
			t.Fatalf("missing diagnostic: %q %q %v", out, stderr, err)
		}
	}
	stdout, stderr, err = executeCatalogAudit(t, "--no-catalog", "--json")
	if err != nil || stderr != "" || decodeCatalogAudit(t, stdout).Checked != 0 {
		t.Fatalf("disabled catalog must be empty: %q %q %v", stdout, stderr, err)
	}
}

func TestCatalogAuditOfficialRecipes(t *testing.T) {
	setEnglishLocale(t)
	root, err := filepath.Abs(filepath.Join("..", "..", "recipes"))
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, "*.toml"))
	if err != nil {
		t.Fatal(err)
	}
	report, err := auditCatalogRoots([]string{root}, false)
	if err != nil || report.Checked == 0 || report.Checked != len(files) || report.Failed != 0 {
		t.Fatalf("official library audit: %+v, err=%v", report, err)
	}
}

func TestCatalogAuditTOFUWarningDoesNotEstablishTrust(t *testing.T) {
	setEnglishLocale(t)
	root := t.TempDir()
	writeAuditRecipe(t, root, "alpha.toml", `recipe_version = 1
[packages.alpha]
github = { repo = "owner/tool", asset = "tool.tar.gz", scope = "user", checksum = "sha256:auto", checksum_url = "https://example.test/SHA256SUMS" }
`)
	stdout, stderr, err := executeCatalogAudit(t, "--catalog", root, "--json")
	if err != nil || stderr != "" {
		t.Fatalf("TOFU should warn, not silently pass or error: %q %q %v", stdout, stderr, err)
	}
	report := decodeCatalogAudit(t, stdout)
	if report.Failed != 0 || report.Checked != 1 {
		t.Fatalf("unexpected TOFU audit result: %+v", report)
	}
	entry := report.Recipes[0]
	if !strings.Contains(strings.Join(entry.Warnings, " "), "TOFU") || len(entry.Candidates) != 1 || !strings.Contains(entry.Candidates[0].Integrity, "TOFU") {
		t.Fatalf("TOFU not surfaced in audit: %+v", entry)
	}
}
