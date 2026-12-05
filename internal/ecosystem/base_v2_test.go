package ecosystem

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/planner"
	"github.com/Khorea1/depengine/internal/run"
)

func testV2BaseConfig() BaseConfig {
	return BaseConfig{
		KindName:    "testv2",
		Binary:      "testbin",
		CheckTmpl:   []string{"testbin", "show", "{pkg}"},
		InstallTmpl: []string{"testbin", "install", "{pkg}"},
	}
}

func testV2BaseRunner() *run.FakeRunner {
	return &run.FakeRunner{LookPaths: map[string]bool{"testbin": true}}
}

func TestBaseAdapterV2ResolvePreservesPlannerIntent(t *testing.T) {
	adapter := NewBaseAdapter(Configs["pip"])
	tool := &config.Tool{Name: "demo"}
	mc := &config.MethodCandidate{Kind: "pip", Config: map[string]any{"pkg": "demo", "version": "1.2.3"}}

	intent, err := planner.BuildCandidateIntent(tool, mc)
	if err != nil {
		t.Fatalf("BuildCandidateIntent() error = %v", err)
	}
	intent.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}

	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error = %v", err)
	}
	if err := plan.ValidateResolution(intent, *resolved); err != nil {
		t.Fatalf("ValidateResolution() error = %v; resolved = %#v", err, resolved)
	}

	runner := &run.FakeRunner{LookPaths: map[string]bool{"pip": true}}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, resolved); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	want := []string{"install", "demo==1.2.3"}
	last := runner.Calls[len(runner.Calls)-1]
	if last.Name != "pip" || !reflect.DeepEqual(last.Args, want) {
		t.Fatalf("InstallResolved() calls = %#v, want pip %#v", runner.Calls, want)
	}
}

func TestBaseAdapterV2ResolveRejectsBadInput(t *testing.T) {
	adapter := NewBaseAdapter(testV2BaseConfig())
	tool := &config.Tool{Name: "demo"}
	mc := &config.MethodCandidate{Kind: "testv2", Config: map[string]any{"pkg": "demo"}}
	intent := plan.New(tool.Name, mc.Kind, true)
	intent.Identity.Package = "demo"

	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, nil); err == nil {
		t.Fatal("ResolvePlan(nil intent) should fail")
	}
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, nil, mc, &intent); err == nil {
		t.Fatal("ResolvePlan(nil tool) should fail")
	}
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, nil, &intent); err == nil {
		t.Fatal("ResolvePlan(nil method) should fail")
	}
	empty := &config.MethodCandidate{Kind: "testv2", Config: map[string]any{}}
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, &config.Tool{}, empty, &intent); err == nil {
		t.Fatal("ResolvePlan(empty package) should fail")
	}
	bare := plan.New(tool.Name, mc.Kind, true)
	if _, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &bare); err == nil {
		t.Fatal("ResolvePlan(empty intent package) should fail")
	}
}

func TestBaseAdapterV2ObservePresentAbsentAndVersion(t *testing.T) {
	adapter := NewBaseAdapter(testV2BaseConfig())
	tool := &config.Tool{Name: "demo"}
	mc := &config.MethodCandidate{Kind: "testv2", Config: map[string]any{"pkg": "demo-pkg", "version": "1.2.3"}}

	observation, err := adapter.Observe(context.Background(), testV2BaseRunner(), tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	want := plan.Observation{
		Presence:    plan.PresencePresent,
		Identity:    plan.ObservedIdentity{Package: "demo-pkg", Version: "1.2.3"},
		KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion},
	}
	if !reflect.DeepEqual(observation, want) {
		t.Fatalf("Observe() = %#v, want %#v", observation, want)
	}

	absent, err := adapter.Observe(context.Background(), &run.FakeRunner{LookPaths: map[string]bool{"testbin": true}, ExitCode: 1}, tool, mc)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if absent.Presence != plan.PresenceAbsent {
		t.Fatalf("Observe() presence = %q, want %q", absent.Presence, plan.PresenceAbsent)
	}

	if _, err := adapter.Observe(context.Background(), testV2BaseRunner(), nil, mc); err == nil {
		t.Fatal("Observe(nil tool) should fail")
	}
	if _, err := adapter.Observe(context.Background(), testV2BaseRunner(), tool, nil); err == nil {
		t.Fatal("Observe(nil method) should fail")
	}
}

