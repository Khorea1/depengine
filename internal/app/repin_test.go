package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
)

// runTestRepin drives `depengine update --repin` through the real command
// surface, hermetically: no manifest, no catalog auto-detection.
func runTestRepin(t *testing.T, schemaPath string, extra ...string) error {
	t.Helper()
	cmd := newUpdateCmd()
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	args := []string{"--schema", schemaPath, "--no-manifest", "--no-catalog", "--repin", "--quiet"}
	cmd.SetArgs(append(args, extra...))
	return cmd.ExecuteContext(context.Background())
}

func repinTestEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	return dir
}

func httpToolSchema(label, url, checksum string) string {
	kind := ""
	if label != "http" {
		kind = "kind = \"http\"\n"
	}
	return "schema_version = 1\n\n[tools.tool." + label + "]\n" + kind + "url = \"" + url + "\"\nchecksum = \"" + checksum + "\"\n"
}

// Relabeling the selected method changes methods_hash and the retention
// proof but not the resolved identity. Repin accepts exactly that drift,
// keeps the projection byte-identical, and a second repin is a no-op.
func TestRepinAcceptsMethodRelabelAndKeepsPins(t *testing.T) {
	dir := repinTestEnv(t)
	checksum := "sha256:" + strings.Repeat("a", 64)
	schemaPath := writeUpdateTestSchema(t, dir, httpToolSchema("http", "https://example.com/tool", checksum))
	runTestUpdate(t, schemaPath, "")
	lockPath := lock.DefaultPath(schemaPath)
	before, err := lock.Load(lockPath)
	if err != nil || before == nil {
		t.Fatalf("load lock: %v", err)
	}

	writeUpdateTestSchema(t, dir, httpToolSchema("http-mirror", "https://example.com/tool", checksum))
	if err := runTestRepin(t, schemaPath); err != nil {
		t.Fatalf("repin relabel: %v", err)
	}
	after, err := lock.Load(lockPath)
	if err != nil || after == nil {
		t.Fatalf("load repinned lock: %v", err)
	}
	if after.UniversalProjection != before.UniversalProjection {
		t.Fatal("repin changed the universal projection; pins must stay byte-identical")
	}
	if after.MethodsHash["tool"] == before.MethodsHash["tool"] {
		t.Fatal("repin did not rebind methods_hash after relabel")
	}
	if after.RetentionHash["tool"] == before.RetentionHash["tool"] {
		t.Fatal("repin did not refresh the retention proof after relabel")
	}

	stable, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil {
		t.Fatal(err)
	}
	if err := runTestRepin(t, schemaPath); err != nil {
		t.Fatalf("second repin: %v", err)
	}
	again, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil || !bytes.Equal(stable, again) {
		t.Fatal("repin with no drift rewrote the lock")
	}
}

// A literal that contradicts the pin is not acceptance drift: repin refuses
// and leaves every lock byte untouched.
func TestRepinRefusesContradictingDeclaration(t *testing.T) {
	checksum := "sha256:" + strings.Repeat("a", 64)
	other := "sha256:" + strings.Repeat("b", 64)
	for _, tc := range []struct {
		name   string
		schema string
	}{
		{"url changed", httpToolSchema("http", "https://example.com/other-tool", checksum)},
		{"checksum changed", httpToolSchema("http", "https://example.com/tool", other)},
		{"tool added", httpToolSchema("http", "https://example.com/tool", checksum) +
			"\n[tools.extra.http]\nurl = \"https://example.com/extra\"\nchecksum = \"" + checksum + "\"\n"},
		{"tool removed", "schema_version = 1\n\n[tools.other.http]\nurl = \"https://example.com/other\"\nchecksum = \"" + checksum + "\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := repinTestEnv(t)
			schemaPath := writeUpdateTestSchema(t, dir, httpToolSchema("http", "https://example.com/tool", checksum))
			runTestUpdate(t, schemaPath, "")
			lockPath := lock.DefaultPath(schemaPath)
			before, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
			if err != nil {
				t.Fatal(err)
			}
			writeUpdateTestSchema(t, dir, tc.schema)
			err = runTestRepin(t, schemaPath)
			var exit *ExitError
			if !errors.As(err, &exit) || exit.Code != 2 {
				t.Fatalf("repin error = %v, want exit 2", err)
			}
			after, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("refused repin changed the lock")
			}
		})
	}
}

