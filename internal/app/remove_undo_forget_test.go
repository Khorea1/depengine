package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	osexec "os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
	"github.com/spf13/cobra"
)

// runCommand executes a depengine command in a child process of the test
// binary. The child env is scrubbed of the
// state/Go/home variables the tests control and re-set from `extraEnv`, so
// every scenario is hermetic: temp XDG_STATE_HOME, fake GOBIN dir, no
// network, no real package managers.
func runCommand(t *testing.T, cmd string, extraEnv []string, args ...string) (int, string) {
	t.Helper()
	var out strings.Builder
	code := runCommandTo(t, cmd, extraEnv, &out, &out, args...)
	return code, out.String()
}

func runCommandStreams(t *testing.T, cmd string, extraEnv []string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr strings.Builder
	code := runCommandTo(t, cmd, extraEnv, &stdout, &stderr, args...)
	return code, stdout.String(), stderr.String()
}

func runCommandTo(t *testing.T, cmd string, extraEnv []string, stdout, stderr io.Writer, args ...string) int {
	t.Helper()
	c := osexec.Command(os.Args[0], "-test.run=^TestCommandHelperSubprocess$") // #nosec G204 G702 -- test intentionally launches the current test binary as a controlled helper subprocess.

	scrubbed := map[string]bool{
		"XDG_STATE_HOME":     true,
		"XDG_CACHE_HOME":     true,
		"XDG_CONFIG_HOME":    true,
		"GOBIN":              true,
		"GOPATH":             true,
		"HOME":               true,
		"USERPROFILE":        true,
		"TEST_TELEMETRY_DIR": true,
		"DEPENGINE_MANIFEST": true,
	}
	var env []string
	for _, kv := range os.Environ() {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		if !scrubbed[key] {
			env = append(env, kv)
		}
	}
	telemetryDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(telemetryDir, "mode"), []byte("off"), 0o600); err != nil {
		t.Fatalf("disable Go telemetry for helper: %v", err)
	}
	env = append(env, "TEST_TELEMETRY_DIR="+telemetryDir)
	env = append(env, "DEPENGINE_TEST_HELPER=1")
	env = append(env, "DEPENGINE_TEST_HELPER_CMD="+cmd)
	env = append(env, "DEPENGINE_TEST_ARGS="+strings.Join(args, "\x1f"))
	env = append(env, extraEnv...)
	// macOS resolves os.UserConfigDir and os.UserCacheDir from HOME; keep the
	// child hermetic even when a scenario only overrides XDG paths.
	home := t.TempDir()
	if !envContainsKey(env, "HOME") {
		env = append(env, "HOME="+home)
	}
	if !envContainsKey(env, "USERPROFILE") {
		env = append(env, "USERPROFILE="+home)
	}
	c.Env = env

	c.Stdout = stdout
	c.Stderr = stderr
	err := c.Run()
	code := 0
	if err != nil {
		var ee *osexec.ExitError
		if !errors.As(err, &ee) {
			t.Fatalf("helper failed to start: %v", err)
		}
		code = ee.ExitCode()
	}
	return code
}

func envContainsKey(env []string, key string) bool {
	prefix := key + "="
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			return true
		}
	}
	return false
}

// TestCommandHelperSubprocess is not a real test — it is the entry point for
// the subprocess invocations issued by runCommand. It dispatches to the
// command named by DEPENGINE_TEST_HELPER_CMD with the positional arguments
// that follow the -test.run flag on the command line.
func TestCommandHelperSubprocess(t *testing.T) {
	if os.Getenv("DEPENGINE_TEST_HELPER") != "1" {
		t.Skip("subprocess entry point; run indirectly via runCommand")
	}
	var args []string
	if encoded := os.Getenv("DEPENGINE_TEST_ARGS"); encoded != "" {
		args = strings.Split(encoded, "\x1f")
	}
	switch cmd := os.Getenv("DEPENGINE_TEST_HELPER_CMD"); cmd {
	case "install":
		runViaCobra(newInstallCmd(), args)
	case "remove":
		runViaCobra(newRemoveCmd(), args)
	case "undo":
		runViaCobra(newUndoCmd(), args)
	case "forget":
		runViaCobra(newForgetCmd(), args)
	case "upgrade":
		runViaCobra(newUpgradeCmd(), args)
	case "graph":
		runViaCobra(newGraphCmd(), args)
	case "validate":
		runViaCobra(newValidateCmd(), args)
	case "update":
		runViaCobra(newUpdateCmd(), args)
	case "why":
		runViaCobra(newWhyCmd(), args)
	case "check":
		runViaCobra(newCheckCmd(), args)
	case "status":
		runViaCobra(newStatusCmd(), args)
	case "diff":
		runViaCobra(newDiffCmd(), args)
	case "doctor":
		runViaCobra(newDoctorCmd(), args)
	case "audit":
		runViaCobra(newAuditCmd(), args)
	case "journal":
		runViaCobra(newJournalCmd(), args)
	case "sbom":
		runViaCobra(newSBOMCmd(), args)
	default:
		os.Exit(99)
	}
	// A successful command returns here.
	os.Exit(0)
}