func TestBaseAdapterV2ObserveProjectsOnlyVerifiedScopes(t *testing.T) {
	tests := []struct {
		name      string
		kind      string
		config    map[string]any
		stdout    string
		wantScope string
		wantKnown bool
	}{
		{
			name:      "pipx global",
			kind:      "pipx",
			config:    map[string]any{"pkg": "demo", "version": "1.0.0", "scope": "global"},
			stdout:    `{"venvs":{"demo":{"metadata":{"main_package":{"package":"demo","package_version":"1.0.0"}}}}}`,
			wantScope: string(plan.ScopeSystem),
			wantKnown: true,
		},
		{
			name:      "flatpak user",
			kind:      "flatpak",
			config:    map[string]any{"pkg": "org.demo.App", "scope": "user"},
			stdout:    "Application ID Origin Installation Arch Branch\norg.demo.App flathub user x86_64 stable\n",
			wantScope: string(plan.ScopeUser),
			wantKnown: true,
		},
		{
			name:      "gem execute-only scope",
			kind:      "gem",
			config:    map[string]any{"pkg": "demo", "scope": "user"},
			stdout:    "demo (1.0.0)\n",
			wantKnown: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter := NewBaseAdapter(Configs[tt.kind])
			method := &config.MethodCandidate{Kind: tt.kind, Config: tt.config}
			runner := &run.FakeRunner{LookPaths: map[string]bool{Configs[tt.kind].Binary: true}, Stdout: tt.stdout}
			observation, err := adapter.Observe(context.Background(), runner, &config.Tool{Name: "demo"}, method)
			if err != nil {
				t.Fatalf("Observe() error = %v", err)
			}
			known := slices.Contains(observation.KnownFields, plan.FieldScope)
			if known != tt.wantKnown || observation.Identity.Scope != tt.wantScope {
				t.Fatalf("Observe() scope=%q fields=%#v, want scope=%q known=%v", observation.Identity.Scope, observation.KnownFields, tt.wantScope, tt.wantKnown)
			}
		})
	}
}

func TestBaseAdapterV2ObservePreservesExactVersionDrift(t *testing.T) {
	adapter := NewBaseAdapter(Configs["pip"])
	tool := &config.Tool{Name: "demo"}
	method := &config.MethodCandidate{Kind: "pip", Config: map[string]any{"pkg": "demo-pkg", "version": "1.2.3"}}
	runner := &run.FakeRunner{
		LookPaths: map[string]bool{"pip": true},
		Stdout:    "Name: demo-pkg\nVersion: 1.2.4\n",
	}

	observation, err := adapter.Observe(context.Background(), runner, tool, method)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if observation.Presence != plan.PresencePresent || observation.Identity.Version != "1.2.4" {
		t.Fatalf("Observe() = %+v, want present installed version 1.2.4", observation)
	}
	verification := plan.Reconcile(plan.ResolvedIdentity{Package: "demo-pkg", Version: "1.2.3"}, observation)
	if verification.State != plan.StateDrifted || len(verification.Drift) != 1 || verification.Drift[0].Field != plan.FieldVersion {
		t.Fatalf("verification = %+v, want exact-version drift", verification)
	}
}

func TestBaseAdapterExactVersionKindsObserveInstalledDrift(t *testing.T) {
	fixtures := map[string]string{
		"pip":      "Name: demo\nVersion: 2.0.0\n",
		"pipx":     `{"venvs":{"demo":{"metadata":{"main_package":{"package":"demo","package_version":"2.0.0"}}}}}`,
		"uv":       "demo v2.0.0\n- demo\n",
		"npm":      `{"dependencies":{"demo":{"version":"2.0.0"}}}`,
		"pnpm":     `[{"dependencies":{"demo":{"version":"2.0.0"}}}]`,
		"bun":      "└── demo@2.0.0\n",
		"gem":      "demo (2.0.0)\n",
		"yarn":     "yarn global v1.22.22\ninfo \"demo@2.0.0\" has binaries:\nDone in 0.02s.\n",
		"composer": "name : demo\nversions : * 2.0.0\n",
	}
	for kind, baseConfig := range Configs {
		if kind == "cargo" || kind == "go" {
			continue
		}
		contract, ok := methodkind.Lookup(kind)
		if !ok || !contract.Supports(methodkind.CapabilityExactVersion) {
			continue
		}
		stdout, ok := fixtures[kind]
		if !ok {
			t.Fatalf("exact-version BaseAdapter kind %q has no drift fixture", kind)
		}
		t.Run(kind, func(t *testing.T) {
			adapter := NewBaseAdapter(baseConfig)
			tool := &config.Tool{Name: "demo"}
			method := &config.MethodCandidate{Kind: kind, Config: map[string]any{"pkg": "demo", "version": "1.0.0"}}
			runner := &run.FakeRunner{LookPaths: map[string]bool{baseConfig.Binary: true}, Stdout: stdout}
			observation, err := adapter.Observe(context.Background(), runner, tool, method)
			if err != nil {
				t.Fatalf("Observe() error = %v", err)
			}
			if observation.Presence != plan.PresencePresent || observation.Identity.Version != "2.0.0" {
				t.Fatalf("Observe() = %+v, want installed version 2.0.0", observation)
			}
			verification := plan.Reconcile(plan.ResolvedIdentity{Package: "demo", Version: "1.0.0"}, observation)
			if verification.State != plan.StateDrifted || len(verification.Drift) != 1 || verification.Drift[0].Field != plan.FieldVersion {
				t.Fatalf("verification = %+v, want exact-version drift", verification)
			}
		})
	}
}

