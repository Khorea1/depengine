package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/lock"
	"github.com/Khorea1/depengine/internal/plan"
)

// writeUpdateTestSchema writes schema.toml to dir and returns its path.
func writeUpdateTestSchema(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "schema.toml")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// runTestUpdateResult drives runUpdate in-process with hermetic flags: no
// manifest, no frozen check, no dry-run, so the resolved lock is merged and
// saved when the update succeeds.
func runTestUpdateResult(t *testing.T, schemaPath, profile string) error {
	t.Helper()
	noManifest, frozen, dryRun, verbose := true, false, false, false
	quiet := false
	manifest, lockFlag := "", ""
	return runUpdate(context.Background(), updateOptions{schema: &schemaPath, manifest: &manifest, noManifest: &noManifest, lock: &lockFlag, profile: &profile, frozen: &frozen, dryRun: &dryRun, verbose: &verbose, quiet: &quiet, json: new(bool), prune: new(bool), catalog: nil})
}

func runTestUpdate(t *testing.T, schemaPath, profile string) {
	t.Helper()
	if err := runTestUpdateResult(t, schemaPath, profile); err != nil {
		t.Fatalf("runUpdate: %v", err)
	}
}

// runTestInstallDryRun drives `depengine install` in-process for the whole
// schema: no manifest, dry-run so neither the host nor the lock is mutated.
// It returns the command error, which carries a failed plan (for example a
// lock mismatch) as a non-nil exit error.
func runTestInstallDryRun(t *testing.T, schemaPath string) error {
	t.Helper()
	cmd := newInstallCmd()
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	for _, flag := range [][2]string{
		{"schema", schemaPath},
		{"no-manifest", "true"},
		{"dry-run", "true"},
	} {
		if err := cmd.Flags().Set(flag[0], flag[1]); err != nil {
			t.Fatalf("set --%s: %v", flag[0], err)
		}
	}
	return cmd.ExecuteContext(context.Background())
}

func TestRunUpdateCreatesUniversalLockWithoutLegacyPins(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	checksum := "sha256:" + strings.Repeat("a", 64)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.first.http]\nurl = \"https://example.com/first\"\nchecksum = \""+checksum+"\"\n\n"+
		"[tools.second.http]\nurl = \"https://example.com/second\"\nchecksum = \""+checksum+"\"\n")

	runTestUpdate(t, schemaPath, "")
	got, err := lock.Load(lock.DefaultPath(schemaPath))
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Version != lock.CurrentVersion {
		t.Fatalf("updated lock = %#v, want version %d", got, lock.CurrentVersion)
	}
	if len(got.Tools) != 0 {
		t.Fatalf("legacy tools = %#v, want empty for new universal lock", got.Tools)
	}
	document, err := got.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	if err := document.VerifyCoverage([]string{"first", "second"}); err != nil {
		t.Fatalf("universal projection coverage: %v", err)
	}
}

func TestRunUpdateDryRunPreviewsUniversalProjection(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	checksum := "sha256:" + strings.Repeat("a", 64)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.preview.http]\nurl = \"https://example.com/preview\"\nchecksum = \""+checksum+"\"\n")
	previous := &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{
		"preview/http/0": {Latest: "legacy-version"},
		"orphan/http/0":  {Latest: "legacy-orphan"},
	}}
	if err := lock.Save(lock.DefaultPath(schemaPath), previous); err != nil {
		t.Fatal(err)
	}

	noManifest, frozen, dryRun, verbose := true, false, true, false
	quiet := false
	manifest, lockFlag, profile := "", "", ""
	oldStderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = writer
	runErr := runUpdate(context.Background(), updateOptions{schema: &schemaPath, manifest: &manifest, noManifest: &noManifest, lock: &lockFlag, profile: &profile, frozen: &frozen, dryRun: &dryRun, verbose: &verbose, quiet: &quiet, json: new(bool), prune: new(bool), catalog: nil})
	_ = writer.Close()
	os.Stderr = oldStderr
	output, readErr := io.ReadAll(reader)
	_ = reader.Close()
	if runErr != nil {
		t.Fatalf("runUpdate dry-run: %v", runErr)
	}
	if readErr != nil {
		t.Fatal(readErr)
	}
	text := string(output)
	if !strings.Contains(text, "would write 1 pins") || !strings.Contains(text, "preview") || strings.Contains(text, "legacy-orphan") || strings.Contains(text, "legacy-version") {
		t.Fatalf("dry-run preview = %q, want one projection entry for preview and no legacy orphan", text)
	}
}