func TestRepinRequiresV2LockAndDryRunDoesNotWrite(t *testing.T) {
	dir := repinTestEnv(t)
	checksum := "sha256:" + strings.Repeat("a", 64)
	schemaPath := writeUpdateTestSchema(t, dir, httpToolSchema("http", "https://example.com/tool", checksum))
	lockPath := lock.DefaultPath(schemaPath)

	err := runTestRepin(t, schemaPath)
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != 2 {
		t.Fatalf("repin without lock error = %v, want exit 2", err)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatal("repin without a lock created one")
	}

	legacy := []byte("version = 1\n[tools.'tool/http/0']\nlatest = \"v1.0.0\"\n")
	if err := os.WriteFile(lockPath, legacy, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := runTestRepin(t, schemaPath); err == nil {
		t.Fatal("repin accepted a v1 lock")
	}
	after, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil || !bytes.Equal(legacy, after) {
		t.Fatal("repin changed a v1 lock")
	}

	if err := os.Remove(lockPath); err != nil {
		t.Fatal(err)
	}
	runTestUpdate(t, schemaPath, "")
	writeUpdateTestSchema(t, dir, httpToolSchema("http-mirror", "https://example.com/tool", checksum))
	before, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil {
		t.Fatal(err)
	}
	if err := runTestRepin(t, schemaPath, "--dry-run"); err != nil {
		t.Fatalf("repin dry-run: %v", err)
	}
	after, err = os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("repin dry-run wrote the lock")
	}
}