func TestBaseAdapterV2GemObserveSelectsRequestedInstalledVersion(t *testing.T) {
	adapter := NewBaseAdapter(Configs["gem"])
	tool := &config.Tool{Name: "demo"}
	method := &config.MethodCandidate{Kind: "gem", Config: map[string]any{"pkg": "demo-gem", "version": "1.2.3"}}
	runner := &run.FakeRunner{
		LookPaths: map[string]bool{"gem": true},
		Stdout:    "demo-gem (2.0.0, 1.2.3)\n",
	}

	observation, err := adapter.Observe(context.Background(), runner, tool, method)
	if err != nil {
		t.Fatalf("Observe() error = %v", err)
	}
	if observation.Presence != plan.PresencePresent || observation.Identity.Version != "1.2.3" {
		t.Fatalf("Observe() = %+v, want present requested version 1.2.3", observation)
	}

	installed, err := adapter.InstalledVersion(context.Background(), runner, tool, method)
	if err != nil {
		t.Fatalf("InstalledVersion() error = %v", err)
	}
	if installed != "1.2.3" {
		t.Fatalf("InstalledVersion() = %q, want requested installed version 1.2.3", installed)
	}
}

func TestBaseAdapterV2ExactObserveDistinguishesAbsentFromProbeFailures(t *testing.T) {
	tests := []struct {
		name      string
		kind      string
		runner    *run.FakeRunner
		want      plan.PresenceState
		wantError bool
	}{
		{
			name:   "pip reports missing package",
			kind:   "pip",
			runner: &run.FakeRunner{ExitCode: 1, Stderr: "WARNING: Package(s) not found: demo"},
			want:   plan.PresenceAbsent,
		},
		{
			name:      "pip process failure",
			kind:      "pip",
			runner:    &run.FakeRunner{Err: errors.New("spawn failed")},
			want:      plan.PresenceBroken,
			wantError: true,
		},
		{
			name:      "pip invalid output",
			kind:      "pip",
			runner:    &run.FakeRunner{Stdout: "unexpected output"},
			want:      plan.PresenceBroken,
			wantError: true,
		},
		{
			name:   "pnpm valid list without package",
			kind:   "pnpm",
			runner: &run.FakeRunner{Stdout: "[]"},
			want:   plan.PresenceAbsent,
		},
		{
			name:      "pnpm invalid output",
			kind:      "pnpm",
			runner:    &run.FakeRunner{Stdout: "not-json"},
			want:      plan.PresenceBroken,
			wantError: true,
		},
		{
			name:   "pipx valid json without package",
			kind:   "pipx",
			runner: &run.FakeRunner{Stdout: `{"venvs":{}}`},
			want:   plan.PresenceAbsent,
		},
		{
			name:      "pipx malformed json",
			kind:      "pipx",
			runner:    &run.FakeRunner{Stdout: `{"venvs":`},
			want:      plan.PresenceBroken,
			wantError: true,
		},
		{
			name:   "gem valid list without package",
			kind:   "gem",
			runner: &run.FakeRunner{Stdout: "*** LOCAL GEMS ***\n"},
			want:   plan.PresenceAbsent,
		},
		{
			name:   "gem malformed list is unknown",
			kind:   "gem",
			runner: &run.FakeRunner{Stdout: "unexpected output"},
			want:   plan.PresenceUnknown,
		},
		{
			name:   "composer reports requested package missing",
			kind:   "composer",
			runner: &run.FakeRunner{ExitCode: 1, Stderr: `Package "demo" not found.`},
			want:   plan.PresenceAbsent,
		},
		{
			name:      "composer malformed successful output",
			kind:      "composer",
			runner:    &run.FakeRunner{Stdout: "unexpected output"},
			want:      plan.PresenceBroken,
			wantError: true,
		},
		{
			name:   "npm valid json without package",
			kind:   "npm",
			runner: &run.FakeRunner{Stdout: `{"dependencies":{}}`},
			want:   plan.PresenceAbsent,
		},
		{
			name:      "npm malformed json",
			kind:      "npm",
			runner:    &run.FakeRunner{Stdout: `{"dependencies":`},
			want:      plan.PresenceBroken,
			wantError: true,
		},
		{
			name:   "uv recognized list without package",
			kind:   "uv",
			runner: &run.FakeRunner{Stdout: "alpha v1.2.0\n- alpha\n"},
			want:   plan.PresenceAbsent,
		},
		{
			name:   "uv unrecognized human-readable output",
			kind:   "uv",
			runner: &run.FakeRunner{Stdout: "tools are managed elsewhere"},
			want:   plan.PresenceUnknown,
		},
		{
			name:   "bun recognized list without package",
			kind:   "bun",
			runner: &run.FakeRunner{Stdout: "├── alpha@1.2.0\n"},
			want:   plan.PresenceAbsent,
		},
		{
			name:   "bun empty output is uncertain",
			kind:   "bun",
			runner: &run.FakeRunner{},
			want:   plan.PresenceUnknown,
		},
		{
			name:   "bun unrecognized output is uncertain",
			kind:   "bun",
			runner: &run.FakeRunner{Stdout: "tools are managed elsewhere"},
			want:   plan.PresenceUnknown,
		},
		{
			name:   "yarn recognized empty global list",
			kind:   "yarn",
			runner: &run.FakeRunner{Stdout: "yarn global v1.22.22\nDone in 0.02s.\n"},
			want:   plan.PresenceAbsent,
		},
		{
			name:   "yarn unrecognized output is uncertain",
			kind:   "yarn",
			runner: &run.FakeRunner{Stdout: "global packages unavailable"},
			want:   plan.PresenceUnknown,
		},
		{
			name:      "yarn process failure",
			kind:      "yarn",
			runner:    &run.FakeRunner{Err: errors.New("spawn failed")},
			want:      plan.PresenceBroken,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			adapter := NewBaseAdapter(Configs[tt.kind])
			tool := &config.Tool{Name: "demo"}
			method := &config.MethodCandidate{Kind: tt.kind, Config: map[string]any{"pkg": "demo", "version": "1.2.3"}}
			observation, err := adapter.Observe(context.Background(), tt.runner, tool, method)
			if observation.Presence != tt.want {
				t.Fatalf("Observe() presence = %q, want %q (observation=%+v, error=%v)", observation.Presence, tt.want, observation, err)
			}
			if (err != nil) != tt.wantError {
				t.Fatalf("Observe() error = %v, wantError %v", err, tt.wantError)
			}
			if tt.want == plan.PresenceAbsent {
				verification := plan.Reconcile(plan.ResolvedIdentity{Package: "demo", Version: "1.2.3"}, observation)
				decision, err := plan.TransitionForVerification(verification)
				if err != nil || !decision.Required || decision.Transition != plan.TransitionInstall {
					t.Fatalf("missing package transition = %+v, %v; want install", decision, err)
				}
			}
		})
	}
}