// runViaCobra executes a single cobra.Command the same way the real CLI
// does (parse args, then RunE), so these tests exercise the exact code path
// `depengine remove|undo|forget|upgrade ...` runs, flag parsing included.
func runViaCobra(cmd *cobra.Command, args []string) {
	cmd.SetArgs(NormalizeArgs(args))
	if err := cmd.Execute(); err != nil {
		var exitErr *ExitError
		if !errors.As(err, &exitErr) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(exitErr.Code)
	}
}

func TestLifecycleDeprecationNotice(t *testing.T) {
	for _, tc := range []struct {
		command string
		args    []string
	}{
		{"undo", []string{"--list"}},
		{"upgrade", []string{"--dry-run", "--schema", filepath.Join(t.TempDir(), "missing.toml")}},
	} {
		t.Run(tc.command, func(t *testing.T) {
			home := t.TempDir()
			env := []string{"HOME=" + home, "XDG_STATE_HOME=" + home, "LANGUAGE=en", "LC_ALL=C"}
			_, stdout, stderr := runCommandStreams(t, tc.command, env, tc.args...)
			if strings.Contains(stdout, "warning: depengine") || !strings.Contains(stderr, "warning: depengine "+tc.command+" is deprecated") {
				t.Fatalf("deprecation notice: stdout=%q stderr=%q", stdout, stderr)
			}
			_, _, stderr = runCommandStreams(t, tc.command, env, append(tc.args, "--format=json")...)
			if strings.Contains(stderr, "warning: depengine") {
				t.Fatalf("machine output received a human warning: %q", stderr)
			}
			code, stdout, _ := runCommandStreams(t, tc.command, env, "--help")
			if code != 0 || !strings.Contains(stdout, "Deprecated:") {
				t.Fatalf("help: code=%d stdout=%q", code, stdout)
			}
		})
	}
}

func TestUndoRejectsMissingSnapshotWithoutChangingState(t *testing.T) {
	home := t.TempDir()
	tool := goToolState()
	tool.ObservedOnly = true
	writeTestState(t, home, map[string]state.ToolState{"gostr": tool})
	statePath := filepath.Join(home, "depengine", "state.json")
	before, err := os.ReadFile(statePath) // #nosec G304 -- test temp file path.
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCommandStreams(t, "undo",
		[]string{"HOME=" + home, "XDG_STATE_HOME=" + home, "XDG_CONFIG_HOME=" + home},
		"--snapshot", filepath.Join(home, "missing.json"), "--json")
	if code != 3 {
		t.Fatalf("undo exit = %d, want 3; stdout=%q stderr=%q", code, stdout, stderr)
	}
	after, err := os.ReadFile(statePath) // #nosec G304 -- test temp file path.
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("undo changed state for a missing snapshot")
	}
}

func writeTestState(t *testing.T, stateHome string, tools map[string]state.ToolState) {
	t.Helper()
	writeTestFullState(t, stateHome, state.State{Version: state.CurrentVersion, Tools: tools})
}

