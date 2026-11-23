package ecosystem

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/planner"
	"github.com/Khorea1/depengine/internal/run"
)

func rustupTestTool(toolchain string, extra map[string]any) (*config.Tool, *config.MethodCandidate) {
	cfg := map[string]any{"pkg": toolchain}
	for key, value := range extra {
		cfg[key] = value
	}
	return &config.Tool{Name: "rust"},
		&config.MethodCandidate{Kind: "rustup", Config: cfg}
}

func rustupTestRunner(stdout string) *run.FakeRunner {
	return &run.FakeRunner{LookPaths: map[string]bool{"rustup": true}, Stdout: stdout}
}

func TestRustupAdapterObserveMatchesOnlyTheDeclaredToolchain(t *testing.T) {
	installed := strings.Join([]string{
		"stable-x86_64-unknown-linux-gnu (active, default)",
		"nightly-2026-11-08-x86_64-unknown-linux-gnu",
		"1.83.0-x86_64-unknown-linux-gnu",
	}, "\n")

	cases := []struct {
		selector string
		want     plan.PresenceState
	}{
		{selector: "stable", want: plan.PresencePresent},
		{selector: "nightly-2026-11-08", want: plan.PresencePresent},
		{selector: "1.83.0", want: plan.PresencePresent},
		// A dated nightly must never satisfy the bare nightly channel.
		{selector: "nightly", want: plan.PresenceAbsent},
		{selector: "beta", want: plan.PresenceAbsent},
	}
	adapter := NewRustupAdapter()
	for _, tc := range cases {
		t.Run(tc.selector, func(t *testing.T) {
			tool, mc := rustupTestTool(tc.selector, nil)
			observation, err := adapter.Observe(context.Background(), rustupTestRunner(installed), tool, mc)
			if err != nil {
				t.Fatalf("Observe() error = %v", err)
			}
			if observation.Presence != tc.want {
				t.Fatalf("Observe(%q).Presence = %s, want %s", tc.selector, observation.Presence, tc.want)
			}
			if observation.Identity.Package != tc.selector {
				t.Fatalf("Observe(%q).Identity.Package = %q", tc.selector, observation.Identity.Package)
			}
			if !reflect.DeepEqual(observation.KnownFields, []plan.IdentityField{plan.FieldPackage}) {
				t.Fatalf("Observe(%q).KnownFields = %#v", tc.selector, observation.KnownFields)
			}
		})
	}
}

func TestRustupAdapterObserveTreatsProbeFailureAsUnknown(t *testing.T) {
	tool, mc := rustupTestTool("stable", nil)
	runner := &run.FakeRunner{
		LookPaths: map[string]bool{"rustup": true},
		ExitCode:  1,
		Stderr:    "error: no default toolchain configured",
	}
	observation, err := NewRustupAdapter().Observe(context.Background(), runner, tool, mc)
	if err == nil {
		t.Fatal("Observe() should propagate a failed rustup probe")
	}
	if observation.Presence != plan.PresenceUnknown {
		t.Fatalf("Observe().Presence = %s, want unknown", observation.Presence)
	}
	if !strings.Contains(observation.Detail, "no default toolchain") {
		t.Fatalf("Observe().Detail = %q, want the probe error", observation.Detail)
	}
	if len(runner.Calls) != 1 || runner.Calls[0].Name != "rustup" || !reflect.DeepEqual(runner.Calls[0].Args, []string{"toolchain", "list"}) {
		t.Fatalf("Observe() calls = %#v, want rustup toolchain list", runner.Calls)
	}
}

func TestRustupAdapterInstallUsesResolvedToolchain(t *testing.T) {
	adapter := NewRustupAdapter()
	tool, mc := rustupTestTool("1.83.0", map[string]any{"profile": "minimal"})

	intent, err := planner.BuildCandidateIntent(tool, mc)
	if err != nil {
		t.Fatalf("BuildCandidateIntent() error = %v", err)
	}
	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error = %v", err)
	}
	if err := plan.ValidateResolution(intent, *resolved); err != nil {
		t.Fatalf("ValidateResolution() error = %v", err)
	}

	runner := rustupTestRunner("")
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, resolved); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	last := runner.Calls[len(runner.Calls)-1]
	want := []string{"toolchain", "install", "1.83.0", "--no-self-update", "--profile", "minimal"}
	if last.Name != "rustup" || !reflect.DeepEqual(last.Args, want) {
		t.Fatalf("InstallResolved() call = %#v, want rustup %#v", last, want)
	}
}

func TestRustupAdapterInstallProfileChangesArguments(t *testing.T) {
	adapter := NewRustupAdapter()
	install := func(extra map[string]any) []string {
		t.Helper()
		tool, mc := rustupTestTool("stable", extra)
		intent, err := planner.BuildCandidateIntent(tool, mc)
		if err != nil {
			t.Fatalf("BuildCandidateIntent() error = %v", err)
		}
		resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
		if err != nil {
			t.Fatalf("ResolvePlan() error = %v", err)
		}
		runner := rustupTestRunner("")
		if err := adapter.InstallResolved(context.Background(), runner, tool, mc, resolved); err != nil {
			t.Fatalf("InstallResolved() error = %v", err)
		}
		return runner.Calls[len(runner.Calls)-1].Args
	}

	without := install(nil)
	withProfile := install(map[string]any{"profile": "complete"})
	if reflect.DeepEqual(without, withProfile) {
		t.Fatalf("profile did not change the install arguments: %#v vs %#v", without, withProfile)
	}
	if want := []string{"toolchain", "install", "stable", "--no-self-update"}; !reflect.DeepEqual(without, want) {
		t.Fatalf("install args = %#v, want %#v", without, want)
	}
	if want := []string{"toolchain", "install", "stable", "--no-self-update", "--profile", "complete"}; !reflect.DeepEqual(withProfile, want) {
		t.Fatalf("install args = %#v, want %#v", withProfile, want)
	}
}

