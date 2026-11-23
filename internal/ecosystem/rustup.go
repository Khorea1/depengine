package ecosystem

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

// RustupAdapter manages Rust toolchains rather than crates. The declared `pkg`
// is the toolchain selector accepted by rustup (“stable”, “beta”, “nightly”,
// a dated nightly such as “nightly-2026-11-08”, or an exact release such as
// “1.83.0”). The managed identity is that selector, not the tool's binary
// name, so a toolchain is observed and removed by the same declaration.
//
// Components and targets are deliberately absent from the contract: depengine
// cannot yet verify their drift from observed state, and claiming a toolchain
// is satisfied while a requested component is missing would be false
// evidence. See docs/roadmap.md.
type RustupAdapter struct{}

// NewRustupAdapter creates the rustup toolchain adapter.
func NewRustupAdapter() *RustupAdapter { return &RustupAdapter{} }

func (a *RustupAdapter) Kind() string { return "rustup" }

// Available reports whether rustup itself is on PATH. It never runs a
// mutating rustup subcommand.
func (a *RustupAdapter) Available(ctx context.Context, rn run.Runner) bool {
	return run.LookPath(ctx, rn, "rustup")
}

func (a *RustupAdapter) Check(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	observation, err := a.Observe(ctx, rn, tool, mc)
	return err == nil && observation.Presence == plan.PresencePresent
}

// CheckAvailable is unconditional: every toolchain selector is a candidate
// for rustup, and an unavailable or misspelled selector fails during install
// rather than silently skipping the tool here.
func (a *RustupAdapter) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

func (a *RustupAdapter) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

// ResolvePlan keeps the planner's intent and only rejects input it cannot
// execute. The toolchain selector is stable identity, so it must never be
// rewritten here.
func (a *RustupAdapter) ResolvePlan(_ context.Context, _ run.Runner, tool *config.Tool, mc *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	if intent == nil {
		return nil, errors.New("rustup: nil plan intent")
	}
	if tool == nil || mc == nil {
		return nil, errors.New("rustup: tool and method are required")
	}
	if rustupToolchain(tool, mc) == "" {
		return nil, errors.New("rustup: no toolchain name")
	}
	if profile, _ := mc.Config["profile"].(string); !rustupProfileValid(profile) {
		return nil, fmt.Errorf("rustup: unsupported profile %q", profile)
	}
	resolved := intent.Clone()
	if resolved.Identity.Package == "" {
		return nil, errors.New("rustup: no toolchain name in plan intent")
	}
	return &resolved, nil
}

// Observe reports whether the declared toolchain is installed. `rustup
// toolchain list` names installed channels by their host-suffixed form, so a
// bare selector matches only itself or itself plus a target-triple suffix; a
// dated nightly therefore never satisfies a bare “nightly” declaration.
func (a *RustupAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if tool == nil || mc == nil {
		return plan.Observation{}, errors.New("rustup: tool and method are required")
	}
	name := rustupToolchain(tool, mc)
	if name == "" {
		return plan.Observation{}, errors.New("rustup: no toolchain name")
	}
	identity := plan.ObservedIdentity{Package: name}
	known := []plan.IdentityField{plan.FieldPackage}
	absent := plan.Observation{Presence: plan.PresenceAbsent, Identity: identity, KnownFields: known}

	res := rn.Run(ctx, "rustup", "toolchain", "list")
	if res.Err != nil || res.ExitCode != 0 {
		detail := rustupFailureDetail(res)
		return plan.Observation{Presence: plan.PresenceUnknown, Detail: detail},
			fmt.Errorf("rustup: list toolchains: %s", detail)
	}
	if !rustupToolchainListed(string(res.Stdout), name) {
		return absent, nil
	}
	return plan.Observation{Presence: plan.PresencePresent, Identity: identity, KnownFields: known}, nil
}

