package exec

// Regression tests for the fail-closed install boundary. They use controlled
// adapters only; no host package manager is invoked.

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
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
		r.installed["fd"] = true
		return run.Result{ExitCode: 19}
	}
	return run.Result{}
}

func TestFailedNativeBatchAfterPartialMutationDoesNotRetry(t *testing.T) {
	installed := make(map[string]bool)
	runner := &partialBatchMutationRunner{installed: installed}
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
	if report.Failed != 2 || report.Success != 0 || fallbackCalls != 0 {
		t.Fatalf("unsafe batch retry: report=%+v fallback=%d", report.Tools, fallbackCalls)
	}
	for _, item := range report.Tools {
		if item.Status != StatusFailed || len(item.Methods) != 1 {
			t.Errorf("tool=%s status=%v methods=%v; want one uncertain method", item.Tool, item.Status, item.Methods)
		}
	}
}