func writeTestFullState(t *testing.T, stateHome string, st state.State) {
	t.Helper()
	dir := filepath.Join(stateHome, "depengine")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := marshalTestFullState(t, st)
	if err := os.WriteFile(filepath.Join(dir, "state.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func marshalTestState(t *testing.T, tools map[string]state.ToolState) []byte {
	t.Helper()
	return marshalTestFullState(t, state.State{Version: state.CurrentVersion, Tools: tools})
}

func marshalTestFullState(t *testing.T, st state.State) []byte {
	t.Helper()
	canonical, err := json.Marshal(&st)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(canonical)
	st.Checksum = hex.EncodeToString(sum[:])
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func loadTestState(t *testing.T, stateHome string) state.State {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(stateHome, "depengine", "state.json")) // #nosec G304 -- fixture-controlled path; no untrusted runtime input crosses this test boundary.
	if err != nil {
		t.Fatal(err)
	}
	var st state.State
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func writeTestSnapshot(t *testing.T, stateHome string, tools map[string]state.ToolState) {
	t.Helper()
	dir := filepath.Join(stateHome, "depengine", "snapshots")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := marshalTestState(t, tools)
	// Snapshot filenames embed a parseable timestamp; this one sorts as the
	// (only, therefore newest) snapshot.
	if err := os.WriteFile(filepath.Join(dir, "state-20260101T000000.000000000.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

// fakeBinary builds a small real Go executable so `go version -m` can verify
// its package identity. A shell-script placeholder would make the removal
// scenario test an invalid installation rather than the intended lifecycle.
func fakeBinary(t *testing.T, binDir, name string) string {
	t.Helper()
	module := "example.test"
	if name == "stringer" {
		module = "golang.org/x/tools"
	}
	moduleDir := t.TempDir()
	commandDir := filepath.Join(moduleDir, "cmd", name)
	if err := os.MkdirAll(commandDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), []byte("module "+module+"\n\ngo 1.27\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(commandDir, "main.go"), []byte("package main\nfunc main() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(binDir, name)
	// -mod=mod isolates this temporary standalone module from the repository's
	// offline vendor mode. No external dependencies are needed.
	res := (run.OSExecRunner{}).RunInDir(context.Background(), moduleDir, "go", "build", "-mod=mod", "-o", path, "./cmd/"+strings.TrimSuffix(name, ".exe"))
	if err := run.CheckResult(res, "build Go test binary"); err != nil {
		t.Fatalf("build Go fixture %s: %v", name, err)
	}
	return path
}

func goBinEnvironment(binDir string) []string {
	return []string{"GOBIN=" + binDir, "PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH")}
}

func goToolState() state.ToolState {
	return state.ToolState{
		Method:          "go",
		MethodKind:      "go",
		InstalledAt:     "2026-08-01T00:00:00Z",
		OwnerSchemaPath: "/project/schema.toml",
		Config:          map[string]any{"pkg": "golang.org/x/tools/cmd/stringer"},
	}
}

// TestRemoveGoTool removes a go-installed tool: the binary must be deleted
// from GOBIN, the state entry removed, and the command must exit 0.
func TestRemoveGoTool(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	bin := fakeBinary(t, binDir, "stringer")

	writeTestState(t, stateHome, map[string]state.ToolState{"gostr": goToolState()})

	code, out := runCommand(t, "remove",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
		"gostr",
	)

	if code != 0 {
		t.Fatalf("remove gostr exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(bin); !os.IsNotExist(err) {
		t.Fatalf("binary %s still present after remove (err=%v)", bin, err)
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["gostr"]; ok {
		t.Fatalf("state still contains gostr after remove: %+v", st.Tools)
	}
}

// TestRemoveHTTPToolFailsClosedWithoutOwnership verifies that HTTP removal
// without persisted payload ownership preserves both the binary and state entry.
func TestRemoveHTTPToolFailsClosedWithoutOwnership(t *testing.T) {
	stateHome := t.TempDir()
	homeDir := t.TempDir()
	sharedDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(sharedDir, 0700); err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(sharedDir, "httptool")
	if err := os.WriteFile(binPath, []byte("fake"), 0600); err != nil {
		t.Fatal(err)
	}

	httpState := state.ToolState{
		Method: "http", MethodKind: "http", InstalledAt: "2026-08-01T00:00:00Z",
		Config: map[string]any{"url": "https://example.invalid/tool.tar.gz", "extract_to": sharedDir},
	}
	writeTestState(t, stateHome, map[string]state.ToolState{"httptool": httpState})

	code, out := runCommand(t, "remove",
		[]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir},
		"httptool",
	)
	if code == 0 {
		t.Fatalf("remove without recorded ownership succeeded: %s", out)
	}
	got, err := os.ReadFile(binPath) // #nosec G304 -- path is a test-owned file under t.TempDir().
	if err != nil {
		t.Fatalf("unowned binary was removed: %v", err)
	}
	if string(got) != "fake" {
		t.Fatalf("unowned binary bytes = %q, want %q", got, "fake")
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["httptool"]; !ok {
		t.Fatalf("state entry should remain after refused removal: %+v", st.Tools)
	}
}

// TestRemoveNonexistent removes a tool that was never installed: warning
// output and exit 1.
func TestRemoveNonexistent(t *testing.T) {
	stateHome := t.TempDir()
	homeDir := t.TempDir()
	writeTestState(t, stateHome, map[string]state.ToolState{})

	code, out := runCommand(t, "remove",
		[]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir},
		"never-installed",
	)

	if code != 1 {
		t.Fatalf("remove nonexistent exit = %d, want 1 (output: %s)", code, out)
	}
	if !strings.Contains(out, "nothing to remove") {
		t.Fatalf("output should warn that the tool is not installed, got: %s", out)
	}
}

// TestUndoGoTool reverts to a snapshot taken before the go tool was installed:
// the binary must be removed, the state reverted, and the command must exit 0.
func TestUndoGoTool(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	bin := fakeBinary(t, binDir, "stringer")

	writeTestState(t, stateHome, map[string]state.ToolState{"gostr": goToolState()})
	writeTestSnapshot(t, stateHome, map[string]state.ToolState{})

	code, out := runCommand(t, "undo",
		[]string{"XDG_STATE_HOME=" + stateHome, "GOBIN=" + binDir, "HOME=" + homeDir},
	)

	if code != 0 {
		t.Fatalf("undo exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(bin); !os.IsNotExist(err) {
		t.Fatalf("binary %s still present after undo (err=%v)", bin, err)
	}
	st := loadTestState(t, stateHome)
	if len(st.Tools) != 0 {
		t.Fatalf("state should be reverted to the empty snapshot, got: %+v", st.Tools)
	}
}

// TestUndoRefusesLegacyGoToolWithoutProvenance verifies that undo applies the
// same provenance gate as remove: a record without OwnerSchemaPath is refused,
// the binary survives, and the tracked record stays in state.
func TestUndoRefusesLegacyGoToolWithoutProvenance(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	bin := fakeBinary(t, binDir, "stringer")

	legacy := goToolState()
	legacy.OwnerSchemaPath = ""
	writeTestState(t, stateHome, map[string]state.ToolState{"gostr": legacy})
	writeTestSnapshot(t, stateHome, map[string]state.ToolState{})

	code, out := runCommand(t, "undo",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir, "XDG_CONFIG_HOME=" + t.TempDir()}, goBinEnvironment(binDir)...),
	)
	if code != 1 {
		t.Fatalf("undo legacy exit = %d, want 1 (output: %s)", code, out)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("legacy binary was removed despite missing provenance: %v", err)
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["gostr"]; !ok {
		t.Fatal("legacy record lost its tracking after refused undo")
	}
}

// TestUndoWithoutSnapshot runs undo with no snapshot available: exit 1 and a
// 'no snapshot available' message.
func TestUndoWithoutSnapshot(t *testing.T) {
	stateHome := t.TempDir()
	homeDir := t.TempDir()
	writeTestState(t, stateHome, map[string]state.ToolState{"gostr": goToolState()})

	code, out := runCommand(t, "undo",
		[]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir},
	)

	if code != 1 {
		t.Fatalf("undo without snapshot exit = %d, want 1 (output: %s)", code, out)
	}
	if !strings.Contains(out, "no snapshot available") {
		t.Fatalf("output should mention missing snapshot, got: %s", out)
	}
}

// TestForgetGoTool forgets a go tool: state entry cleared but the binary
// stays on disk, exit 0.
func TestForgetGoTool(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	bin := fakeBinary(t, binDir, "stringer")

	writeTestState(t, stateHome, map[string]state.ToolState{"gostr": goToolState()})

	code, out := runCommand(t, "forget",
		[]string{"XDG_STATE_HOME=" + stateHome, "GOBIN=" + binDir, "HOME=" + homeDir},
		"gostr",
	)

	if code != 0 {
		t.Fatalf("forget exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("forget must keep the binary on disk, got stat error: %v", err)
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["gostr"]; ok {
		t.Fatalf("state still contains gostr after forget: %+v", st.Tools)
	}
}

// TestForgetReleasesOwnedResourceClaims forgets a tracked owner while leaving
// its shared prerequisite untouched on the host. The forgotten name must not
// keep a phantom reference that prevents later prerequisite cleanup.
func TestForgetReleasesOwnedResourceClaims(t *testing.T) {
	stateHome := t.TempDir()
	homeDir := t.TempDir()
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"owner":  prerequisiteGoToolState("example.test/cmd/owner", true),
			"helper": prerequisiteGoToolState("example.test/cmd/helper", false),
		},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
		}},
	})

	code, out := runCommand(t, "forget", []string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, "owner")
	if code != 0 {
		t.Fatalf("forget exit = %d, want 0 (output: %s)", code, out)
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["owner"]; ok {
		t.Fatal("forgotten tool remains tracked")
	}
	if _, ok := st.Tools["helper"]; !ok {
		t.Fatal("forget dropped the unrelated prerequisite's tracking")
	}
	if len(st.OwnedResources) != 1 {
		t.Fatalf("owned resources = %#v, want the retained prerequisite record", st.OwnedResources)
	}
	if got := st.OwnedResources[0]; got.Resource != resource || got.RefCount() != 0 {
		t.Fatalf("owned prerequisite after forget = %#v, want zero-ref %s", got, resource.Key)
	}
}

func TestForgetRequiredPrerequisiteWarnsAndRetainsClaims(t *testing.T) {
	stateHome := t.TempDir()
	homeDir := t.TempDir()
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"helper": prerequisiteGoToolState("example.test/cmd/helper", false),
			"owner":  prerequisiteGoToolState("example.test/cmd/owner", true),
		},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
		}},
	})

	code, out := runCommand(t, "forget", []string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, "helper")
	if code != 0 {
		t.Fatalf("forget helper exit = %d, want 0 (output: %s)", code, out)
	}
	if !strings.Contains(out, "still required") {
		t.Fatalf("output should warn about dependents, got: %s", out)
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["owner"]; !ok {
		t.Fatal("forget dropped the dependent owner's tracking")
	}
	if len(st.OwnedResources) != 1 || !reflect.DeepEqual(st.OwnedResources[0].Dependents, []string{"owner"}) {
		t.Fatalf("owned resources after forget = %#v, want owner's retained claim", st.OwnedResources)
	}
}