func TestBaseAdapterV2ExactObserveProcessFailuresAreBrokenAndRedacted(t *testing.T) {
	for _, kind := range []string{"pip", "pipx", "uv", "gem", "composer", "bun", "pnpm", "yarn", "npm"} {
		t.Run(kind, func(t *testing.T) {
			adapter := NewBaseAdapter(Configs[kind])
			tool := &config.Tool{Name: "demo"}
			method := &config.MethodCandidate{Kind: kind, Config: map[string]any{"pkg": "demo", "version": "1.2.3"}}
			runner := &run.FakeRunner{ExitCode: 1, Stderr: "Authorization: Bearer secret-value"}
			observation, err := adapter.Observe(context.Background(), runner, tool, method)
			if observation.Presence != plan.PresenceBroken || err == nil {
				t.Fatalf("Observe() = %+v, %v; want broken observation and error", observation, err)
			}
			if strings.Contains(err.Error(), "secret-value") || strings.Contains(observation.Detail, "secret-value") {
				t.Fatalf("Observe leaked stderr secret: observation=%+v error=%v", observation, err)
			}
		})
	}
}

func TestBaseAdapterV2InstallResolvedUsesResolvedIdentity(t *testing.T) {
	adapter := NewBaseAdapter(testV2BaseConfig())
	tool := &config.Tool{Name: "demo"}
	mc := &config.MethodCandidate{Kind: "testv2", Config: map[string]any{"pkg": "demo"}}
	intent := plan.New(tool.Name, mc.Kind, true)
	intent.Identity.Package = "demo"
	intent.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}

	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error = %v", err)
	}
	resolved.Identity.Package = "resolved-pkg"
	// The resolved plan is authoritative; changing the method cannot change
	// the command.
	mc.Config["pkg"] = "legacy-pkg"

	runner := testV2BaseRunner()
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, resolved); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	last := runner.Calls[len(runner.Calls)-1]
	if last.Name != "testbin" || !reflect.DeepEqual(last.Args, []string{"install", "resolved-pkg"}) {
		t.Fatalf("InstallResolved() calls = %#v, want testbin install resolved-pkg", runner.Calls)
	}
}

