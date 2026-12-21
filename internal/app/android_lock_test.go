package app

import (
	"bytes"
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/lock"
	deplog "github.com/Khorea1/depengine/internal/log"
	"github.com/Khorea1/depengine/internal/platform"
)

func TestAndroidEvidenceLockRoundTrip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell detector fixture")
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	detector := filepath.Join(dir, "detector")
	t.Setenv("DEPENGINE_DETECT_SCRIPT", detector)
	detect := func(raw string) {
		writeExecutableFixture(t, detector, "#!/bin/sh\nprintf '%s\\n' '"+raw+"'\n")
	}
	detect(`{"os":"linux","distro_id":"debian"}`)
	artifact := `http={url="https://example.org/demo",checksum="sha256:` + strings.Repeat("a", 64) + `"}`
	// A platform exclusion decides this alternative without needing Android.
	// The fallback is identical under both snapshots.
	path := writeUpdateTestSchema(t, dir, `schema_version=1
 [tools.dev]
 tags=["dev"]
 `+artifact+`
 [tools.demo]
 candidate_order=[{kind="github"},{kind="http"}]
 github={repo="owner/project",asset="demo.zip",when={os=["darwin"],is_android=false}}
 `+artifact)
	runTestUpdate(t, path, "")
	file := lock.DefaultPath(path)
	read := func() *lock.Lock {
		t.Helper()
		lk, err := lock.Load(file)
		if err != nil || lk == nil {
			t.Fatalf("load: %v", err)
		}
		return lk
	}
	old := read()
	if old.AndroidFacts["demo"] != "unknown" || len(old.AndroidFacts) != 1 {
		t.Fatalf("snapshot %v", old.AndroidFacts)
	}
	if err := runFrozenInstallDryRun(t, path, ""); err != nil {
		t.Fatal(err)
	}
	before := readFile(t, file)
	detect(`{"os":"linux","distro_id":"debian","is_android":false}`)
	var log bytes.Buffer
	saved := deplog.Default
	deplog.Default = deplog.New(&log, deplog.LevelInfo)
	t.Cleanup(func() { deplog.Default = saved })
	for name, action := range map[string]func() error{
		"frozen":  func() error { return runFrozenInstallDryRun(t, path, "") },
		"install": func() error { return runTestInstallDryRun(t, path) },
		"profile": func() error { return runTestUpdateResult(t, path, "dev") },
	} {
		log.Reset()
		err := action()
		if err == nil || !strings.Contains(err.Error()+log.String(), "is_android") {
			t.Fatalf("expected named refusal: %v %s", err, &log)
		}
		if name == "profile" && !strings.Contains(log.String(), "lock target changed") {
			t.Fatalf("expected refusal before retention: %s", &log)
		}
		if readFile(t, file) != before {
			t.Fatal("lock changed after refusal")
		}
	}
	runTestUpdate(t, path, "")
	fresh := read()
	if fresh.AndroidFacts["demo"] != "false" || fresh.RetentionHash["demo"] == old.RetentionHash["demo"] || fresh.RetentionHash["dev"] != old.RetentionHash["dev"] || fresh.UniversalProjection != old.UniversalProjection {
		t.Fatal("unexpected identity change")
	}
	if err := runFrozenInstallDryRun(t, path, ""); err != nil {
		t.Fatal(err)
	}
}

func TestAndroidDoctorEvidence(t *testing.T) {
	for _, tc := range []struct {
		fact *bool
		want string
	}{{nil, "unknown"}, {new(false), "no"}, {new(true), "yes"}} {
		if got := doctorHostFromFacts(&platform.Facts{IsAndroid: tc.fact}, "").Android; got != tc.want {
			t.Fatalf("doctor = %q, want %q", got, tc.want)
		}
	}
}

// A dependency_only tool reachable only through an edge disabled by the
// unknown Android fact never executes, so lock coverage must not demand a
// resolvable candidate for it: its exclusive guarded method would otherwise
// fail update and frozen validation for a tool that cannot run. The same
// tool behind an active edge still blocks, proving coverage follows the
// executable target rather than skipping dependency_only tools wholesale.
func TestInactiveEdgeDependencyOnlyDoesNotBlockUpdateOrFrozen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell detector fixture")
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	detector := filepath.Join(dir, "detector")
	t.Setenv("DEPENGINE_DETECT_SCRIPT", detector)
	writeExecutableFixture(t, detector, "#!/bin/sh\nprintf '%s\\n' '{\"os\":\"linux\",\"distro_id\":\"debian\"}'\n")
	root := `http={url="https://example.org/root",checksum="sha256:` + strings.Repeat("a", 64) + `"}`
	helper := `http={url="https://example.org/helper",checksum="sha256:` + strings.Repeat("b", 64) + `",when={is_android=true}}`
	schema := func(edge string) string {
		return "schema_version=1\n[tools.root]\nrequires=[\"helper\"]\n" + edge + root + "\n[tools.helper]\ndependency_only=true\n" + helper + "\n"
	}

	path := writeUpdateTestSchema(t, dir, schema("requires_when={helper={is_android=true}}\n"))
	runTestUpdate(t, path, "")
	lk, err := lock.Load(lock.DefaultPath(path))
	if err != nil || lk == nil {
		t.Fatalf("load lock: %v", err)
	}
	document, err := lk.ProjectionDocument()
	if err != nil {
		t.Fatal(err)
	}
	if err := document.VerifyCoverage([]string{"root"}); err != nil {
		t.Fatalf("projection coverage = %+v, want only root: %v", document.Entries, err)
	}
	if err := runFrozenInstallDryRun(t, path, ""); err != nil {
		t.Fatalf("frozen install blocked by inactive-edge dependency: %v", err)
	}

	activeDir := t.TempDir()
	activePath := writeUpdateTestSchema(t, activeDir, schema(""))
	if err := runTestUpdateResult(t, activePath, ""); err == nil {
		t.Fatal("update accepted an actively required dependency with an undecidable exclusive method")
	}
}