func TestRemoveDryRunDoesNotWriteStateOrCreateLock(t *testing.T) {
	stateHome := t.TempDir()
	homeDir := t.TempDir()
	binDir := t.TempDir()
	fakeBinary(t, binDir, "stringer")
	writeTestState(t, stateHome, map[string]state.ToolState{"gostr": goToolState()})

	statePath := filepath.Join(stateHome, "depengine", "state.json")
	before, err := os.ReadFile(statePath) // #nosec G304 -- fixture-controlled path; no untrusted runtime input crosses this test boundary.
	if err != nil {
		t.Fatal(err)
	}

	code, out := runCommand(t, "remove",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
		"--dry-run", "gostr",
	)
	if code != 0 {
		t.Fatalf("remove dry-run exit = %d, want 0 (output: %s)", code, out)
	}
	if !strings.Contains(out, "would remove") {
		t.Fatalf("output should describe planned removal, got: %s", out)
	}

	after, err := os.ReadFile(statePath) // #nosec G304 -- fixture-controlled path; no untrusted runtime input crosses this test boundary.
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("remove --dry-run rewrote state.json")
	}
	if _, err := os.Stat(statePath + ".lock"); !os.IsNotExist(err) {
		t.Fatalf("remove --dry-run created state lock file (err=%v)", err)
	}
}