func TestBaseAdapterV2InstallResolvedUsesResolvedSourceAndScope(t *testing.T) {
	adapter := NewBaseAdapter(Configs["pipx"])
	tool := &config.Tool{Name: "black"}
	mc := &config.MethodCandidate{Kind: "pipx", Config: map[string]any{
		"pkg":       "black",
		"index_url": "https://resolved.example/simple",
		"scope":     "global",
	}}
	intent, err := planner.BuildCandidateIntent(tool, mc)
	if err != nil {
		t.Fatalf("BuildCandidateIntent() error = %v", err)
	}
	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error = %v", err)
	}

	mc.Config["pkg"] = "stale"
	mc.Config["index_url"] = "https://stale.example/simple"
	mc.Config["scope"] = "user"

	runner := &run.FakeRunner{LookPaths: map[string]bool{"pipx": true}}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, resolved); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	want := []string{"install", "--global", "--index-url", "https://resolved.example/simple", "black"}
	last := runner.Calls[len(runner.Calls)-1]
	if last.Name != "pipx" || !reflect.DeepEqual(last.Args, want) {
		t.Fatalf("InstallResolved() calls = %#v, want pipx %#v", runner.Calls, want)
	}
}

func TestBaseAdapterV2InstallResolvedUsesResolvedFlatpakSelector(t *testing.T) {
	adapter := NewBaseAdapter(Configs["flatpak"])
	tool := &config.Tool{Name: "org.example.Demo"}
	mc := &config.MethodCandidate{Kind: "flatpak", Config: map[string]any{
		"pkg":    "org.example.Demo",
		"remote": "flathub",
		"branch": "stable",
		"scope":  "user",
	}}
	intent, err := planner.BuildCandidateIntent(tool, mc)
	if err != nil {
		t.Fatalf("BuildCandidateIntent() error = %v", err)
	}
	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error = %v", err)
	}

	mc.Config["remote"] = "stale-remote"
	mc.Config["branch"] = "stale-branch"
	mc.Config["scope"] = "system"

	runner := &run.FakeRunner{LookPaths: map[string]bool{"flatpak": true}}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, resolved); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	want := []string{"install", "-y", "--user", "flathub", "org.example.Demo//stable"}
	last := runner.Calls[len(runner.Calls)-1]
	if last.Name != "flatpak" || !reflect.DeepEqual(last.Args, want) {
		t.Fatalf("InstallResolved() calls = %#v, want flatpak %#v", runner.Calls, want)
	}
}

func TestBaseAdapterV2InstallResolvedUsesResolvedChannel(t *testing.T) {
	adapter := NewBaseAdapter(Configs["snap"])
	tool := &config.Tool{Name: "demo"}
	mc := &config.MethodCandidate{Kind: "snap", Config: map[string]any{
		"pkg":     "demo",
		"channel": "edge",
	}}
	intent, err := planner.BuildCandidateIntent(tool, mc)
	if err != nil {
		t.Fatalf("BuildCandidateIntent() error = %v", err)
	}
	resolved, err := adapter.ResolvePlan(context.Background(), &run.FakeRunner{}, tool, mc, &intent)
	if err != nil {
		t.Fatalf("ResolvePlan() error = %v", err)
	}

	mc.Config["channel"] = "stable"

	runner := &run.FakeRunner{LookPaths: map[string]bool{"snap": true}}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, resolved); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	want := []string{"install", "demo", "--channel=edge"}
	last := runner.Calls[len(runner.Calls)-1]
	if last.Name != "snap" || !reflect.DeepEqual(last.Args, want) {
		t.Fatalf("InstallResolved() calls = %#v, want snap %#v", runner.Calls, want)
	}
}