// A mutable selector pin survives repin without any resolution: the stored
// concrete version is the contract, and a package change contradicts it.
func TestRepinKeepsMutableSelectorPinWithoutResolving(t *testing.T) {
	dir := repinTestEnv(t)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n[tools.tool.npm]\npkg = \"tool-pkg\"\n")
	document := plan.LockDocument{Version: plan.CurrentLockVersion, Entries: []plan.LockProjection{{
		Version:   plan.CurrentLockVersion,
		Tool:      plan.ToolIdentity{Name: "tool"},
		Candidate: plan.CandidateIdentity{Method: "npm", Explicit: true},
		Stability: plan.LockImmutable,
		Identity:  plan.LockIdentity{Package: "tool-pkg", Version: "1.2.3"},
	}}}
	previous, err := lock.NewUniversal(document, map[string]string{"tool": "stale"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	lockPath := lock.DefaultPath(schemaPath)
	if err := lock.Save(lockPath, previous); err != nil {
		t.Fatal(err)
	}
	if err := runTestRepin(t, schemaPath); err != nil {
		t.Fatalf("repin npm latest pin: %v", err)
	}
	after, err := lock.Load(lockPath)
	if err != nil || after == nil {
		t.Fatalf("load repinned lock: %v", err)
	}
	if after.UniversalProjection != previous.UniversalProjection {
		t.Fatal("repin re-resolved or rewrote the npm pin")
	}
	if after.MethodsHash["tool"] == "stale" {
		t.Fatal("repin did not rebind stale methods_hash")
	}
	stable, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil {
		t.Fatal(err)
	}
	if err := runTestRepin(t, schemaPath); err != nil {
		t.Fatalf("second npm repin: %v", err)
	}
	replayed, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil || !bytes.Equal(stable, replayed) {
		t.Fatal("second npm repin changed the lock")
	}

	writeUpdateTestSchema(t, dir, "schema_version = 1\n\n[tools.tool.npm]\npkg = \"other-pkg\"\n")
	if err := runTestRepin(t, schemaPath); err == nil {
		t.Fatal("repin accepted a package change against the pin")
	}
	unchanged, err := os.ReadFile(lockPath) // #nosec G304 -- lock of a test fixture.
	if err != nil || !bytes.Equal(stable, unchanged) {
		t.Fatal("refused repin changed the lock")
	}
}

// A catalog recipe edit that leaves the effective declaration intact drifts
// only the recipe digest; repin rebinds it and reports the class in JSON.
func TestRepinRebindsRecipeDigestDrift(t *testing.T) {
	dir := repinTestEnv(t)
	catalogRoot := filepath.Join(dir, "catalog")
	if err := os.Mkdir(catalogRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	checksum := "sha256:" + strings.Repeat("a", 64)
	body := strings.ReplaceAll(catalogRecipeBody("https://example.com/tool", checksum), "%s", "tool")
	writeCatalogRecipe(t, catalogRoot, "tool", body)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n[tools.tool]\n")

	catalog := config.NewCatalog([]string{catalogRoot})
	profile, manifest, lockFlag := "", "", ""
	noManifest, frozen, dryRun, verbose, quiet := true, false, false, false, true
	repin, jsonOut := false, false
	opts := updateOptions{schema: &schemaPath, manifest: &manifest, noManifest: &noManifest, lock: &lockFlag, profile: &profile, frozen: &frozen, dryRun: &dryRun, verbose: &verbose, quiet: &quiet, json: &jsonOut, prune: new(bool), repin: &repin, catalog: catalog}
	if err := runUpdate(context.Background(), opts); err != nil {
		t.Fatalf("initial update: %v", err)
	}
	lockPath := lock.DefaultPath(schemaPath)
	before, err := lock.Load(lockPath)
	if err != nil || before == nil || before.RecipeDigest["tool"] == "" {
		t.Fatalf("initial lock recipe digest: %v", err)
	}

	writeCatalogRecipe(t, catalogRoot, "tool", strings.Replace(body, "[packages.tool]\n", "[packages.tool]\ndescription = \"edited recipe\"\n", 1))
	repin, jsonOut = true, true
	oldStdout := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	runErr := runUpdate(context.Background(), opts)
	_ = writer.Close()
	os.Stdout = oldStdout
	output, readErr := io.ReadAll(reader)
	_ = reader.Close()
	if runErr != nil {
		t.Fatalf("repin recipe drift: %v", runErr)
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	if !strings.Contains(string(output), `"repin": true`) || !strings.Contains(string(output), `"recipe_digest"`) {
		t.Fatalf("repin JSON report = %s, want repin flag and recipe_digest class", output)
	}
	after, err := lock.Load(lockPath)
	if err != nil || after == nil {
		t.Fatalf("load repinned lock: %v", err)
	}
	if after.UniversalProjection != before.UniversalProjection {
		t.Fatal("repin changed the projection on recipe digest drift")
	}
	if after.RecipeDigest["tool"] == before.RecipeDigest["tool"] {
		t.Fatal("repin did not rebind the recipe digest")
	}
}

// Materializing a shorthand native candidate as explicit changes the
// methods_hash identity (dep-1a5 B0) but not the resolved identity. Repin
// accepts the form change, rebinds the hash and the projection
// declaration-form bit, and keeps the pinned identity; without the bit
// rebind, frozen install would refuse the repinned projection.
func TestRepinAcceptsShorthandMaterializedExplicit(t *testing.T) {
	dir := repinTestEnv(t)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n[tools.tool.native]\npkg = \"tool\"\n")
	document := plan.LockDocument{Version: plan.CurrentLockVersion, Entries: []plan.LockProjection{{
		Version:   plan.CurrentLockVersion,
		Tool:      plan.ToolIdentity{Name: "tool"},
		Candidate: plan.CandidateIdentity{Method: "native", Explicit: false},
		Stability: plan.LockDelegated,
		Identity:  plan.LockIdentity{Package: "tool"},
	}}}
	previous, err := lock.NewUniversal(document, map[string]string{"tool": "stale"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	lockPath := lock.DefaultPath(schemaPath)
	if err := lock.Save(lockPath, previous); err != nil {
		t.Fatal(err)
	}
	if err := runTestRepin(t, schemaPath); err != nil {
		t.Fatalf("repin form change: %v", err)
	}
	after, err := lock.Load(lockPath)
	if err != nil || after == nil {
		t.Fatalf("load repinned lock: %v", err)
	}
	afterDoc, err := after.ProjectionDocument()
	if err != nil || len(afterDoc.Entries) != 1 || !afterDoc.Entries[0].Candidate.Explicit {
		t.Fatalf("explicit projection = %+v, %v", afterDoc, err)
	}
	if !reflect.DeepEqual(afterDoc.Entries[0].Identity, document.Entries[0].Identity) ||
		afterDoc.Entries[0].Candidate.Method != "native" {
		t.Fatal("repin moved the pinned identity on a form change")
	}
	if after.MethodsHash["tool"] == "stale" {
		t.Fatal("repin did not rebind methods_hash on a form change")
	}
}
