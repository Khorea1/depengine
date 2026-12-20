package app

import (
	"bytes"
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