func prerequisiteGoToolState(pkg string, rootRequested bool) state.ToolState {
	return state.ToolState{
		Method:          "go",
		MethodKind:      "go",
		InstalledAt:     "2026-08-01T00:00:00Z",
		RootRequested:   rootRequested,
		OwnerSchemaPath: "/project/schema.toml",
		Config:          map[string]any{"pkg": pkg},
	}
}

func TestRemoveLastOwnerRetainsPrerequisiteUntilExplicitRemoval(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	ownerBin := fakeBinary(t, binDir, "owner")
	helperBin := fakeBinary(t, binDir, "helper")
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"owner":  prerequisiteGoToolState("example.test/cmd/owner", true),
			"helper": prerequisiteGoToolState("example.test/cmd/helper", false),
		},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
		}},
	})

	env := append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...)
	if code, out := runCommand(t, "remove", env, "--dry-run", "owner"); code != 0 || !strings.Contains(out, "would retain prerequisite") {
		t.Fatalf("dry-run did not report retained prerequisite: exit=%d output=%s", code, out)
	}
	code, out := runCommand(t, "remove", env,
		"owner",
	)
	if code != 0 {
		t.Fatalf("remove owner exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(ownerBin); !os.IsNotExist(err) {
		t.Fatalf("owner binary remains: %v", err)
	}
	if _, err := os.Stat(helperBin); err != nil {
		t.Fatalf("prerequisite was removed without a request: %v", err)
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["helper"]; !ok || len(st.OwnedResources) != 1 || st.OwnedResources[0].RefCount() != 0 {
		t.Fatalf("prerequisite tracking not retained: tools=%#v resources=%#v", st.Tools, st.OwnedResources)
	}
	if !strings.Contains(out, "retaining prerequisite") {
		t.Fatalf("output should report retained prerequisite, got: %s", out)
	}
	if code, out := runCommand(t, "remove", env, "helper"); code != 0 {
		t.Fatalf("explicit prerequisite removal exit = %d: %s", code, out)
	}
	if _, err := os.Stat(helperBin); !os.IsNotExist(err) {
		t.Fatalf("explicitly removed prerequisite remains: %v", err)
	}
	st = loadTestState(t, stateHome)
	if len(st.Tools) != 0 || len(st.OwnedResources) != 0 {
		t.Fatalf("state after explicit prerequisite removal = tools:%#v resources:%#v", st.Tools, st.OwnedResources)
	}
}

// TestRemoveOwnerAfterForgottenPrerequisiteSucceeds covers the forgotten-helper
// case: the claim is released, but the untracked prerequisite cannot be
// verified or removed. Owner removal must still succeed and retain the record.
// TestRemoveDryRunReportsUntrackedPrerequisiteRetention keeps dry-run aligned
// with the real path, which retains a prerequisite that is no longer tracked.
func TestForgetOrphanedPrerequisiteRecord(t *testing.T) {
	stateHome := t.TempDir()
	homeDir := t.TempDir()
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version:        state.CurrentVersion,
		Tools:          map[string]state.ToolState{},
		OwnedResources: []plan.OwnedResourceState{{Resource: resource, Ownership: plan.OwnershipDepengine}},
	})

	code, out := runCommand(t, "forget", []string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, "helper")
	if code != 0 {
		t.Fatalf("forget orphaned prerequisite exit = %d, want 0 (output: %s)", code, out)
	}
	st := loadTestState(t, stateHome)
	if len(st.OwnedResources) != 0 {
		t.Fatalf("owned resources = %#v, want the zero-ref record dropped", st.OwnedResources)
	}
}

func TestForgetReleasesDanglingDependentClaim(t *testing.T) {
	stateHome := t.TempDir()
	homeDir := t.TempDir()
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools:   map[string]state.ToolState{},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"ghost"},
		}},
	})

	code, out := runCommand(t, "forget", []string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, "ghost")
	if code != 0 {
		t.Fatalf("forget dangling dependent exit = %d, want 0 (output: %s)", code, out)
	}
	st := loadTestState(t, stateHome)
	if len(st.OwnedResources) != 1 || st.OwnedResources[0].RefCount() != 0 {
		t.Fatalf("owned resources = %#v, want the retained zero-ref record", st.OwnedResources)
	}
}

