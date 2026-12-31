package exec

// Regression tests for the fail-closed install boundary. They use controlled
// adapters only; no host package manager is invoked.

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
	"github.com/Khorea1/depengine/internal/state"
)

func TestFailedInstallAfterMutationDoesNotTryAnotherManager(t *testing.T) {
	mutated := false
	first := &terminalResolveAdapter{testMockAdapter: testMockAdapter{
		kindValue: "github",
		installFunc: func(string) error {
			mutated = true // models visible external side effect before nonzero exit
			return errors.New("exit status 19 after mutating the host")
		},
	}}
	fallbackCalls := 0
	fallback := &terminalResolveAdapter{testMockAdapter: testMockAdapter{kindValue: "cargo", stateful: true, installFunc: func(string) error { fallbackCalls++; return nil }}}
	ex := New()
	var output bytes.Buffer
	WithOutput(&output)(ex)
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(first, fallback)(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	report, err := ex.Execute(context.Background(), terminalTwoMethodSchema("github", "cargo"), "linux")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !mutated {
		t.Fatal("first installer was not invoked")
	}
	got := report.Tools[0]
	if got.Status != StatusFailed || len(got.Methods) != 1 || fallbackCalls != 0 {
		t.Fatalf("unsafe fallback: status=%v method=%s attempts=%d fallback_installs=%d; want failed/one/no fallback", got.Status, got.Method, len(got.Methods), fallbackCalls)
	}
	if !strings.Contains(output.String(), "fallback stopped; effects may remain") || !strings.Contains(report.Detail(), "fallback stopped; effects may remain") {
		t.Fatalf("uncertain failure lacks human guidance: %s", output.String())
	}
	if strings.Contains(string(report.JSON()), "fallback stopped") {
		t.Fatal("human-only guidance changed JSON")
	}
}

func TestUntypedInstallErrorDoesNotTryAnotherManager(t *testing.T) {
	first := &terminalResolveAdapter{testMockAdapter: testMockAdapter{
		kindValue:   "github",
		installFunc: func(string) error { return errors.New("connection reset by peer") },
	}}
	fallbackCalls := 0
	fallback := &terminalResolveAdapter{testMockAdapter: testMockAdapter{kindValue: "cargo", stateful: true, installFunc: func(string) error { fallbackCalls++; return nil }}}
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(first, fallback)(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	report, err := ex.Execute(context.Background(), terminalTwoMethodSchema("github", "cargo"), "linux")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got := report.Tools[0]
	if got.Status != StatusFailed || len(got.Methods) != 1 || fallbackCalls != 0 {
		t.Fatalf("untyped install error must fail closed: status=%v method=%s attempts=%d fallback_installs=%d", got.Status, got.Method, len(got.Methods), fallbackCalls)
	}
}

func TestReadOnlyResolutionErrorKeepsFallback(t *testing.T) {
	first := &terminalResolveAdapter{testMockAdapter: testMockAdapter{kindValue: "github"}, resolveErr: errors.New("API unavailable")}
	fallbackCalls := 0
	fallback := &terminalResolveAdapter{testMockAdapter: testMockAdapter{kindValue: "cargo", stateful: true, installFunc: func(string) error { fallbackCalls++; return nil }}}
	ex := New()
	WithRunner(&run.FakeRunner{})(ex)
	WithAdapters(first, fallback)(ex)
	WithFacts(&platform.Facts{OS: "linux", TargetArch: "x86_64", TargetFamily: "unix"})(ex)
	report, err := ex.Execute(context.Background(), terminalTwoMethodSchema("github", "cargo"), "linux")
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got := report.Tools[0]
	if got.Status != StatusInstalled || got.Method != "cargo" || first.installs != 0 || fallbackCalls != 1 {
		t.Fatalf("pre-mutation fallback lost: status=%v method=%q first=%d fallback=%d", got.Status, got.Method, first.installs, fallbackCalls)
	}
}

// A native manager can commit one member of a batch and still exit nonzero.
// Repeating individual installs after that result risks changing both native
// and non-native state. The executor must report uncertainty for the batch.
type partialBatchMutationRunner struct {
	installed  map[string]bool
	batchCalls int
	onEntry    func()
	exitCode   int
}

func (r *partialBatchMutationRunner) Run(_ context.Context, _ string, args ...string) run.Result {
	fd, bat := false, false
	for _, a := range args {
		if a == "fd" {
			fd = true
		}
		if a == "bat" {
			bat = true
		}
	}
	if fd && bat {
		r.batchCalls++
		r.onEntry()
		r.installed["fd"] = true
		return run.Result{ExitCode: r.exitCode}
	}
	return run.Result{}
}

func TestFailedNativeBatchAfterPartialMutationDoesNotRetry(t *testing.T) {
	t.Run("stateless", func(t *testing.T) { checkPartialBatch(t, 19, false) })
	t.Run("nonzero", func(t *testing.T) { checkPartialBatch(t, 19, true) })
	t.Run("zero with missing member", func(t *testing.T) { checkPartialBatch(t, 0, true) })
}

func checkPartialBatch(t *testing.T, exitCode int, persistent bool) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	installed := make(map[string]bool)
	runner := &partialBatchMutationRunner{installed: installed, exitCode: exitCode}
	runner.onEntry = func() {
		// Read from disk before the first simulated host effect, while
		// neither verification nor the final state write has happened.
		st, err := state.Load()
		if err != nil {
			t.Fatal(err)
		}
		if !persistent {
			if len(st.InstallAttempts) != 0 {
				t.Fatalf("stateless batch wrote attempts: %+v", st.InstallAttempts)
			}
			return
		}
		for _, name := range []string{"fd", "bat"} {
			entry := st.InstallAttempts[name]
			if entry.Method != "native" || entry.MethodKind != "native" {
				t.Fatalf("missing entry for %s at invocation: %+v", name, st.InstallAttempts)
			}
		}
	}
	primary := &testMockAdapter{
		kindValue: "native",
		checkFunc: func(name string) bool { return installed[name] },
		installFunc: func(name string) error {
			t.Errorf("unsafe serial native retry for %s", name)
			return nil
		},
	}
	fallbackCalls := 0
	secondary := &testMockAdapter{
		kindValue:   "cargo",
		checkFunc:   func(string) bool { return false },
		installFunc: func(string) error { fallbackCalls++; return nil },
	}
	ex := New()
	WithRunner(runner)(ex)
	WithAdapters(primary, secondary)(ex)
	if persistent {
		WithSchemaInfo("/test/schema.toml", time.Now())(ex)
	}
	schema := &config.Schema{
		Defaults: config.Defaults{Manager: "native", MethodOrder: []string{"native", "cargo"}},
		Tools:    map[string]*config.Tool{},
	}
	for _, name := range []string{"fd", "bat"} {
		schema.Tools[name] = &config.Tool{
			Name: name,
			Methods: []*config.MethodCandidate{
				{Kind: "native", Config: map[string]any{"pkg": name}},
				{Kind: "cargo", Config: map[string]any{"pkg": name}},
			},
		}
	}
	report, err := ex.Execute(context.Background(), schema, "arch")
	if err != nil {
		t.Fatal(err)
	}
	if !installed["fd"] || installed["bat"] || runner.batchCalls != 1 {
		t.Fatalf("batch fake inventory=%v calls=%d; want partial mutation only", installed, runner.batchCalls)
	}
	wantSuccess := 0
	if exitCode == 0 {
		wantSuccess = 1
	}
	if len(report.Tools) != 2 || report.Failed != 2-wantSuccess || report.Success != wantSuccess || fallbackCalls != 0 {
		t.Fatalf("unsafe batch retry: report=%+v fallback=%d", report.Tools, fallbackCalls)
	}
	st, err := state.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range report.Tools {
		_, pending := st.InstallAttempts[item.Tool]
		_, tracked := st.Tools[item.Tool]
		if exitCode == 0 && item.Tool == "fd" {
			if item.Status != StatusInstalled || pending || !tracked {
				t.Fatalf("verified member: result=%+v pending=%v tracked=%v", item, pending, tracked)
			}
			continue
		}
		if item.Status != StatusFailed || len(item.Methods) != 1 || pending != persistent || tracked {
			t.Errorf("uncertain member: result=%+v pending=%v tracked=%v", item, pending, tracked)
		}
	}

	if !persistent {
		return
	}
	// Even a now-complete inventory cannot authorize adoption on restart.
	installed["bat"] = true
	restart := New()
	elevation := &elevationTrackingRunner{}
	WithRunner(elevation)(restart)
	WithAdapters(primary, secondary)(restart)
	WithSchemaInfo("/test/schema.toml", time.Now())(restart)
	if _, err := restart.Execute(context.Background(), schema, "arch"); err == nil || !strings.Contains(err.Error(), "unresolved install attempt") {
		t.Fatalf("restart with complete inventory: %v", err)
	}
	if elevation.starts != 0 || len(elevation.Calls) != 0 {
		t.Fatalf("blocked restart requested elevation or ran commands: %+v", elevation)
	}
}