// InstallResolved installs exactly the toolchain resolved into the plan.
// rustup keeps an already-installed toolchain in place, so the executor's
// observation gate — not this method — decides whether an install is needed.
func (a *RustupAdapter) InstallResolved(ctx context.Context, rn run.Runner, _ *config.Tool, mc *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	if rn == nil {
		return errors.New("rustup: runner is required")
	}
	if resolved == nil {
		return errors.New("rustup: nil resolved plan")
	}
	if err := validateResolvedInstallOperation("rustup", resolved); err != nil {
		return err
	}
	name := strings.TrimSpace(resolved.Identity.Package)
	if name == "" {
		return errors.New("rustup: no toolchain name in resolved plan")
	}
	profile := ""
	if mc != nil {
		profile, _ = mc.Config["profile"].(string)
	}
	if !rustupProfileValid(profile) {
		return fmt.Errorf("rustup: unsupported profile %q", profile)
	}
	if !a.Available(ctx, rn) {
		return fmt.Errorf("rustup: binary %q not available on PATH", "rustup")
	}
	// A toolchain install must not silently update the rustup binary itself:
	// that is a separate host mutation outside the declared tool intent.
	args := []string{"toolchain", "install", name, "--no-self-update"}
	if profile != "" {
		args = append(args, "--profile", profile)
	}
	return run.CheckResult(rn.Run(ctx, "rustup", args...), "rustup: install "+name)
}

// CanRemove reports that rustup can uninstall the toolchain it installed.
func (a *RustupAdapter) CanRemove() bool { return true }

// Remove uninstalls only a toolchain that observation confirms as installed.
// Unknown or unreadable toolchain state is never authorization to remove.
func (a *RustupAdapter) Remove(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	name := rustupToolchain(tool, mc)
	if name == "" {
		return errors.New("rustup: no toolchain name")
	}
	observation, err := a.Observe(ctx, rn, tool, mc)
	if err != nil {
		return fmt.Errorf("rustup: refuse to remove %q: %w", name, err)
	}
	switch observation.Presence {
	case plan.PresenceAbsent:
		return nil
	case plan.PresencePresent:
		return run.CheckResult(rn.Run(ctx, "rustup", "toolchain", "uninstall", name), "rustup: uninstall "+name)
	default:
		return fmt.Errorf("rustup: refuse to remove %q: toolchain state is %s", name, observation.Presence)
	}
}

// rustupToolchain returns the declared toolchain selector, mirroring how the
// planner resolves `pkg` for package methods: an explicit pkg wins, otherwise
// the tool name stands in.
func rustupToolchain(tool *config.Tool, mc *config.MethodCandidate) string {
	if mc != nil {
		if pkg, ok := mc.Config["pkg"].(string); ok && strings.TrimSpace(pkg) != "" {
			return strings.TrimSpace(pkg)
		}
	}
	if tool == nil {
		return ""
	}
	return strings.TrimSpace(tool.Name)
}

func rustupProfileValid(profile string) bool {
	switch profile {
	case "", "minimal", "default", "complete":
		return true
	default:
		return false
	}
}

// rustupToolchainListed matches a selector against `rustup toolchain list`
// output. Installed channels are reported with their host triple
// (“stable-x86_64-unknown-linux-gnu”), while dated nightly names start with a
// digit, so a target-triple suffix always starts with a letter.
func rustupToolchainListed(output, selector string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "*"))
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		if name == selector {
			return true
		}
		suffix, ok := strings.CutPrefix(name, selector+"-")
		if ok && rustupHostTripleSuffix(suffix) {
			return true
		}
	}
	return false
}

func rustupHostTripleSuffix(suffix string) bool {
	if suffix == "" || suffix[0] < 'a' || suffix[0] > 'z' {
		return false
	}
	if strings.Count(suffix, "-") < 2 {
		return false
	}
	for _, part := range strings.Split(suffix, "-") {
		switch part {
		case "linux", "darwin", "windows", "freebsd", "netbsd", "openbsd",
			"android", "ios", "wasi", "emscripten", "fuchsia", "illumos",
			"solaris", "haiku", "redox", "uefi":
			return true
		}
	}
	return false
}

// rustupFailureDetail keeps a failed probe actionable without dumping an
// unbounded command output into reports.
func rustupFailureDetail(res run.Result) string {
	detail := strings.TrimSpace(string(res.Stderr))
	if detail == "" {
		detail = strings.TrimSpace(string(res.Stdout))
	}
	if detail == "" && res.Err != nil {
		detail = res.Err.Error()
	}
	if detail == "" {
		detail = fmt.Sprintf("exit code %d", res.ExitCode)
	}
	return truncateRustupDetail(detail)
}

func truncateRustupDetail(detail string) string {
	const limit = 400
	if len(detail) <= limit {
		return detail
	}
	return detail[:limit] + "…"
}