func TestForgetOrphanedPrerequisiteRefusesClaimedRecord(t *testing.T) {
	stateHome := t.TempDir()
	homeDir := t.TempDir()
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools:   map[string]state.ToolState{"owner": prerequisiteGoToolState("example.test/cmd/owner", true)},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
		}},
	})

	code, out := runCommand(t, "forget", []string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, "helper")
	if code != 1 {
		t.Fatalf("forget claimed prerequisite exit = %d, want 1 (output: %s)", code, out)
	}
	st := loadTestState(t, stateHome)
	if len(st.OwnedResources) != 1 || st.OwnedResources[0].RefCount() != 1 {
		t.Fatalf("owned resources = %#v, want the claimed record retained", st.OwnedResources)
	}
}

func TestRemoveDryRunReportsUntrackedPrerequisiteRetention(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	fakeBinary(t, binDir, "owner")
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"owner": prerequisiteGoToolState("example.test/cmd/owner", true),
		},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
		}},
	})

	code, out := runCommand(t, "remove",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
		"--dry-run", "owner",
	)
	if code != 0 {
		t.Fatalf("remove --dry-run exit = %d, want 0 (output: %s)", code, out)
	}
	if !strings.Contains(out, "would retain prerequisite") {
		t.Fatalf("dry-run should report retained prerequisite, got: %s", out)
	}
}

func TestRemoveOwnerAfterForgottenPrerequisiteSucceeds(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	ownerBin := fakeBinary(t, binDir, "owner")
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"owner": prerequisiteGoToolState("example.test/cmd/owner", true),
		},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
		}},
	})

	code, out := runCommand(t, "remove",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
		"owner",
	)
	if code != 0 {
		t.Fatalf("remove owner with forgotten helper exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(ownerBin); !os.IsNotExist(err) {
		t.Fatalf("owner binary still present (err=%v)", err)
	}
	st := loadTestState(t, stateHome)
	if len(st.OwnedResources) != 1 || st.OwnedResources[0].RefCount() != 0 {
		t.Fatalf("owned resources = %#v, want retained zero-ref prerequisite", st.OwnedResources)
	}
	if !strings.Contains(out, "retaining prerequisite") {
		t.Fatalf("output should report the retained prerequisite, got: %s", out)
	}
}

func TestRemoveOwnerRetainsPrerequisiteRequestedAsRoot(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	ownerBin := fakeBinary(t, binDir, "owner")
	helperBin := fakeBinary(t, binDir, "helper")
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"owner":  prerequisiteGoToolState("example.test/cmd/owner", true),
			"helper": prerequisiteGoToolState("example.test/cmd/helper", true),
		},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
		}},
	})

	code, out := runCommand(t, "remove",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
		"owner",
	)
	if code != 0 {
		t.Fatalf("remove owner exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(ownerBin); !os.IsNotExist(err) {
		t.Fatalf("owner binary still present (err=%v)", err)
	}
	if _, err := os.Stat(helperBin); err != nil {
		t.Fatalf("root-requested helper should remain installed: %v", err)
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["helper"]; !ok {
		t.Fatalf("root-requested helper missing from state: %#v", st.Tools)
	}
	if len(st.OwnedResources) != 1 || st.OwnedResources[0].Resource != resource || st.OwnedResources[0].RefCount() != 0 {
		t.Fatalf("root-requested prerequisite state = %#v, want retained zero-ref resource", st.OwnedResources)
	}
}

func TestRemoveTrackedPrerequisiteWithLiveOwnerFailsClosed(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	helperBin := fakeBinary(t, binDir, "helper")
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"owner":  prerequisiteGoToolState("example.test/cmd/owner", true),
			"helper": prerequisiteGoToolState("example.test/cmd/helper", false),
		},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
		}},
	})

	code, out := runCommand(t, "remove",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
		"helper",
	)
	if code != 1 {
		t.Fatalf("remove live prerequisite exit = %d, want 1 (output: %s)", code, out)
	}
	if _, err := os.Stat(helperBin); err != nil {
		t.Fatalf("live prerequisite binary should remain: %v", err)
	}
	if !strings.Contains(out, "still required by tracked tools") {
		t.Fatalf("output should explain dependency blocker, got: %s", out)
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["helper"]; !ok || len(st.OwnedResources) != 1 || st.OwnedResources[0].RefCount() != 1 {
		t.Fatalf("failed removal mutated prerequisite state: tools=%#v resources=%#v", st.Tools, st.OwnedResources)
	}
}

func TestExplicitRemoveOfRetainedRootPrerequisiteFinalizesOwnership(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	helperBin := fakeBinary(t, binDir, "helper")
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"helper": prerequisiteGoToolState("example.test/cmd/helper", true),
		},
		OwnedResources: []plan.OwnedResourceState{{Resource: resource, Ownership: plan.OwnershipDepengine}},
	})

	code, out := runCommand(t, "remove",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
		"helper",
	)
	if code != 0 {
		t.Fatalf("remove retained root prerequisite exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(helperBin); !os.IsNotExist(err) {
		t.Fatalf("helper binary still present (err=%v)", err)
	}
	st := loadTestState(t, stateHome)
	if len(st.Tools) != 0 || len(st.OwnedResources) != 0 {
		t.Fatalf("state after explicit helper removal = tools:%#v resources:%#v, want empty", st.Tools, st.OwnedResources)
	}
}