func TestRustupAdapterResolveRejectsUnsupportedInput(t *testing.T) {
	adapter := NewRustupAdapter()
	tool, mc := rustupTestTool("stable", nil)
	intent, err := planner.BuildCandidateIntent(tool, mc)
	if err != nil {
		t.Fatalf("BuildCandidateIntent() error = %v", err)
	}
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, nil); err == nil {
		t.Fatal("ResolvePlan(nil intent) should fail")
	}
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, nil, mc, &intent); err == nil {
		t.Fatal("ResolvePlan(nil tool) should fail")
	}
	empty := &config.MethodCandidate{Kind: "rustup", Config: map[string]any{}}
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, &config.Tool{}, empty, &intent); err == nil {
		t.Fatal("ResolvePlan(no toolchain) should fail")
	}
	bare := plan.New(tool.Name, mc.Kind, true)
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &bare); err == nil {
		t.Fatal("ResolvePlan(intent without package) should fail")
	}
	_, badProfile := rustupTestTool("stable", map[string]any{"profile": "tiny"})
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, badProfile, &intent); err == nil {
		t.Fatal("ResolvePlan(unsupported profile) should fail")
	}
}

func TestRustupAdapterInstallRejectsUnsupportedInput(t *testing.T) {
	adapter := NewRustupAdapter()
	tool, mc := rustupTestTool("stable", map[string]any{"profile": "tiny"})
	intent := plan.New(tool.Name, mc.Kind, true)
	intent.Identity.Package = "stable"

	if err := adapter.InstallResolved(context.Background(), rustupTestRunner(""), tool, mc, nil); err == nil {
		t.Fatal("InstallResolved(nil) should fail")
	}
	if err := adapter.InstallResolved(context.Background(), rustupTestRunner(""), tool, mc, &intent); err == nil {
		t.Fatal("InstallResolved(unsupported profile) should fail")
	}
	bare := plan.New(tool.Name, mc.Kind, true)
	if err := adapter.InstallResolved(context.Background(), rustupTestRunner(""), tool, mc, &bare); err == nil {
		t.Fatal("InstallResolved(no toolchain) should fail")
	}
}

func TestRustupAdapterRemoveRefusesUnverifiedState(t *testing.T) {
	adapter := NewRustupAdapter()
	tool, mc := rustupTestTool("stable", nil)

	failing := &run.FakeRunner{LookPaths: map[string]bool{"rustup": true}, ExitCode: 1, Stderr: "error: metadata"}
	if err := adapter.Remove(context.Background(), failing, tool, mc); err == nil {
		t.Fatal("Remove() should refuse when observation fails")
	}
	for _, call := range failing.Calls {
		if len(call.Args) > 1 && call.Args[1] == "uninstall" {
			t.Fatalf("Remove() ran uninstall despite unknown state: %#v", failing.Calls)
		}
	}
}

func TestRustupAdapterRemoveIsIdempotentWhenAbsent(t *testing.T) {
	adapter := NewRustupAdapter()
	tool, mc := rustupTestTool("beta", nil)
	runner := rustupTestRunner("stable-x86_64-unknown-linux-gnu (active, default)\n")
	if err := adapter.Remove(context.Background(), runner, tool, mc); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	for _, call := range runner.Calls {
		if len(call.Args) > 1 && call.Args[1] == "uninstall" {
			t.Fatalf("Remove() uninstalled an absent toolchain: %#v", runner.Calls)
		}
	}
}

func TestRustupAdapterRemoveUninstallsPresentToolchain(t *testing.T) {
	adapter := NewRustupAdapter()
	tool, mc := rustupTestTool("1.83.0", nil)
	runner := rustupTestRunner("1.83.0-x86_64-unknown-linux-gnu\n")
	if err := adapter.Remove(context.Background(), runner, tool, mc); err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if len(runner.Calls) != 2 {
		t.Fatalf("Remove() calls = %#v, want list then uninstall", runner.Calls)
	}
	want := []string{"toolchain", "uninstall", "1.83.0"}
	if !reflect.DeepEqual(runner.Calls[1].Args, want) {
		t.Fatalf("Remove() call = %#v, want rustup %#v", runner.Calls[1], want)
	}
}

func TestRustupAdapterContract(t *testing.T) {
	adapter := NewRustupAdapter()
	if adapter.Kind() != "rustup" {
		t.Fatalf("Kind() = %q", adapter.Kind())
	}
	if !adapter.CanRemove() {
		t.Fatal("CanRemove() = false, want true")
	}
	if !adapter.Available(context.Background(), rustupTestRunner("")) {
		t.Fatal("Available() = false when rustup is on PATH")
	}
	if adapter.Available(context.Background(), &run.FakeRunner{LookPaths: map[string]bool{"rustup": false}}) {
		t.Fatal("Available() = true without rustup")
	}
	if _, err := NewRustupAdapter().Observe(context.Background(), rustupTestRunner(""), &config.Tool{}, &config.MethodCandidate{Kind: "rustup", Config: map[string]any{}}); err == nil {
		t.Fatal("Observe() should fail without a toolchain name")
	}
}