func TestUpdateProjectionValueUsesLockedIdentity(t *testing.T) {
	entry := plan.LockProjection{Identity: plan.LockIdentity{Version: "2.4.1", Digest: "sha256:abc"}}
	if got := updateProjectionValue(entry); got != "sha256:abc" {
		t.Fatalf("updateProjectionValue() = %q, want projection digest", got)
	}
	entry.Identity.Digest = ""
	if got := updateProjectionValue(entry); got != "2.4.1" {
		t.Fatalf("updateProjectionValue() = %q, want projected version", got)
	}
}

// A partial refresh without an authoritative projection cannot promote the
// lock. Preserve all previous bytes, including opaque compatibility pins.
func TestRunUpdateProfileRequiresReadableV2(t *testing.T) {
	for _, tc := range []struct {
		name    string
		initial []byte
	}{
		{name: "missing"},
		{name: "legacy", initial: []byte("version = 1\n[tools.'profiled/http/0']\nlatest = \"v9.9.9\"\n")},
		{name: "unreadable", initial: []byte("not a valid TOML lock")},
		{name: "unsupported", initial: []byte("version = 99\n")},
	} {
		for _, dryRun := range []bool{false, true} {
			name := tc.name
			if dryRun {
				name += "/dry-run"
			}
			t.Run(name, func(t *testing.T) {
				t.Setenv("XDG_STATE_HOME", t.TempDir())
				checksum := "sha256:" + strings.Repeat("a", 64)
				schemaPath := writeUpdateTestSchema(t, t.TempDir(), "schema_version = 1\n\n"+
					"[tools.profiled]\ntags = [\"dev\"]\nmethod_only = [\"http\"]\n\n"+
					"[tools.profiled.http]\nurl = \"https://example.com/profiled\"\nchecksum = \""+checksum+"\"\n")
				lockPath := lock.DefaultPath(schemaPath)
				if tc.initial != nil {
					if err := os.WriteFile(lockPath, tc.initial, 0o600); err != nil {
						t.Fatal(err)
					}
					if tc.name == "legacy" {
						previous, err := lock.Load(lockPath)
						if err != nil || previous == nil || previous.Version != 1 {
							t.Fatalf("invalid legacy fixture: %v, %v", previous, err)
						}
					}
				}
				cmd := newUpdateCmd()
				cmd.SilenceUsage, cmd.SilenceErrors = true, true
				args := []string{"--schema", schemaPath, "--no-manifest", "--profile", "dev", "--quiet", "--prune"}
				if dryRun {
					args = append(args, "--dry-run")
				}
				cmd.SetArgs(args)
				err := cmd.ExecuteContext(context.Background())
				var exit *ExitError
				if !errors.As(err, &exit) || exit.Code != 2 {
					t.Fatalf("profile update error = %v, want exit 2", err)
				}
				after, err := os.ReadFile(lockPath) // #nosec G304 -- test-owned lock path.
				if tc.initial == nil {
					if !os.IsNotExist(err) {
						t.Fatalf("missing lock was created or unexpected error: %v", err)
					}
				} else if err != nil || !bytes.Equal(tc.initial, after) {
					t.Fatalf("profile update changed existing lock: %q, %v", after, err)
				}
			})
		}
	}
}