func TestSharedPrerequisiteRetainedAfterLastOwner(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	fakeBinary(t, binDir, "a")
	fakeBinary(t, binDir, "b")
	helperBin := fakeBinary(t, binDir, "helper")
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"a":      prerequisiteGoToolState("example.test/cmd/a", true),
			"b":      prerequisiteGoToolState("example.test/cmd/b", true),
			"helper": prerequisiteGoToolState("example.test/cmd/helper", false),
		},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"a", "b"},
		}},
	})
	env := append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...)

	if code, out := runCommand(t, "remove", env, "a"); code != 0 {
		t.Fatalf("remove a exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(helperBin); err != nil {
		t.Fatalf("shared helper removed before last owner: %v", err)
	}
	st := loadTestState(t, stateHome)
	if len(st.OwnedResources) != 1 || !reflect.DeepEqual(st.OwnedResources[0].Dependents, []string{"b"}) {
		t.Fatalf("after first owner resources = %#v, want helper claimed by b", st.OwnedResources)
	}

	if code, out := runCommand(t, "remove", env, "b"); code != 0 {
		t.Fatalf("remove b exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(helperBin); err != nil {
		t.Fatalf("helper removed after last owner: %v", err)
	}
	st = loadTestState(t, stateHome)
	if _, ok := st.Tools["helper"]; !ok || len(st.OwnedResources) != 1 || st.OwnedResources[0].RefCount() != 0 {
		t.Fatalf("after last owner state = tools:%#v resources:%#v, want retained helper", st.Tools, st.OwnedResources)
	}
}

func TestRemoveDoesNotRecurseThroughPrerequisites(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	binaries := make(map[string]string, 3)
	for _, binary := range []string{"owner", "helper", "subhelper"} {
		binaries[binary] = fakeBinary(t, binDir, binary)
	}
	helperResource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	subhelperResource, err := plan.PrerequisiteResource("subhelper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"owner":     prerequisiteGoToolState("example.test/cmd/owner", true),
			"helper":    prerequisiteGoToolState("example.test/cmd/helper", false),
			"subhelper": prerequisiteGoToolState("example.test/cmd/subhelper", false),
		},
		OwnedResources: []plan.OwnedResourceState{
			{Resource: helperResource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"}},
			{Resource: subhelperResource, Ownership: plan.OwnershipDepengine, Dependents: []string{"helper"}},
		},
	})

	code, out := runCommand(t, "remove",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
		"owner",
	)
	if code != 0 {
		t.Fatalf("remove owner exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(binaries["owner"]); !os.IsNotExist(err) {
		t.Fatalf("owner remains after removal: %v", err)
	}
	for _, binary := range []string{"helper", "subhelper"} {
		if _, err := os.Stat(binaries[binary]); err != nil {
			t.Fatalf("prerequisite %s was removed: %v", binary, err)
		}
	}
	st := loadTestState(t, stateHome)
	if len(st.Tools) != 2 || len(st.OwnedResources) != 2 {
		t.Fatalf("prerequisite state not retained: tools:%#v resources:%#v", st.Tools, st.OwnedResources)
	}
}

func TestExplicitOwnerAndPrerequisiteRemovalIsOrderIndependent(t *testing.T) {
	for _, order := range [][]string{{"owner", "helper"}, {"helper", "owner"}} {
		t.Run(strings.Join(order, "-then-"), func(t *testing.T) {
			stateHome := t.TempDir()
			binDir := t.TempDir()
			homeDir := t.TempDir()
			fakeBinary(t, binDir, "owner")
			fakeBinary(t, binDir, "helper")
			resource, err := plan.PrerequisiteResource("helper")
			if err != nil {
				t.Fatal(err)
			}
			writeTestFullState(t, stateHome, state.State{
				Version: state.CurrentVersion,
				Tools: map[string]state.ToolState{
					"owner":  prerequisiteGoToolState("example.test/cmd/owner", true),
					"helper": prerequisiteGoToolState("example.test/cmd/helper", false),
				},
				OwnedResources: []plan.OwnedResourceState{{
					Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
				}},
			})

			code, out := runCommand(t, "remove",
				append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
				order...,
			)
			if code != 0 {
				t.Fatalf("remove %v exit = %d, want 0 (output: %s)", order, code, out)
			}
			st := loadTestState(t, stateHome)
			if len(st.Tools) != 0 || len(st.OwnedResources) != 0 {
				t.Fatalf("state after remove %v = tools:%#v resources:%#v, want empty", order, st.Tools, st.OwnedResources)
			}
		})
	}
}

// TestRemoveAllWithSharedPrerequisiteIsOrderIndependent exercises --all, whose
// map iteration may visit an owner before or after its helper. Neither order
// may fail the run or leave state behind.
func TestRemoveAllWithSharedPrerequisiteIsOrderIndependent(t *testing.T) {
	for attempt := 0; attempt < 3; attempt++ {
		stateHome := t.TempDir()
		binDir := t.TempDir()
		homeDir := t.TempDir()
		fakeBinary(t, binDir, "owner")
		fakeBinary(t, binDir, "helper")
		resource, err := plan.PrerequisiteResource("helper")
		if err != nil {
			t.Fatal(err)
		}
		writeTestFullState(t, stateHome, state.State{
			Version: state.CurrentVersion,
			Tools: map[string]state.ToolState{
				"owner":  prerequisiteGoToolState("example.test/cmd/owner", true),
				"helper": prerequisiteGoToolState("example.test/cmd/helper", false),
			},
			OwnedResources: []plan.OwnedResourceState{{
				Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
			}},
		})

		code, out := runCommand(t, "remove",
			append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
			"--all", "--force",
		)
		if code != 0 {
			t.Fatalf("remove --all attempt %d exit = %d, want 0 (output: %s)", attempt, code, out)
		}
		st := loadTestState(t, stateHome)
		if len(st.Tools) != 0 || len(st.OwnedResources) != 0 {
			t.Fatalf("remove --all attempt %d state = tools:%#v resources:%#v, want empty", attempt, st.Tools, st.OwnedResources)
		}
	}
}

// `remove --all` must not let a refused shared package stop unrelated removals,
// and must never leave a partial removal of the shared pair behind.
func TestRemoveAllRefusesSharedPackageAndRemovesUnrelatedTool(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	sharedBin := fakeBinary(t, binDir, "shared")
	soloBin := fakeBinary(t, binDir, "solo")
	sharedPkg := "example.test/cmd/shared"
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"primary": prerequisiteGoToolState(sharedPkg, true),
			"alias": {
				Method: "go", MethodKind: "go", ObservedOnly: true,
				InstalledAt: "2026-08-01T00:00:00Z", Config: map[string]any{"pkg": sharedPkg},
			},
			"solo": prerequisiteGoToolState("example.test/cmd/solo", true),
		},
	})

	code, out := runCommand(t, "remove",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
		"--all", "--force",
	)
	if code == 0 {
		t.Fatalf("remove --all exit = 0 despite a refused shared package (output: %s)", out)
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["solo"]; ok {
		t.Fatalf("unrelated tool was not removed: %+v", st.Tools)
	}
	if _, err := os.Stat(soloBin); !os.IsNotExist(err) {
		t.Fatalf("unrelated binary still present after removal (err=%v)", err)
	}
	if _, ok := st.Tools["primary"]; !ok {
		t.Fatalf("managed owner of the shared package was lost: %+v", st.Tools)
	}
	if _, ok := st.Tools["alias"]; !ok {
		t.Fatalf("shared alias record was lost: %+v", st.Tools)
	}
	if _, err := os.Stat(sharedBin); err != nil {
		t.Fatalf("shared package was partially removed: %v", err)
	}
}

