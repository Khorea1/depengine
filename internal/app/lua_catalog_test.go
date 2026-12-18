package app

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
)

func TestLuaInitImportAuditAndResolve(t *testing.T) {
	root, source := t.TempDir(), t.TempDir()
	path := filepath.Join(source, "depends.lua")
	cmd := newInitCmd()
	cmd.SetArgs([]string{"--schema", path, "--add", "alpha"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	project, err := config.ParseProjectSchema(path, nil)
	if err != nil || len(project.Tools) != 1 || len(project.Tools["alpha"].Methods) != 0 {
		t.Fatalf("init: %+v %v", project, err)
	}
	const recipe = `return {name="alpha",strategies={{method="cargo"}}}`
	writeAuditRecipe(t, source, "alpha.lua", recipe)
	var log bytes.Buffer
	opts := importOptions{stdout: &log, stderr: &log, source: filepath.Join(source, "alpha.lua"), catalogRoots: []string{root}, requireDigest: true, expectedDigest: "sha256:" + strings.Repeat("0", 64)}
	if err := runImportToFormatPinned(opts); err == nil || !strings.Contains(log.String(), "digest mismatch") {
		t.Fatal("missing pin check", log.String())
	}
	opts.expectedDigest = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(recipe)))
	if err := runImportToFormatPinned(opts); err != nil {
		t.Fatalf("import: %v %s", err, log.String())
	}
	got, err := config.ReadDeclaration(filepath.Join(root, "alpha.lua"))
	if err != nil || string(got) != recipe {
		t.Fatalf("imported %q: %v", got, err)
	}
	audit, err := auditCatalogRoots([]string{root}, false)
	if err != nil || audit.Checked != 1 || audit.Failed != 0 || audit.Recipes[0].Digest != opts.expectedDigest {
		t.Fatalf("audit: %+v %v", audit, err)
	}
	cat := config.NewCatalog([]string{root}, validateCatalogRecipe)
	res, err := config.ResolveLayers(project, nil, cat, nil, false)
	if err != nil || res.Schema.Tools["alpha"].Recipe.Digest != opts.expectedDigest {
		t.Fatalf("resolution: %+v %v", res, err)
	}
	writeAuditRecipe(t, root, "alpha.toml", auditAlphaRecipe)
	writeAuditRecipe(t, root, "blocked.lua", `return {name="blocked",strategies={{method="cargo",pre_install={run={"echo","unsafe"}}}}}`)
	if _, err := cat.Lookup("blocked"); err == nil {
		t.Fatal("catalog accepted a hook")
	}
	winner, err := cat.Lookup("alpha")
	if err != nil || winner.Path != filepath.Join(root, "alpha.toml") {
		t.Fatalf("winner: %+v %v", winner, err)
	}
	audit, err = auditCatalogRoots([]string{root}, false)
	if err != nil || audit.Checked != 3 || audit.Failed != 1 || audit.Recipes[0].ShadowedBy != winner.Path {
		t.Fatalf("shadowing: %+v %v", audit, err)
	}
}