func TestBaseAdapterV2InstallResolvedDropsStaleVersion(t *testing.T) {
	adapter := NewBaseAdapter(Configs["pip"])
	tool := &config.Tool{Name: "demo"}
	mc := &config.MethodCandidate{Kind: "pip", Config: map[string]any{"pkg": "demo", "version": "9.9.9"}}
	resolved := plan.New(tool.Name, mc.Kind, true)
	resolved.Identity.Package = "demo"
	resolved.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}

	runner := &run.FakeRunner{LookPaths: map[string]bool{"pip": true}}
	if err := adapter.InstallResolved(context.Background(), runner, tool, mc, &resolved); err != nil {
		t.Fatalf("InstallResolved() error = %v", err)
	}
	last := runner.Calls[len(runner.Calls)-1]
	if last.Name != "pip" || !reflect.DeepEqual(last.Args, []string{"install", "demo"}) {
		t.Fatalf("InstallResolved() calls = %#v, want unpinned pip install demo", runner.Calls)
	}
}

func TestBaseAdapterV2InstallResolvedRejectsBadInput(t *testing.T) {
	adapter := NewBaseAdapter(testV2BaseConfig())
	tool := &config.Tool{Name: "demo"}
	mc := &config.MethodCandidate{Kind: "testv2", Config: map[string]any{"pkg": "demo"}}

	if err := adapter.InstallResolved(context.Background(), nil, tool, mc, &plan.ResolvedInstallPlan{}); err == nil {
		t.Fatal("InstallResolved(nil runner) should fail")
	}
	if err := adapter.InstallResolved(context.Background(), testV2BaseRunner(), tool, mc, nil); err == nil {
		t.Fatal("InstallResolved(nil plan) should fail")
	}
	empty := plan.New(tool.Name, mc.Kind, true)
	empty.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	if err := adapter.InstallResolved(context.Background(), testV2BaseRunner(), tool, mc, &empty); err == nil {
		t.Fatal("InstallResolved(empty package) should fail")
	}
	missing := &run.FakeRunner{ExitCode: 1}
	resolved := plan.New(tool.Name, mc.Kind, true)
	resolved.Identity.Package = "demo"
	resolved.Operations = []plan.Operation{{Kind: "install", Effect: plan.EffectMutation}}
	if err := adapter.InstallResolved(context.Background(), missing, tool, mc, &resolved); err == nil {
		t.Fatal("InstallResolved(missing binary) should fail")
	}
}

func TestBaseAdapterV2InstallResolvedRejectsNonCanonicalOperations(t *testing.T) {
	adapter := NewBaseAdapter(testV2BaseConfig())
	tool := &config.Tool{Name: "demo"}
	mc := &config.MethodCandidate{Kind: "testv2", Config: map[string]any{"pkg": "demo"}}
	intent, err := planner.BuildCandidateIntent(tool, &config.MethodCandidate{Kind: "pip", Config: map[string]any{"pkg": "demo"}})
	if err != nil {
		t.Fatalf("BuildCandidateIntent() error = %v", err)
	}
	cases := []struct {
		name       string
		operations []plan.Operation
	}{
		{"extra", append(append([]plan.Operation(nil), intent.Operations...), plan.Operation{Kind: "arbitrary", Effect: plan.EffectMutation})},
		{"arbitrary", []plan.Operation{{Kind: "install", Effect: plan.EffectMutation, Command: []string{"sh"}, ArbitraryCode: true}}},
		{"command", []plan.Operation{{Kind: "install", Effect: plan.EffectMutation, Command: []string{"ignored"}}}},
		{"non-install", []plan.Operation{{Kind: "remove", Effect: plan.EffectMutation}}},
		{"wrong-effect", []plan.Operation{{Kind: "install", Effect: plan.EffectReadOnly}}},
		{"description", []plan.Operation{{Kind: "install", Description: "forged", Effect: plan.EffectMutation}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resolved := intent.Clone()
			resolved.Identity.Package = "demo"
			resolved.Operations = tc.operations
			err := adapter.InstallResolved(context.Background(), testV2BaseRunner(), tool, mc, &resolved)
			if err == nil || !strings.Contains(err.Error(), "testv2: resolved operations are unsupported") {
				t.Fatalf("InstallResolved() error = %v, want unsupported operations", err)
			}
		})
	}
}