func TestRemoveOwnerRetainsPrerequisiteWithUnavailableAdapter(t *testing.T) {
	stateHome := t.TempDir()
	binDir := t.TempDir()
	homeDir := t.TempDir()
	ownerBin := fakeBinary(t, binDir, "owner")
	resource, err := plan.PrerequisiteResource("helper")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFullState(t, stateHome, state.State{
		Version: state.CurrentVersion,
		Tools: map[string]state.ToolState{
			"owner": prerequisiteGoToolState("example.test/cmd/owner", true),
			"helper": {
				Method: "missing-adapter", MethodKind: "missing-adapter",
				InstalledAt: "2026-08-01T00:00:00Z", RootRequested: false,
				Config: map[string]any{"pkg": "helper"},
			},
		},
		OwnedResources: []plan.OwnedResourceState{{
			Resource: resource, Ownership: plan.OwnershipDepengine, Dependents: []string{"owner"},
		}},
	})

	code, out := runCommand(t, "remove",
		append([]string{"XDG_STATE_HOME=" + stateHome, "HOME=" + homeDir}, goBinEnvironment(binDir)...),
		"owner",
	)
	if code != 0 {
		t.Fatalf("remove owner with unavailable helper adapter exit = %d, want 0 (output: %s)", code, out)
	}
	if _, err := os.Stat(ownerBin); !os.IsNotExist(err) {
		t.Fatalf("owner binary should be removed (err=%v)", err)
	}
	st := loadTestState(t, stateHome)
	if _, ok := st.Tools["owner"]; ok {
		t.Fatalf("removed owner still present in state: %#v", st.Tools)
	}
	if _, ok := st.Tools["helper"]; !ok {
		t.Fatalf("retained prerequisite lost helper state: %#v", st.Tools)
	}
	if len(st.OwnedResources) != 1 || st.OwnedResources[0].Resource != resource || st.OwnedResources[0].RefCount() != 0 {
		t.Fatalf("retained prerequisite state = %#v, want zero-ref resource", st.OwnedResources)
	}
	if !strings.Contains(out, "retaining prerequisite") {
		t.Fatalf("output should report retained prerequisite, got: %s", out)
	}
}