// A whole-schema update is the explicit migration step. A subsequent profile
// refresh must retain the full v2 install closure.
func TestFullUpdateMigratesBeforeProfileRefresh(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	checksum := "sha256:" + strings.Repeat("a", 64)
	schemaPath := writeUpdateTestSchema(t, t.TempDir(), "schema_version = 1\n\n"+
		"[tools.profiled]\ntags = [\"dev\"]\nmethod_only = [\"http\"]\n\n"+
		"[tools.profiled.http]\nurl = \"https://example.com/profiled\"\nchecksum = \""+checksum+"\"\n\n"+
		"[tools.outside]\ntags = [\"other\"]\nmethod_only = [\"http\"]\n\n"+
		"[tools.outside.http]\nurl = \"https://example.com/outside\"\nchecksum = \""+checksum+"\"\n")
	lockPath := lock.DefaultPath(schemaPath)
	if err := lock.Save(lockPath, &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{
		"outside/http/0": {Checksum: checksum},
	}}); err != nil {
		t.Fatal(err)
	}
	runTestUpdate(t, schemaPath, "")
	migrated, err := lock.Load(lockPath)
	if err != nil || migrated == nil || migrated.Version != lock.CurrentVersion || len(migrated.Tools) != 0 {
		t.Fatalf("migration retained legacy payload: %+v, %v", migrated, err)
	}
	runTestUpdate(t, schemaPath, "dev")
	got, err := lock.Load(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != lock.CurrentVersion {
		t.Fatalf("lock version = %d", got.Version)
	}
	document, err := got.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	if err := document.VerifyCoverage([]string{"profiled", "outside"}); err != nil {
		t.Fatal(err)
	}
	if err := runTestInstallDryRun(t, schemaPath); err != nil {
		t.Fatal(err)
	}
}

// TestRunUpdateRebuildsProjectionForProfileOnV2Lock is the counterpart of the
// migration regression test above. When the previous lock is already v2, its
// projection is the only source of identity for tools outside the profile, so
// update must rebuild and persist it: the profiled tool accepts fresh identity
// while the omitted tool with stale metadata is freshly resolved.
func TestRunUpdateRebuildsProjectionForProfileOnV2Lock(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	dir := t.TempDir()
	checksum := "sha256:" + strings.Repeat("a", 64)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.profiled]\ntags = [\"dev\"]\nmethod_only = [\"http\"]\n\n"+
		"[tools.profiled.http]\nurl = \"https://example.com/profiled\"\nchecksum = \""+checksum+"\"\n\n"+
		"[tools.outside]\ntags = [\"other\"]\nmethod_only = [\"http\"]\n\n"+
		"[tools.outside.http]\nurl = \"https://example.com/outside\"\nchecksum = \""+checksum+"\"\n")

	// Previous v2 lock whose projection deliberately seeds identities that a
	// fresh resolution must replace for the profiled tool and refresh for the
	// omitted tool whose intent metadata is missing.
	seeded := func(name, version string) plan.ResolvedInstallPlan {
		p := plan.New(name, "http", true)
		p.Identity.RequestedVersion = &plan.VersionIntent{Mode: plan.VersionExact, Value: version}
		p.Identity.Version = version
		return p
	}
	previous, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{
		seeded("profiled", "0.0.0"),
		seeded("outside", "9.9.9"),
	})
	if err != nil {
		t.Fatal(err)
	}
	lockPath := lock.DefaultPath(schemaPath)
	previousLock := &lock.Lock{
		Version: 1,
		Tools: map[string]lock.ToolPin{
			"profiled/http/0": {Checksum: checksum},
			"outside/http/0":  {Checksum: checksum},
		},
		MethodsHash: map[string]string{"profiled": "stale"},
	}
	if err := previousLock.SetProjection(previous); err != nil {
		t.Fatal(err)
	}
	if err := lock.Save(lockPath, previousLock); err != nil {
		t.Fatal(err)
	}

	runTestUpdate(t, schemaPath, "dev")

	got, err := lock.Load(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("runUpdate did not write a lock")
	}
	if got.MethodsHash["outside"] == "stale" {
		t.Fatal("out-of-profile method metadata drift was not refreshed")
	}
	if got.Version != lock.CurrentVersion {
		t.Fatalf("lock version = %d, want %d (profiled update left a v2 lock behind)", got.Version, lock.CurrentVersion)
	}
	document, err := got.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	entries := make(map[string]plan.LockProjection, len(document.Entries))
	for _, entry := range document.Entries {
		entries[entry.Tool.Name] = entry
	}
	profiled, ok := entries["profiled"]
	if !ok {
		t.Fatalf("projection entries = %v, want profiled", entries)
	}
	if profiled.Identity.Version == "0.0.0" {
		t.Fatalf("profiled projection = %#v, want freshly resolved identity (stale 0.0.0 survived)", profiled.Identity)
	}
	outside, ok := entries["outside"]
	if !ok {
		t.Fatalf("projection entries = %v, want retained outside entry", entries)
	}
	if outside.Identity.Version == "9.9.9" {
		t.Fatalf("outside projection = %#v, stale identity survived metadata drift", outside.Identity)
	}
	if got.MethodsHash["outside"] == "stale" {
		t.Fatal("out-of-profile method hash was not refreshed")
	}
}