// Android evidence drift on one pin must refuse only that pin: status and
// audit keep reporting every other tool with the drift named, upgrade
// --only an unrelated tool proceeds, and a profile update that recalculates
// the drifted tool refreshes its snapshot instead of demanding a full
// update. A profile that would retain the drifted pin still refuses (see
// TestAndroidEvidenceLockRoundTrip).
func TestAndroidDriftRefusesOnlyAffectedPin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell detector fixture")
	}
	fixture := func(t *testing.T) (string, func(string)) {
		t.Helper()
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		dir := t.TempDir()
		detector := filepath.Join(dir, "detector")
		t.Setenv("DEPENGINE_DETECT_SCRIPT", detector)
		detect := func(raw string) {
			writeExecutableFixture(t, detector, "#!/bin/sh\nprintf '%s\\n' '"+raw+"'\n")
		}
		detect(`{"os":"linux","distro_id":"debian"}`)
		artifact := `http={url="https://example.org/demo",checksum="sha256:` + strings.Repeat("a", 64) + `"}`
		path := writeUpdateTestSchema(t, dir, `schema_version=1
 [tools.dev]
 tags=["dev"]
 `+artifact+`
 [tools.demo]
 tags=["guarded"]
 candidate_order=[{kind="github"},{kind="http"}]
 github={repo="owner/project",asset="demo.zip",when={os=["darwin"],is_android=false}}
 `+artifact)
		runTestUpdate(t, path, "")
		detect(`{"os":"linux","distro_id":"debian","is_android":false}`)
		return path, detect
	}

	t.Run("status reports other tools with drift named", func(t *testing.T) {
		path, _ := fixture(t)
		manifest, format := "", "json"
		noManifest, orphans, quiet := true, false, true
		var err error
		out := captureStdout(t, func() {
			err = runStatus(context.Background(), &path, &manifest, &noManifest, &format, &orphans, &quiet, nil)
		})
		if err != nil {
			t.Fatalf("status aborted on one drifted pin: %v", err)
		}
		for _, want := range []string{`"name": "dev"`, `"name": "demo"`, "is_android"} {
			if !strings.Contains(out, want) {
				t.Fatalf("status report %s does not contain %s", out, want)
			}
		}
	})

	t.Run("audit reports other tools with drift named", func(t *testing.T) {
		path, _ := fixture(t)
		report, _ := runAuditForTest(t, path, "json", false)
		if findAuditFinding(report, "E_STATE_PROBE_FAILED") != nil {
			t.Fatalf("audit state section aborted on one drifted pin: %+v", report.Findings)
		}
		var demoDrift, devRow bool
		for _, finding := range report.Findings {
			if finding.Tool == "demo" && strings.Contains(finding.Message, "is_android") {
				demoDrift = true
			}
			if finding.Tool == "dev" {
				devRow = true
			}
		}
		if !demoDrift || !devRow {
			t.Fatalf("audit findings demoDrift=%v devRow=%v: %+v", demoDrift, devRow, report.Findings)
		}
	})

	t.Run("upgrade only unrelated tool proceeds", func(t *testing.T) {
		path, _ := fixture(t)
		err := runUpgrade(context.Background(), upgradeOptions{
			schema: path, only: "dev", noManifest: true, dryRun: true, force: true, quiet: true,
		})
		if err != nil {
			t.Fatalf("upgrade --only dev blocked by demo drift: %v", err)
		}
	})

	t.Run("profile recalculating drifted tool proceeds", func(t *testing.T) {
		path, _ := fixture(t)
		if err := runTestUpdateResult(t, path, "guarded"); err != nil {
			t.Fatalf("profile update recalculating demo blocked by its own drift: %v", err)
		}
		lk, err := lock.Load(lock.DefaultPath(path))
		if err != nil || lk == nil {
			t.Fatalf("load lock: %v", err)
		}
		if lk.AndroidFacts["demo"] != "false" {
			t.Fatalf("snapshot not refreshed: %v", lk.AndroidFacts)
		}
	})
}