func TestCaskInventoryValidatesAllRowsBeforePresence(t *testing.T) {
	cases := []struct {
		name     string
		stdout   string
		presence plan.PresenceState
	}{
		{"installed cask", "firefox\ngoogle-chrome\n", plan.PresencePresent},
		{"absent from complete inventory", "google-chrome\n", plan.PresenceAbsent},
		{"empty inventory", "", plan.PresenceAbsent},
		{"valid CRLF", "firefox\r\ngoogle-chrome\r\n", plan.PresencePresent},
		{"malformed before match", "Error: truncated inventory\nfirefox\n", plan.PresenceBroken},
		{"malformed after match", "firefox\nError: truncated inventory\n", plan.PresenceBroken},
		{"columnar output", "firefox google-chrome\n", plan.PresenceBroken},
		{"duplicate entry", "firefox\nfirefox\n", plan.PresenceBroken},
		{"non-token row", "!unexpected!\n", plan.PresenceBroken},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runner := &run.FakeRunner{Stdout: tc.stdout}
			tool := &config.Tool{Name: "firefox"}
			method := &config.MethodCandidate{Kind: "cask", Config: map[string]any{"pkg": "firefox"}}
			observation, err := NewBaseAdapter(Configs["cask"]).Observe(context.Background(), runner, tool, method)
			if err != nil || observation.Presence != tc.presence {
				t.Fatalf("Observe() = %#v, %v; want %s", observation, err, tc.presence)
			}
			if len(runner.Calls) != 1 || runner.Calls[0].Name != "brew" || !reflect.DeepEqual(runner.Calls[0].Args, []string{"list", "--cask", "-1"}) {
				t.Fatalf("brew argv = %#v; want explicit one-entry-per-line inventory", runner.Calls)
			}
		})
	}
}

func TestBaseAdapterSpecializedInventoryObservations(t *testing.T) {
	tests := []struct {
		name     string
		kind     string
		pkg      string
		stdout   string
		exitCode int
		paths    map[string]bool
		presence plan.PresenceState
		version  string
	}{
		{"apm exact package", "apm", "minimap", "minimap@4.40.0\n", 0, map[string]bool{"apm": true}, plan.PresencePresent, "4.40.0"},
		{"apm scoped package", "apm", "@scope/minimap", "@scope/minimap@4.40.0\n", 0, map[string]bool{"apm": true}, plan.PresencePresent, "4.40.0"},
		{"apm malformed unrelated row", "apm", "minimap", "unparsed row\n", 0, map[string]bool{"apm": true}, plan.PresenceBroken, ""},
		{"apm malformed after match", "apm", "minimap", "minimap@4.40.0\nunparsed row\n", 0, map[string]bool{"apm": true}, plan.PresenceBroken, ""},
		{"apm duplicate match", "apm", "minimap", "minimap@4.40.0\nminimap@4.41.0\n", 0, map[string]bool{"apm": true}, plan.PresenceBroken, ""},
		{"mas installed", "mas", "123", "123 Demo App (1.0)\n456 Other (2.0)\n", 0, map[string]bool{"mas": true}, plan.PresencePresent, ""},
		{"mas absent", "mas", "123", "456 Other (2.0)\n", 0, map[string]bool{"mas": true}, plan.PresenceAbsent, ""},
		{"mas failed inventory", "mas", "123", "123 Demo (1.0)\n", 1, map[string]bool{"mas": true}, plan.PresenceUnknown, ""},
		{"mas malformed after match", "mas", "123", "123 Demo (1.0)\nerror invalid\n", 0, map[string]bool{"mas": true}, plan.PresenceBroken, ""},
		{"mas bundle unverified", "mas", "com.example.Demo", "123 Demo (1.0)\n", 0, map[string]bool{"mas": true}, plan.PresenceUnknown, ""},
		{"apm failed inventory", "apm", "minimap", "", 1, map[string]bool{"apm": true}, plan.PresenceUnknown, ""},
		{"appman path proves present", "appman", "obsidian", "", 0, map[string]bool{"appman": true, "obsidian": true}, plan.PresencePresent, ""},
		{"appman missing path is not proof of absence", "appman", "obsidian", "", 1, map[string]bool{"appman": true}, plan.PresenceUnknown, ""},
		{"cask exact installed inventory", "cask", "firefox", "firefox\n", 0, map[string]bool{"brew": true}, plan.PresencePresent, ""},
		{"cask complete inventory absent", "cask", "firefox", "google-chrome\n", 0, map[string]bool{"brew": true}, plan.PresenceAbsent, ""},
		{"cask failed inventory", "cask", "firefox", "firefox\n", 1, map[string]bool{"brew": true}, plan.PresenceUnknown, ""},
		{"flatpak identity inventory", "flatpak", "org.mozilla.firefox", "org.mozilla.firefox flathub user x86_64 stable\n", 0, map[string]bool{"flatpak": true}, plan.PresencePresent, ""},
		{"flatpak complete inventory absent", "flatpak", "org.mozilla.firefox", "org.gnome.Builder flathub system x86_64 stable\n", 0, map[string]bool{"flatpak": true}, plan.PresenceAbsent, ""},
		{"flatpak failed inventory", "flatpak", "org.mozilla.firefox", "", 1, map[string]bool{"flatpak": true}, plan.PresenceUnknown, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			runner := &run.FakeRunner{LookPaths: tc.paths, Stdout: tc.stdout, ExitCode: tc.exitCode}
			pkg := tc.pkg
			if pkg == "" {
				pkg = "firefox"
			}
			tool := &config.Tool{Name: pkg}
			mc := &config.MethodCandidate{Kind: tc.kind, Config: map[string]any{"pkg": pkg}}
			observation, err := NewBaseAdapter(Configs[tc.kind]).Observe(context.Background(), runner, tool, mc)
			if err != nil || observation.Presence != tc.presence || observation.Identity.Version != tc.version {
				t.Fatalf("Observe() = %#v, %v; want presence=%q version=%q", observation, err, tc.presence, tc.version)
			}
		})
	}
}