// TestRunUpdateProfileOnV2RequiresCurrentFullCoverage proves that merely
// having a previous v2 lock is not enough to justify another profiled v2
// write. If the current full install closure gained a tool outside the selected
// profile, the previous projection cannot supply that identity and update must
// fail without rewriting the lock.
func TestRunUpdateProfileOnV2RequiresCurrentFullCoverage(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	dir := t.TempDir()
	checksum := "sha256:" + strings.Repeat("a", 64)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.profiled]\ntags = [\"dev\"]\nmethod_only = [\"http\"]\n\n"+
		"[tools.profiled.http]\nurl = \"https://example.com/profiled\"\nchecksum = \""+checksum+"\"\n\n"+
		"[tools.outside]\ntags = [\"other\"]\nmethod_only = [\"http\"]\n\n"+
		"[tools.outside.http]\nurl = \"https://example.com/outside\"\nchecksum = \""+checksum+"\"\n\n"+
		"[tools.added]\ntags = [\"other\"]\nmethod_only = [\"http\"]\n\n"+
		"[tools.added.http]\nurl = \"https://example.com/added\"\nchecksum = \""+checksum+"\"\n")

	seeded := func(name, version string) plan.ResolvedInstallPlan {
		p := plan.New(name, "http", true)
		p.Identity.RequestedVersion = &plan.VersionIntent{Mode: plan.VersionExact, Value: version}
		p.Identity.Version = version
		return p
	}
	previous, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{
		seeded("profiled", "1.0.0"),
		seeded("outside", "1.0.0"),
	})
	if err != nil {
		t.Fatal(err)
	}
	previousLock := &lock.Lock{
		Version: 1,
		Tools: map[string]lock.ToolPin{
			"profiled/http/0": {Checksum: checksum},
			"outside/http/0":  {Checksum: checksum},
		},
		MethodsHash: map[string]string{"profiled": "old", "outside": "old"},
	}
	if err := previousLock.SetProjection(previous); err != nil {
		t.Fatal(err)
	}
	lockPath := lock.DefaultPath(schemaPath)
	if err := lock.Save(lockPath, previousLock); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(lockPath) // #nosec G304 -- test-controlled temp path.
	if err != nil {
		t.Fatal(err)
	}

	if err := runTestUpdateResult(t, schemaPath, "dev"); err == nil {
		t.Fatal("profiled update succeeded with a v2 projection that cannot cover the current full install closure")
	}

	after, err := os.ReadFile(lockPath) // #nosec G304 -- test-controlled temp path.
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("failed profiled update rewrote depengine.lock; want the previous valid v2 lock left untouched")
	}
}

// TestRunUpdateProfileOnV2PrunesRemovedCoverage proves the other side of exact
// coverage: entries for tools no longer in the current full install closure are
// not retained merely because an older v2 document contained them.
func TestRunUpdateProfileOnV2PrunesRemovedCoverage(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	dir := t.TempDir()
	checksum := "sha256:" + strings.Repeat("a", 64)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.profiled]\ntags = [\"dev\"]\nmethod_only = [\"http\"]\n\n"+
		"[tools.profiled.http]\nurl = \"https://example.com/profiled\"\nchecksum = \""+checksum+"\"\n")

	seeded := func(name string) plan.ResolvedInstallPlan {
		p := plan.New(name, "http", true)
		p.Identity.RequestedVersion = &plan.VersionIntent{Mode: plan.VersionExact, Value: "1.0.0"}
		p.Identity.Version = "1.0.0"
		return p
	}
	previous, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{seeded("profiled"), seeded("removed")})
	if err != nil {
		t.Fatal(err)
	}
	previousLock := &lock.Lock{
		Version:     1,
		Tools:       map[string]lock.ToolPin{"profiled/http/0": {Checksum: checksum}},
		MethodsHash: map[string]string{"profiled": "old"},
	}
	if err := previousLock.SetProjection(previous); err != nil {
		t.Fatal(err)
	}
	lockPath := lock.DefaultPath(schemaPath)
	if err := lock.Save(lockPath, previousLock); err != nil {
		t.Fatal(err)
	}

	runTestUpdate(t, schemaPath, "dev")

	got, err := lock.Load(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	document, err := got.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	if err := document.VerifyCoverage([]string{"profiled"}); err != nil {
		t.Fatalf("projection does not exactly cover current install closure: %v", err)
	}
	if len(document.Entries) != 1 || document.Entries[0].Tool.Name != "profiled" {
		t.Fatalf("projection entries = %#v, want only current tool profiled", document.Entries)
	}
}

func TestRunUpdateAcceptsChangedSourceIdentity(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	dir := t.TempDir()
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.demo]\nmethod_only = [\"http\"]\n\n"+
		"[tools.demo.native]\npkg = \"demo\"\nsources = [{ kind = \"brew-tap\", name = \"corp/tools\", url = \"https://example.test/tools.git\", revision = \"0123456789abcdef0123456789abcdef01234567\" }]\n\n"+
		"[tools.demo.http]\nurl = \"https://example.com/demo\"\nchecksum = \"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"\n")
	lockPath := lock.DefaultPath(schemaPath)
	old := &lock.Lock{
		Version:     1,
		Tools:       map[string]lock.ToolPin{},
		MethodsHash: map[string]string{"demo": "stale-method-identity"},
		SourceHash:  map[string]string{"demo/native/0": "stale-source-identity"},
	}
	if err := lock.Save(lockPath, old); err != nil {
		t.Fatal(err)
	}

	runTestUpdate(t, schemaPath, "")

	got, err := lock.Load(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if sourceHash := got.SourceHash["demo/native/0"]; sourceHash == "" || sourceHash == "stale-source-identity" {
		t.Fatalf("SourceHash[demo/native/0] = %q, want updated package-source identity", sourceHash)
	}
	if got.Version != lock.CurrentVersion {
		t.Fatalf("lock version = %d, want %d", got.Version, lock.CurrentVersion)
	}
	document, err := got.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	if len(document.Entries) != 1 || document.Entries[0].Tool.Name != "demo" {
		t.Fatalf("universal projection = %#v, want demo entry", document.Entries)
	}
}

// TestRunUpdatePreservesMaterializedAutoChecksumPin verifies that a canonical
// update carries a previous materialized `sha256:auto` checksum into the v2
// projection, without treating legacy ToolPin data as authoritative.
func TestRunUpdatePreservesMaterializedAutoChecksumPin(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	dir := t.TempDir()
	freshChecksum := "sha256:" + strings.Repeat("d", 64)
	materialized := "sha256:" + strings.Repeat("e", 64)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.auto.http]\nurl = \"https://example.com/auto\"\nchecksum = \"sha256:auto\"\n\n"+
		"[tools.pinned.http]\nurl = \"https://example.com/pinned\"\nchecksum = \""+freshChecksum+"\"\n")

	autoPlan := plan.New("auto", "http", false)
	autoPlan.Artifacts = []plan.Artifact{{URL: "https://example.com/auto", Checksum: materialized}}
	pinnedPlan := plan.New("pinned", "http", false)
	pinnedPlan.Artifacts = []plan.Artifact{{URL: "https://example.com/pinned", Checksum: "sha256:" + strings.Repeat("f", 64)}}
	previousDocument, err := plan.BuildLockDocument([]plan.ResolvedInstallPlan{autoPlan, pinnedPlan})
	if err != nil {
		t.Fatal(err)
	}
	old, err := lock.NewUniversal(previousDocument, map[string]string{"auto": "stale-auto-identity", "pinned": "stale-pinned-identity"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate an older v2 lock with redundant, conflicting v1 pins.
	old.Tools = map[string]lock.ToolPin{
		"auto/http/0":   {Checksum: "sha256:" + strings.Repeat("1", 64)},
		"pinned/http/0": {Checksum: "sha256:" + strings.Repeat("f", 64)},
	}

	lockPath := lock.DefaultPath(schemaPath)
	if err := lock.Save(lockPath, old); err != nil {
		t.Fatal(err)
	}

	runTestUpdate(t, schemaPath, "")

	got, err := lock.Load(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("runUpdate did not write a lock")
	}

	// The projection carries forward the materialized checksum without
	// copying the stale, non-authoritative legacy payload into the new lock.
	if len(got.Tools) != 0 {
		t.Fatalf("update retained legacy pins: %+v", got.Tools)
	}
	if h := got.MethodsHash["auto"]; h == "" || h == "stale-auto-identity" {
		t.Fatalf("auto methods_hash = %q, want freshly computed hash (identity change accepted)", h)
	}
	if h := got.MethodsHash["pinned"]; h == "" || h == "stale-pinned-identity" {
		t.Fatalf("pinned methods_hash = %q, want freshly computed hash", h)
	}
	document, err := got.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	projectedChecksum := func(name string) string {
		entry, ok := document.EntryForTool(name)
		if !ok {
			return ""
		}
		for _, artifact := range entry.Identity.Artifacts {
			if artifact.Checksum != "" {
				return artifact.Checksum
			}
		}
		return ""
	}
	if got := projectedChecksum("auto"); got != materialized {
		t.Fatalf("auto projection checksum = %q, want carried materialized checksum", got)
	}
	if got := projectedChecksum("pinned"); got != freshChecksum {
		t.Fatalf("pinned projection checksum = %q, want fresh %q", got, freshChecksum)
	}
}

func TestRunUpdateRegeneratesUnreadableLock(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	dir := t.TempDir()
	checksum := "sha256:" + strings.Repeat("a", 64)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.demo.http]\nurl = \"https://example.com/demo\"\nchecksum = \""+checksum+"\"\n")
	lockPath := lock.DefaultPath(schemaPath)
	if err := os.WriteFile(lockPath, []byte("not valid toml = ["), 0o600); err != nil {
		t.Fatal(err)
	}

	runTestUpdate(t, schemaPath, "")

	got, err := lock.Load(lockPath)
	if err != nil {
		t.Fatalf("regenerated lock: %v", err)
	}
	if got == nil {
		t.Fatal("runUpdate did not regenerate the unreadable lock")
	}
	if got.Version != lock.CurrentVersion {
		t.Fatalf("regenerated lock version = %d, want canonical version %d", got.Version, lock.CurrentVersion)
	}
	document, err := got.ProjectionDocument()
	if err != nil {
		t.Fatalf("regenerated projection: %v", err)
	}
	entry, ok := document.EntryForTool("demo")
	if !ok || len(entry.Identity.Artifacts) != 1 || entry.Identity.Artifacts[0].Checksum != checksum {
		t.Fatalf("regenerated projection entry = %#v, want artifact checksum %q", entry, checksum)
	}
	if got.MethodsHash["demo"] == "" {
		t.Fatal("regenerated lock is missing the fresh method identity")
	}
}