func TestFlatpakObserveApplicationRefs(t *testing.T) {
	const inventory = "org.example.Demo\tlocal-user\tuser\taarch64\tstable\norg.example.Demo\tlocal-user\tuser\tx86_64\tbeta\norg.example.Demo\tlocal-user\tuser\tx86_64\tstable\n"
	for _, tc := range []struct {
		name, pkg, branch, arch, revision string
		presence                          plan.PresenceState
	}{
		{"full ref", "app/org.example.Demo/x86_64/beta", "", "x86_64", "beta", plan.PresencePresent},
		{"ref without kind", "org.example.Demo/aarch64/stable", "", "aarch64", "stable", plan.PresencePresent},
		{"branch shorthand", "org.example.Demo//beta", "", "x86_64", "beta", plan.PresencePresent},
		{"missing ref", "app/org.example.Demo/x86_64/missing", "", "", "", plan.PresenceAbsent},
		{"conflicting branch", "app/org.example.Demo/x86_64/beta", "stable", "", "", plan.PresenceBroken},
		{"ambiguous ref", "org.example.Demo//stable", "", "", "", plan.PresenceBroken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			method := &config.MethodCandidate{Kind: "flatpak", Config: map[string]any{"pkg": tc.pkg, "branch": tc.branch, "scope": "user"}}
			runner := &run.FakeRunner{Stdout: inventory}
			got, err := NewBaseAdapter(Configs["flatpak"]).Observe(context.Background(), runner, &config.Tool{Name: "demo"}, method)
			if err != nil || got.Presence != tc.presence || got.Identity.Architecture != tc.arch || got.Identity.Revision != tc.revision {
				t.Fatalf("Observe() = %#v, %v; want %s, arch %q, branch %q", got, err, tc.presence, tc.arch, tc.revision)
			}
		})
	}
}

func TestFlatpakCanceledInventoryIsUnknown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runner := &run.FakeRunner{Err: context.Canceled}
	method := &config.MethodCandidate{Kind: "flatpak", Config: map[string]any{"pkg": "org.example.Demo"}}
	got, err := NewBaseAdapter(Configs["flatpak"]).Observe(ctx, runner, &config.Tool{Name: "demo"}, method)
	if err != nil || got.Presence != plan.PresenceUnknown {
		t.Fatalf("Observe() = %#v, %v; want unknown after cancellation", got, err)
	}
}