func TestRunUpdateFailsClosedWhenRequiredChecksumIsUnresolved(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.demo.http]\nurl = \"https://example.com/demo\"\nchecksum = \"sha256:auto\"\n")
	lockPath := lock.DefaultPath(schemaPath)
	if err := runTestUpdateResult(t, schemaPath, ""); err == nil {
		t.Fatal("update accepted unresolved required artifact integrity")
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("lock after unresolved-integrity failure: stat error = %v, want no file", err)
	}
}

func TestRunUpdateMigratesV1LockOnFullUpdate(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	checksum := "sha256:" + strings.Repeat("a", 64)
	schemaPath := writeUpdateTestSchema(t, dir, "schema_version = 1\n\n"+
		"[tools.demo.http]\nurl = \"https://example.com/demo\"\nchecksum = \""+checksum+"\"\n")
	lockPath := lock.DefaultPath(schemaPath)
	previous := &lock.Lock{Version: 1, Tools: map[string]lock.ToolPin{"demo/http/0": {Checksum: checksum}}}
	if err := lock.Save(lockPath, previous); err != nil {
		t.Fatal(err)
	}
	runTestUpdate(t, schemaPath, "")
	got, err := lock.Load(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Version != lock.CurrentVersion {
		t.Fatalf("full update lock = %#v, want v%d migration", got, lock.CurrentVersion)
	}
	if _, err := got.ProjectionDocument(); err != nil {
		t.Fatalf("migrated lock projection: %v", err)
	}
}
