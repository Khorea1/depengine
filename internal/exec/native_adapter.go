package exec

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/native"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

// NativeAdapter wraps internal/native to implement the AdapterV2 interface.
// It auto-detects the distro clan on first use by probing each known
// native manager binary. This avoids needing the clan at construction.
//
// Sync is NOT handled here — the executor's SyncManager runs index
// synchronization once per session before any tool is installed.
type NativeAdapter struct {
	clan         string    // detected on first Available() call
	declaredClan string    // immutable constructor input; safe for host-free effect descriptions
	once         sync.Once // ensures detectClan runs exactly once
	availOnce    sync.Once
	available    bool
}

// NewNativeAdapter creates an adapter. Clan is detected automatically when omitted.
func NewNativeAdapter(clan string) *NativeAdapter {
	return &NativeAdapter{clan: clan, declaredClan: clan}
}

func (a *NativeAdapter) Kind() string { return "native" }

// detectClan probes known native managers to find one that exists in PATH.
// If a clan was already supplied to NewNativeAdapter (the common case: the
// caller resolved it from OS facts via platform.ResolveFamily), that value is
// authoritative and is never overwritten by probing — probing is only a
// fallback for adapters constructed with an empty clan.
func (a *NativeAdapter) detectClan(ctx context.Context, rn run.Runner) string {
	a.once.Do(func() {
		if a.clan != "" {
			return
		}
		for _, clan := range native.KnownClans() {
			mgr, ok := native.Lookup(clan)
			if !ok {
				continue
			}
			if run.LookPath(ctx, rn, mgr.Binary()) {
				a.clan = clan
				break
			}
		}
	})
	return a.clan
}

// Available probes the detected clan's manager binary. A resolved clan alone
// is not enough: hosts such as a minimal BusyBox image resolve to "unknown",
// and a pre-set clan can name a manager that is not installed. The result is
// cached alongside the clan so repeated availability checks do not probe again.
func (a *NativeAdapter) Available(ctx context.Context, rn run.Runner) bool {
	clan := a.detectClan(ctx, rn)
	if clan == "" {
		return false
	}
	a.availOnce.Do(func() {
		mgr, ok := native.Lookup(clan)
		a.available = ok && run.LookPath(ctx, rn, mgr.Binary())
	})
	return a.available
}

func observeDpkg(ctx context.Context, rn run.Runner, pkg string) (native.DpkgPresence, string, error) {
	cmd := native.BuildDpkgObserveCmd(pkg)
	if cmd == nil {
		return native.DpkgUnknown, "invalid dpkg package identity", nil
	}
	targetResult := rn.Run(ctx, cmd[0], cmd[1:]...)
	sentinelResult := targetResult
	if pkg != "dpkg" && targetResult.Err == nil && targetResult.WaitErr == nil && (targetResult.ExitCode == 0 || targetResult.ExitCode == 1) {
		sentinelCmd := native.BuildDpkgSentinelCmd()
		sentinelResult = rn.Run(ctx, sentinelCmd[0], sentinelCmd[1:]...)
	}
	state, detail := native.ObserveDpkgResults(pkg, targetResult, sentinelResult)
	if targetResult.Err != nil {
		return state, detail, targetResult.Err
	}
	if targetResult.WaitErr != nil {
		return state, detail, targetResult.WaitErr
	}
	if sentinelResult.Err != nil {
		return state, detail, sentinelResult.Err
	}
	if sentinelResult.WaitErr != nil {
		return state, detail, sentinelResult.WaitErr
	}
	return state, detail, nil
}

var rpmQueryEnvironment = map[string]string{"LC_ALL": "C"}

func observeRpm(ctx context.Context, rn run.Runner, pkg string) (native.RpmPresence, string, error) {
	cmd := native.BuildRpmObserveCmd(pkg)
	if cmd == nil {
		return native.RpmUnknown, "invalid rpm package identity", nil
	}
	targetResult := run.RunWithEnv(ctx, rn, rpmQueryEnvironment, nil, cmd[0], cmd[1:]...)
	sentinelResult := targetResult
	if pkg != "filesystem" && targetResult.Err == nil && targetResult.WaitErr == nil && (targetResult.ExitCode == 0 || targetResult.ExitCode == 1) {
		sentinelCmd := native.BuildRpmSentinelCmd()
		sentinelResult = run.RunWithEnv(ctx, rn, rpmQueryEnvironment, nil, sentinelCmd[0], sentinelCmd[1:]...)
	}
	state, detail := native.ObserveRpmResults(pkg, targetResult, sentinelResult)
	if targetResult.Err != nil {
		return state, detail, targetResult.Err
	}
	if targetResult.WaitErr != nil {
		return state, detail, targetResult.WaitErr
	}
	if sentinelResult.Err != nil {
		return state, detail, sentinelResult.Err
	}
	if sentinelResult.WaitErr != nil {
		return state, detail, sentinelResult.WaitErr
	}
	return state, detail, nil
}

// Check reports only a positively observed installed package.
func (a *NativeAdapter) Check(ctx context.Context, rn run.Runner, _ *config.Tool, mc *config.MethodCandidate) bool {
	clan := a.detectClan(ctx, rn)
	if clan == "" {
		return false
	}
	pkg := pkgFromConfig(mc, clan)
	if native.IsDpkgClan(clan) {
		state, _, err := observeDpkg(ctx, rn, pkg)
		return err == nil && state == native.DpkgPresent
	}
	if native.IsRpmClan(clan) {
		state, _, err := observeRpm(ctx, rn, pkg)
		return err == nil && state == native.RpmPresent
	}
	if native.IsOpkgClan(clan) {
		state, _, err := observeOpkg(ctx, rn, pkg)
		return err == nil && state == native.OpkgPresent
	}
	if pkg == "" {
		return false
	}
	cmd := native.BuildCheckCmd(clan, pkg)
	if cmd == nil {
		return false
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	if res.Err != nil || res.WaitErr != nil || res.ExitCode != 0 {
		return false
	}
	if clan == "windows" {
		_, _, ok := wingetPackageFromOutput(res.Stdout, pkg)
		return ok
	}
	return true
}

// CheckAvailable reports whether mc's package exists in the detected
// clan's repo/index at all, independent of install status. This is what
// separates "not installed yet" (→ install it) from "not a real package"
// (→ skip, try the next method_order candidate, or fail cleanly) — the
// schema.go `simple = [...]` shortcut injects a native MethodCandidate for
// every simple tool with no such validation, so any simple tool whose name
// isn't an actual native package looks installable until this check runs.
// Clans with no SearchCmd configured (native.BuildSearchCmd
// returns nil) fail open and report available, unchanged from before this
// check existed.
func (a *NativeAdapter) CheckAvailable(ctx context.Context, rn run.Runner, _ *config.Tool, mc *config.MethodCandidate) bool {
	clan := a.detectClan(ctx, rn)
	if clan == "" {
		return true
	}
	pkg := pkgFromConfig(mc, clan)
	if pkg == "" {
		return true
	}
	cmd := native.BuildSearchCmd(clan, pkg)
	if cmd == nil {
		return true
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	return res.Err == nil && res.ExitCode == 0
}

// CheckHostCompatibility imposes no host constraints: the clan-resolved
// manager is itself the compatibility boundary.
func (a *NativeAdapter) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

// Install runs the install command. Sync is handled by the executor's
// SyncManager, not here.
func (a *NativeAdapter) Install(ctx context.Context, rn run.Runner, _ *config.Tool, mc *config.MethodCandidate) error {
	clan := a.detectClan(ctx, rn)
	if clan == "" {
		return fmt.Errorf("native: no native manager found")
	}
	return runNativeInstall(ctx, rn, "native", clan, mc)
}

// ResolvePlan validates the host-projected intent without mutating host state.
// The planner supplies the tool name when pkg is omitted, and the executor
// applies clan-specific package overrides before this boundary. The plan is
// authoritative here; re-reading method config would reject valid shorthand.
func (a *NativeAdapter) ResolvePlan(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	if intent == nil {
		return nil, errors.New("native: nil plan intent")
	}
	if tool == nil || mc == nil {
		return nil, errors.New("native: tool and method are required")
	}
	clan := a.detectClan(ctx, rn)
	if clan == "" {
		return nil, errors.New("native: no native manager found")
	}
	if intent.Identity.Package == "" {
		return nil, errors.New("native: no package name in plan intent")
	}
	resolved := intent.Clone()
	mgr, _ := native.Lookup(clan)
	annotateInstallPreview(&resolved, nativeManagerCommand(ctx, rn, "", clan, "install", intent.Identity.Package), elevationForManager(mgr))
	return &resolved, nil
}

// elevationForManager projects a native manager's privilege requirement into
// the plan's preview-only elevation decision.
func elevationForManager(manager native.Manager) plan.ElevationDecision {
	if manager.SudoRequired {
		return plan.ElevationRequired
	}
	return plan.ElevationNone
}

// Observe reports package presence without inferring version or source identity.
func (a *NativeAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if tool == nil || mc == nil {
		return plan.Observation{}, errors.New("native: tool and method are required")
	}
	clan := a.detectClan(ctx, rn)
	if clan == "" {
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	pkg := pkgFromConfig(mc, clan)
	if pkg == "" {
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	if native.IsDpkgClan(clan) {
		return observeDpkgPlan(ctx, rn, pkg)
	}
	if native.IsRpmClan(clan) {
		return observeRpmPlan(ctx, rn, pkg)
	}
	if native.IsOpkgClan(clan) {
		return observeOpkgPlan(ctx, rn, pkg)
	}
	cmd := native.BuildCheckCmd(clan, pkg)
	if cmd == nil {
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	if res.Err != nil {
		return plan.Observation{Presence: plan.PresenceBroken, Detail: res.Err.Error()}, res.Err
	}
	if res.WaitErr != nil {
		if clan == "windows" {
			return plan.Observation{Presence: plan.PresenceUnknown, Detail: "WinGet inventory output incomplete"}, nil
		}
		return plan.Observation{Presence: plan.PresenceBroken, Detail: res.WaitErr.Error()}, res.WaitErr
	}
	if clan == "windows" {
		return observeWingetInventory(res, pkg, false), nil
	}
	if res.ExitCode != 0 {
		return plan.Observation{Presence: plan.PresenceAbsent, Detail: fmt.Sprintf("package %q is not installed", pkg)}, nil
	}
	return plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, nil
}

func observeDpkgPlan(ctx context.Context, rn run.Runner, pkg string) (plan.Observation, error) {
	state, detail, err := observeDpkg(ctx, rn, pkg)
	if err != nil {
		return plan.Observation{Presence: plan.PresenceBroken, Detail: detail}, err
	}
	if state == native.DpkgUnknown {
		return plan.Observation{Presence: plan.PresenceUnknown, Detail: detail}, nil
	}
	if state == native.DpkgAbsent {
		return plan.Observation{Presence: plan.PresenceAbsent, Detail: detail}, nil
	}
	return plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, nil
}

func observeOpkg(ctx context.Context, rn run.Runner, pkg string) (native.OpkgPresence, string, error) {
	cmd := native.BuildOpkgObserveCmd(pkg)
	if cmd == nil {
		return native.OpkgUnknown, "invalid opkg package identity", nil
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	state, detail := native.ObserveOpkgResult(pkg, res)
	if res.Err != nil {
		return state, detail, res.Err
	}
	if res.WaitErr != nil {
		return state, detail, res.WaitErr
	}
	return state, detail, nil
}

func observeOpkgPlan(ctx context.Context, rn run.Runner, pkg string) (plan.Observation, error) {
	state, detail, err := observeOpkg(ctx, rn, pkg)
	if err != nil {
		return plan.Observation{Presence: plan.PresenceBroken, Detail: detail}, err
	}
	if state == native.OpkgUnknown {
		return plan.Observation{Presence: plan.PresenceUnknown, Detail: detail}, nil
	}
	if state == native.OpkgAbsent {
		return plan.Observation{Presence: plan.PresenceAbsent, Detail: detail}, nil
	}
	return plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, nil
}

func observeRpmPlan(ctx context.Context, rn run.Runner, pkg string) (plan.Observation, error) {
	state, detail, err := observeRpm(ctx, rn, pkg)
	if err != nil {
		return plan.Observation{Presence: plan.PresenceBroken, Detail: detail}, err
	}
	if state == native.RpmUnknown {
		return plan.Observation{Presence: plan.PresenceUnknown, Detail: detail}, nil
	}
	if state == native.RpmAbsent {
		return plan.Observation{Presence: plan.PresenceAbsent, Detail: detail}, nil
	}
	return plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, nil
}

// InstallResolved executes the resolved plan. The operation shape is
// fail-closed (exactly one canonical install operation), and package identity
// comes only from the resolved plan so execution cannot diverge from dry-run.
func (a *NativeAdapter) InstallResolved(ctx context.Context, rn run.Runner, _ *config.Tool, _ *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	if resolved == nil {
		return errors.New("native: nil resolved plan")
	}
	if err := validateNativeResolvedInstallOperation("native", resolved); err != nil {
		return err
	}
	clan := a.detectClan(ctx, rn)
	if clan == "" {
		return errors.New("native: no native manager found")
	}
	managerName := ""
	if clan == "macos" {
		managerName = "brew"
	}
	return runNativeInstallPackageResolved(ctx, rn, "native", clan, resolved.Identity.Package, resolved, managerName)
}

// Remove uninstalls a package via the native package manager.
func (a *NativeAdapter) Remove(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	clan := a.detectClan(ctx, rn)
	if clan == "" {
		return fmt.Errorf("no native manager detected")
	}
	pkgName := pkgFromConfig(mc, clan)
	if pkgName == "" {
		pkgName = tool.Name
	}
	cmd := native.BuildRemoveCmd(clan, pkgName)
	if cmd == nil {
		return fmt.Errorf("no remove command for clan %q", clan)
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	return run.CheckResult(res, "native: remove")
}

func (a *NativeAdapter) CanRemove() bool { return true }

// pkgFromConfig extracts the package name from a MethodCandidate's Config.
// When clan is non-empty and the MC has pkg_overrides, it checks for a
// clan-specific override first (e.g. apt→"fd-find" on debian). Falls back
func pkgFromConfig(mc *config.MethodCandidate, clan string) string {
	if clan != "" {
		if overrides, ok := mc.Config["pkg_overrides"].(map[string]any); ok {
			for _, name := range native.ManagerNamesForClan(clan) {
				if pkg, ok := overrides[name].(string); ok && pkg != "" {
					return pkg
				}
			}
		}
	}
	if pkg, ok := mc.Config["pkg"].(string); ok && pkg != "" {
		return pkg
	}
	return ""
}

// runNativeInstall runs the install command for a native package manager.
// Shared by NativeAdapter and NativeByManagerAdapter.
func runNativeInstall(ctx context.Context, rn run.Runner, prefix, clan string, mc *config.MethodCandidate) error {
	pkg := pkgFromConfig(mc, clan)
	return runNativeInstallPackage(ctx, rn, prefix, clan, pkg)
}

func runNativeInstallPackage(ctx context.Context, rn run.Runner, prefix, clan, pkg string) error {
	return runNativeInstallPackageResolved(ctx, rn, prefix, clan, pkg, nil, "")
}

func runNativeInstallPackageResolved(ctx context.Context, rn run.Runner, prefix, clan, pkg string, resolved *plan.ResolvedInstallPlan, managerName string) error {
	if pkg == "" {
		return fmt.Errorf("%s: no package name", prefix)
	}
	cmd := nativeManagerCommand(ctx, rn, managerName, clan, "install", pkg)
	if cmd == nil {
		return fmt.Errorf("%s: no install command for clan %q", prefix, clan)
	}
	var res run.Result
	if managerName == "brew" && resolvedHasPinnedBrewTap(resolved) {
		res = run.RunWithEnv(ctx, rn, map[string]string{"HOMEBREW_NO_AUTO_UPDATE": "1"}, nil, cmd[0], cmd[1:]...)
	} else {
		res = rn.Run(ctx, cmd[0], cmd[1:]...)
	}
	if err := run.CheckResult(res, prefix+": install"); err != nil {
		return err
	}
	return verifyNativeInstall(ctx, rn, prefix, clan, pkg, managerName)
}

func resolvedHasPinnedBrewTap(resolved *plan.ResolvedInstallPlan) bool {
	if resolved == nil {
		return false
	}
	for _, source := range resolved.Sources {
		if strings.EqualFold(source.Kind, "brew-tap") && source.Revision != "" {
			return true
		}
	}
	return false
}

func verifyNativeInstall(ctx context.Context, rn run.Runner, prefix, clan, pkg, managerName string) error {
	if native.IsDpkgClan(clan) {
		state, detail, err := observeDpkg(ctx, rn, pkg)
		if err != nil {
			return fmt.Errorf("%s: install reported success but package %q could not be verified: %w", prefix, pkg, err)
		}
		if state != native.DpkgPresent {
			return fmt.Errorf("%s: install reported success but package %q is not authoritatively installed: %s", prefix, pkg, detail)
		}
		return nil
	}
	if native.IsRpmClan(clan) {
		state, detail, err := observeRpm(ctx, rn, pkg)
		if err != nil {
			return fmt.Errorf("%s: install reported success but package %q could not be verified: %w", prefix, pkg, err)
		}
		if state != native.RpmPresent {
			return fmt.Errorf("%s: install reported success but package %q is not authoritatively installed: %s", prefix, pkg, detail)
		}
		return nil
	}
	if native.IsOpkgClan(clan) {
		state, detail, err := observeOpkg(ctx, rn, pkg)
		if err != nil {
			return fmt.Errorf("%s: install reported success but package %q could not be verified: %w", prefix, pkg, err)
		}
		if state != native.OpkgPresent {
			return fmt.Errorf("%s: install reported success but package %q is not authoritatively installed: %s", prefix, pkg, detail)
		}
		return nil
	}
	cmd := nativeManagerCommand(ctx, rn, managerName, clan, "check", pkg)
	if cmd == nil {
		return fmt.Errorf("%s: install reported success but clan %q has no verification command", prefix, clan)
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	verifyErr := run.CheckResult(res, prefix+": verify install")
	if managerName == "port" {
		verifyErr = run.CheckResultCompleteOutput(res, prefix+": verify install")
	}
	if verifyErr != nil {
		return fmt.Errorf("%s: install reported success but package %q could not be verified: %w", prefix, pkg, verifyErr)
	}
	if managerName == "port" {
		present, known := macPortsInstalled(res.Stdout, pkg)
		if !known || !present {
			return fmt.Errorf("%s: install reported success but MacPorts inventory did not confirm %q", prefix, pkg)
		}
	}
	return nil
}

// RegisterNativeManagerAliases registers aliases for each known native
// manager binary name (apt, pacman, dnf, brew, …). This allows schema
// entries that use the manager name directly (e.g. `apt = "fd-find"`) to
// resolve to the native adapter.
func RegisterNativeManagerAliases() {
	seen := map[string]bool{}
	// Register from Manager.Name values (e.g. "apt", "portage", "dnf").
	for _, mgrName := range native.ManagerNames() {
		if mgrName == "" || mgrName == "native" || seen[mgrName] {
			continue
		}
		seen[mgrName] = true
		Register(&NativeByManagerAdapter{managerName: mgrName})
	}
	// Also register from managerNameToClan binary names that differ from
	// Manager.Name (e.g. "emerge" vs "portage").
	for _, binName := range native.ManagerBinaryNames() {
		if binName == "" || seen[binName] {
			continue
		}
		seen[binName] = true
		Register(&NativeByManagerAdapter{managerName: binName})
	}
}

// NativeByManagerAdapter handles a manager-specific method kind like
// "apt", "pacman", "dnf", etc. It finds the right clan at runtime by
// matching the manager binary name against known managers.
//
// This bridges the gap between schema method kinds (which use real
// manager names) and the canonical "native" adapter.
type NativeByManagerAdapter struct {
	managerName string // "apt", "pacman", "dnf", …
	rn          run.Runner
}

func (a *NativeByManagerAdapter) Kind() string { return a.managerName }

func (a *NativeByManagerAdapter) Available(ctx context.Context, rn run.Runner) bool {
	if a.managerName == "port" {
		return macPortsAvailable(ctx, rn)
	}
	return run.LookPath(ctx, rn, a.managerName)
}

func (a *NativeByManagerAdapter) Check(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	clan := findClanByManager(a.managerName)
	if clan == "" {
		return false
	}
	pkg := pkgFromConfig(mc, clan)
	if pkg == "" {
		return false
	}
	if native.IsDpkgClan(clan) {
		state, _, err := observeDpkg(ctx, rn, pkg)
		return err == nil && state == native.DpkgPresent
	}
	if native.IsRpmClan(clan) {
		state, _, err := observeRpm(ctx, rn, pkg)
		return err == nil && state == native.RpmPresent
	}
	if native.IsOpkgClan(clan) {
		state, _, err := observeOpkg(ctx, rn, pkg)
		return err == nil && state == native.OpkgPresent
	}
	cmd := nativeManagerCommand(ctx, rn, a.managerName, clan, "check", pkg)
	if cmd == nil {
		return false
	}
	if a.managerName == "winget" {
		if source, _ := mc.Config["source"].(string); source != "" {
			cmd = append(cmd, "--source", source)
		}
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	if res.Err != nil || res.WaitErr != nil || res.ExitCode != 0 {
		return false
	}
	if a.managerName == "port" {
		present, known := macPortsInstalled(res.Stdout, pkg)
		return known && present
	}
	if a.managerName != "winget" {
		return true
	}
	version, source, ok := wingetPackageFromOutput(res.Stdout, pkg)
	if !ok {
		return false
	}
	if want, _ := mc.Config["version"].(string); want != "" && version != want {
		return false
	}
	// A query's --source flag is a filter request, not proof that the
	// observed installation came from that source.
	if want, _ := mc.Config["source"].(string); want != "" && source != want {
		return false
	}
	return true
}

// CheckAvailable mirrors NativeAdapter.CheckAvailable but resolves the
// clan from the manager binary name (findClanByManager) instead of
// probing, and swaps in the actual manager binary for aliases (dnf5, etc)
// the same way Check and Install do.
func (a *NativeByManagerAdapter) CheckAvailable(ctx context.Context, rn run.Runner, _ *config.Tool, mc *config.MethodCandidate) bool {
	clan := findClanByManager(a.managerName)
	if clan == "" {
		return true
	}
	pkg := pkgFromConfig(mc, clan)
	if pkg == "" {
		return true
	}
	cmd := nativeManagerCommand(ctx, rn, a.managerName, clan, "search", pkg)
	if cmd == nil {
		return true
	}
	if a.managerName == "winget" {
		cmd = append(cmd, wingetSelectionArgs(mc, true)...)
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	return res.Err == nil && res.ExitCode == 0
}

// CheckHostCompatibility restricts MacPorts to its macOS clan. Other manager
// aliases retain their existing compatibility behavior.
func (a *NativeByManagerAdapter) CheckHostCompatibility(_ *config.Tool, _ *config.MethodCandidate, _ *plan.ResolvedInstallPlan, _ *platform.Facts, clan string) error {
	if a.managerName == "port" && clan != "macos" {
		return fmt.Errorf("native(port): requires macos clan, got %q", clan)
	}
	return nil
}

func (a *NativeByManagerAdapter) Install(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	clan := findClanByManager(a.managerName)
	if clan == "" {
		return fmt.Errorf("native(%s): no clan found for manager", a.managerName)
	}
	pkg := pkgFromConfig(mc, clan)
	if pkg == "" {
		return fmt.Errorf("native(%s): no package name", a.managerName)
	}
	cmd := nativeManagerCommand(ctx, rn, a.managerName, clan, "install", pkg)
	if cmd == nil {
		return fmt.Errorf("native(%s): no install command for clan %q", a.managerName, clan)
	}
	if a.managerName == "winget" {
		cmd = append(cmd, wingetSelectionArgs(mc, true)...)
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	prefix := "native(" + a.managerName + ")"
	if err := run.CheckResult(res, prefix+": install"); err != nil {
		return err
	}
	if a.managerName == "winget" {
		return nil
	}
	return verifyNativeInstall(ctx, rn, prefix, clan, pkg, a.managerName)
}

// ResolvePlan validates the host-projected intent without mutating host state.
// The planner supplies the tool name when pkg is omitted, and the executor
// applies clan-specific package overrides before this boundary. The plan is
// authoritative here; re-reading method config would reject valid shorthand.
func (a *NativeByManagerAdapter) ResolvePlan(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	if intent == nil {
		return nil, fmt.Errorf("native(%s): nil plan intent", a.managerName)
	}
	if tool == nil || mc == nil {
		return nil, fmt.Errorf("native(%s): tool and method are required", a.managerName)
	}
	clan := findClanByManager(a.managerName)
	if clan == "" {
		return nil, fmt.Errorf("native(%s): no clan found for manager", a.managerName)
	}
	if intent.Identity.Package == "" {
		return nil, fmt.Errorf("native(%s): no package name in plan intent", a.managerName)
	}
	resolved := intent.Clone()
	pkg := intent.Identity.Package
	argv := nativeManagerCommand(ctx, rn, a.managerName, clan, "install", pkg)
	if a.managerName == "winget" {
		argv = append(argv, wingetSelectionArgs(mc, true)...)
	}
	mgr, _ := native.LookupManager(a.managerName)
	annotateInstallPreview(&resolved, argv, elevationForManager(mgr))
	return &resolved, nil
}

// Observe reports installed-state presence through the provider's observation
// protocol. Non-winget managers report package identity alone; dpkg-backed
// clans use structured dpkg status records. Winget also reports version and
// source so the reconciler can distinguish satisfied from drifted.
func (a *NativeByManagerAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if tool == nil || mc == nil {
		return plan.Observation{}, fmt.Errorf("native(%s): tool and method are required", a.managerName)
	}
	clan := findClanByManager(a.managerName)
	if clan == "" {
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	pkg := pkgFromConfig(mc, clan)
	if pkg == "" {
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	if native.IsDpkgClan(clan) {
		return observeDpkgPlan(ctx, rn, pkg)
	}
	if native.IsRpmClan(clan) {
		return observeRpmPlan(ctx, rn, pkg)
	}
	if native.IsOpkgClan(clan) {
		return observeOpkgPlan(ctx, rn, pkg)
	}
	cmd := nativeManagerCommand(ctx, rn, a.managerName, clan, "check", pkg)
	if cmd == nil {
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	if a.managerName == "winget" {
		if source, _ := mc.Config["source"].(string); source != "" {
			cmd = append(cmd, "--source", source)
		}
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	if res.Err != nil {
		return plan.Observation{Presence: plan.PresenceBroken, Detail: res.Err.Error()}, res.Err
	}
	// WaitErr signals that captured output may be incomplete even when the
	// manager exited successfully. Neither presence nor absence is proven.
	if res.WaitErr != nil {
		return plan.Observation{Presence: plan.PresenceUnknown, Detail: "native manager inventory output incomplete"}, nil
	}
	if a.managerName == "winget" {
		return observeWingetInventory(res, pkg, true), nil
	}
	if res.ExitCode != 0 {
		if a.managerName == "port" {
			return plan.Observation{Presence: plan.PresenceUnknown, Detail: fmt.Sprintf("MacPorts inventory query exited with code %d", res.ExitCode)}, nil
		}
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	if a.managerName == "port" {
		present, known := macPortsInstalled(res.Stdout, pkg)
		if !known {
			return plan.Observation{Presence: plan.PresenceUnknown, Detail: "MacPorts inventory output was not recognized"}, nil
		}
		if !present {
			return plan.Observation{Presence: plan.PresenceAbsent}, nil
		}
		return plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, nil
	}
	return plan.Observation{
		Presence:    plan.PresencePresent,
		Identity:    plan.ObservedIdentity{Package: pkg},
		KnownFields: []plan.IdentityField{plan.FieldPackage},
	}, nil
}

// InstallResolved executes the resolved plan. The operation shape is
// fail-closed (exactly one canonical install operation), and package identity
// always comes from the resolved plan. Winget additionally consumes resolved
// version/source/scope/architecture; installer_type remains a pure execution
// field outside plan identity.
func (a *NativeByManagerAdapter) InstallResolved(ctx context.Context, rn run.Runner, _ *config.Tool, mc *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	if resolved == nil {
		return fmt.Errorf("native(%s): nil resolved plan", a.managerName)
	}
	if err := validateNativeResolvedInstallOperation(a.managerName, resolved); err != nil {
		return err
	}
	if a.managerName == "winget" {
		return a.installWingetResolved(ctx, rn, mc, resolved)
	}
	pkg := resolved.Identity.Package
	if pkg == "" {
		return fmt.Errorf("native(%s): resolved plan has no package name", a.managerName)
	}
	clan := findClanByManager(a.managerName)
	if clan == "" {
		return fmt.Errorf("native(%s): no clan found for manager", a.managerName)
	}
	prefix := "native(" + a.managerName + ")"
	return runNativeInstallPackageResolved(ctx, rn, prefix, clan, pkg, resolved, a.managerName)
}

func (a *NativeByManagerAdapter) installWingetResolved(ctx context.Context, rn run.Runner, mc *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	pkg := resolved.Identity.Package
	if pkg == "" {
		return fmt.Errorf("native(winget): resolved plan has no package name")
	}
	clan := findClanByManager(a.managerName)
	if clan == "" {
		return fmt.Errorf("native(%s): no clan found for manager", a.managerName)
	}
	cmd := native.BuildInstallCmd(clan, pkg)
	if cmd == nil {
		return fmt.Errorf("native(%s): no install command for clan %q", a.managerName, clan)
	}
	cmd = replaceManagerBinary(cmd, a.managerName, clan)
	if resolved.Identity.Version != "" {
		cmd = append(cmd, "--version", resolved.Identity.Version)
	}
	if resolved.Identity.Source != "" {
		cmd = append(cmd, "--source", resolved.Identity.Source)
	}
	if resolved.Identity.Scope != "" {
		contract, ok := methodkind.Lookup("winget")
		if !ok {
			return fmt.Errorf("native(winget): unknown method contract %q", "winget")
		}
		scope, err := contract.AdapterScope(plan.Scope(resolved.Identity.Scope))
		if err != nil {
			return fmt.Errorf("native(winget): %w", err)
		}
		cmd = append(cmd, "--scope", scope)
	}
	if resolved.Identity.Architecture != "" {
		cmd = append(cmd, "--architecture", resolved.Identity.Architecture)
	}
	if value, _ := mc.Config["installer_type"].(string); value != "" {
		cmd = append(cmd, "--installer-type", value)
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	return run.CheckResult(res, "native("+a.managerName+"): install")
}

func (a *NativeByManagerAdapter) Remove(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	clan := findClanByManager(a.managerName)
	if clan == "" {
		return fmt.Errorf("native(%s): no clan found for manager", a.managerName)
	}
	if a.managerName == "port" {
		pkg := pkgFromConfig(mc, clan)
		if pkg == "" && tool != nil {
			pkg = tool.Name
		}
		if pkg == "" {
			return fmt.Errorf("native(port): no package name for removal")
		}
		cmd := nativeManagerCommand(ctx, rn, a.managerName, clan, "remove", pkg)
		if cmd == nil {
			return fmt.Errorf("native(port): no remove command")
		}
		res := rn.Run(ctx, cmd[0], cmd[1:]...)
		return run.CheckResult(res, "native(port): remove")
	}
	if a.managerName != "winget" {
		nativeAdapter := NewNativeAdapter(clan)
		return nativeAdapter.Remove(ctx, rn, tool, mc)
	}
	pkg := pkgFromConfig(mc, clan)
	if pkg == "" && tool != nil {
		pkg = tool.Name
	}
	cmd := native.BuildRemoveCmd(clan, pkg)
	if cmd == nil {
		return fmt.Errorf("native(winget): no remove command")
	}
	for _, item := range []struct{ field, flag string }{{"version", "--version"}, {"source", "--source"}, {"scope", "--scope"}} {
		if value, _ := mc.Config[item.field].(string); value != "" {
			cmd = append(cmd, item.flag, value)
		}
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	return run.CheckResult(res, "native(winget): remove")
}

func (a *NativeByManagerAdapter) InstalledVersion(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (string, error) {
	if a.managerName != "winget" {
		return "", nil
	}
	clan := findClanByManager(a.managerName)
	pkg := pkgFromConfig(mc, clan)
	if pkg == "" && tool != nil {
		pkg = tool.Name
	}
	cmd := native.BuildCheckCmd(clan, pkg)
	if source, _ := mc.Config["source"].(string); source != "" {
		cmd = append(cmd, "--source", source)
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	if err := run.CheckResultCompleteOutput(res, "winget: version check"); err != nil {
		return "", err
	}
	version, source, ok := wingetPackageFromOutput(res.Stdout, pkg)
	if !ok {
		return "", fmt.Errorf("winget: inventory did not establish exactly one complete row for package %q", pkg)
	}
	if want, _ := mc.Config["source"].(string); want != "" && source != want {
		return "", fmt.Errorf("winget: source for package %q not verified as %q", pkg, want)
	}
	return version, nil
}

func wingetSelectionArgs(mc *config.MethodCandidate, includeInstaller bool) []string {
	if mc == nil {
		return nil
	}
	var args []string
	for _, item := range []struct{ field, flag string }{
		{"version", "--version"}, {"source", "--source"}, {"scope", "--scope"}, {"architecture", "--architecture"},
	} {
		if value, _ := mc.Config[item.field].(string); value != "" {
			args = append(args, item.flag, value)
		}
	}
	if includeInstaller {
		if value, _ := mc.Config["installer_type"].(string); value != "" {
			args = append(args, "--installer-type", value)
		}
	}
	return args
}

// APPINSTALLER_CLI_ERROR_NO_APPLICATIONS_FOUND is distinct from command,
// source, and inventory failures. Compare as uint32 because WinGet HRESULTs
// may reach Go as a signed Windows exit status.
// https://github.com/microsoft/winget-cli/blob/master/doc/windows/package-manager/winget/returnCodes.md
const wingetNoApplicationsFound uint32 = 0x8A150014

func observeWingetInventory(res run.Result, pkg string, includeVersion bool) plan.Observation {
	if res.ExitCode != 0 {
		if uint32(res.ExitCode) == wingetNoApplicationsFound { // #nosec G115 -- WinGet HRESULTs arrive as signed exit statuses and are compared as uint32 by design.
			return plan.Observation{Presence: plan.PresenceAbsent}
		}
		return plan.Observation{Presence: plan.PresenceUnknown, Detail: fmt.Sprintf("WinGet inventory query exited with code %d", res.ExitCode)}
	}
	version, source, ok := wingetPackageFromOutput(res.Stdout, pkg)
	if !ok {
		return plan.Observation{Presence: plan.PresenceUnknown, Detail: "WinGet inventory output did not prove package presence"}
	}
	observation := plan.Observation{
		Presence:    plan.PresencePresent,
		Identity:    plan.ObservedIdentity{Package: pkg},
		KnownFields: []plan.IdentityField{plan.FieldPackage},
	}
	if includeVersion {
		observation.Identity.Version = version
		observation.KnownFields = append(observation.KnownFields, plan.FieldVersion)
		if source != "" {
			observation.Identity.Source = source
			observation.KnownFields = append(observation.KnownFields, plan.FieldSource)
		}
	}
	return observation
}

// wingetPackageFromOutput accepts only an unambiguous fixed-column inventory
// table. WinGet writes warnings and progress messages to stdout, so finding an
// ID-shaped word in arbitrary output does not establish an installed package.
// Unrecognized/localized table layouts are deliberately inconclusive.
func wingetPackageFromOutput(stdout []byte, pkg string) (version, source string, ok bool) {
	lines := strings.Split(strings.ReplaceAll(string(stdout), "\r\n", "\n"), "\n")
	idStart, versionStart, versionEnd, sourceStart := -1, -1, -1, -1
	tableStart := -1
	for i, line := range lines {
		headers := strings.Fields(line)
		if len(headers) < 3 || len(headers) > 5 || headers[0] != "Name" || headers[1] != "Id" || headers[2] != "Version" {
			continue
		}
		if len(headers) >= 4 && headers[3] != "Available" && headers[3] != "Source" {
			continue
		}
		if len(headers) == 5 && (headers[3] != "Available" || headers[4] != "Source") {
			continue
		}
		idColumn := strings.Index(line, "Id")
		versionColumn := strings.Index(line, "Version")
		if idColumn <= 0 || versionColumn <= idColumn+len("Id") {
			continue
		}
		versionBoundary := -1
		sourceColumn := -1
		if strings.Contains(line, "Available") {
			versionBoundary = strings.Index(line, "Available")
		}
		if strings.Contains(line, "Source") {
			sourceColumn = strings.Index(line, "Source")
			if versionBoundary < 0 {
				versionBoundary = sourceColumn
			}
		}
		if versionBoundary > 0 && versionBoundary <= versionColumn+len("Version") {
			continue
		}
		if i+1 >= len(lines) || !wingetTableRule(lines[i+1], versionColumn+len("Version")) {
			continue
		}
		if tableStart >= 0 {
			return "", "", false
		} // Multiple tables are ambiguous.
		idStart, versionStart, versionEnd, sourceStart = idColumn, versionColumn, versionBoundary, sourceColumn
		tableStart = i + 2
	}
	if tableStart < 0 {
		return "", "", false
	}
	found := false
	for _, line := range lines[tableStart:] {
		if len(line) < versionStart {
			if strings.Contains(line, pkg) {
				return "", "", false
			}
			continue
		}
		id := strings.TrimSpace(line[idStart:versionStart])
		if id != pkg {
			continue
		}
		if found {
			return "", "", false
		}
		found = true
		end := len(line)
		if versionEnd >= 0 && versionEnd < end {
			end = versionEnd
		}
		version = strings.TrimSpace(line[versionStart:end])
		if version == "" || strings.ContainsAny(version, " \t…") {
			return "", "", false
		}
		if sourceStart >= 0 && sourceStart < len(line) {
			source = strings.TrimSpace(line[sourceStart:])
			if strings.ContainsAny(source, " \t…") {
				return "", "", false
			}
		}
	}
	return version, source, found
}

func wingetTableRule(line string, minWidth int) bool {
	line = strings.TrimSpace(line)
	if len(line) < minWidth {
		return false
	}
	for _, char := range line {
		if char != '-' {
			return false
		}
	}
	return true
}

func (a *NativeByManagerAdapter) CanRemove() bool { return true }

// findClanByManager searches for the clan that manages packages via the
// given binary name (e.g. "apt" → "debian", "emerge" → "gentoo").
// It checks the explicit managerNameToClan reverse map first (handles
// binary names that differ from Manager.Name), then falls back to
// iterating known clans.
func findClanByManager(name string) string {
	if clan, ok := native.ManagerNameToClan(name); ok {
		if _, ok := native.Lookup(clan); ok {
			return clan
		}
	}
	for _, clan := range native.KnownClans() {
		if mgr, ok := native.Lookup(clan); ok && mgr.Name == name {
			return clan
		}
	}
	return ""
}

func nativeManagerCommand(ctx context.Context, rn run.Runner, managerName, clan, action, pkg string) []string {
	if managerName == "" {
		switch action {
		case "install":
			return native.BuildInstallCmd(clan, pkg)
		case "check":
			return native.BuildCheckCmd(clan, pkg)
		case "search":
			return native.BuildSearchCmd(clan, pkg)
		case "remove":
			return native.BuildRemoveCmd(clan, pkg)
		}
		return nil
	}
	var cmd []string
	if managerName == "port" {
		switch action {
		case "install":
			cmd = native.BuildManagerInstallCmd(managerName, pkg)
		case "check":
			cmd = native.BuildManagerCheckCmd(managerName, pkg)
		case "search":
			cmd = native.BuildManagerSearchCmd(managerName, pkg)
		case "remove":
			cmd = native.BuildManagerRemoveCmd(managerName, pkg)
		}
	} else {
		switch action {
		case "install":
			cmd = native.BuildInstallCmd(clan, pkg)
		case "check":
			cmd = native.BuildCheckCmd(clan, pkg)
		case "search":
			cmd = native.BuildSearchCmd(clan, pkg)
		case "remove":
			cmd = native.BuildRemoveCmd(clan, pkg)
		}
		cmd = replaceManagerBinary(cmd, managerName, clan)
	}
	if managerName == "port" && !run.LookPath(ctx, rn, "port") && run.LookPath(ctx, rn, "/opt/local/bin/port") {
		for i, arg := range cmd {
			if arg == "port" {
				cmd[i] = "/opt/local/bin/port"
				break
			}
		}
	}
	return cmd
}

func macPortsAvailable(ctx context.Context, rn run.Runner) bool {
	return run.LookPath(ctx, rn, "port") || run.LookPath(ctx, rn, "/opt/local/bin/port")
}

// macPortsInstalled parses `port installed <name>`. MacPorts can return exit
// status zero when no ports are installed, so only explicit inventory output
// is evidence of presence or absence.
func macPortsInstalled(stdout []byte, pkg string) (present, known bool) {
	text := strings.TrimSpace(string(stdout))
	if text == "No ports are installed." || text == "None of the specified ports are installed." {
		return false, true
	}
	portName := pkg
	if slash := strings.LastIndexByte(portName, '/'); slash >= 0 {
		portName = portName[slash+1:]
	}
	lines := strings.Split(text, "\n")
	if len(lines) < 2 || lines[0] != "The following ports are currently installed:" {
		return false, false
	}
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 2 || len(fields) > 3 || (fields[0] != pkg && fields[0] != portName) || len(fields[1]) < 2 || fields[1][0] != '@' {
			return false, false
		}
		if len(fields) == 3 && fields[2] != "(active)" && fields[2] != "(inactive)" {
			return false, false
		}
		if len(fields) == 3 && fields[2] == "(active)" {
			present = true
		}
	}
	return present, true
}

// validateNativeResolvedInstallOperation fail-closes on non-canonical
// resolved operations: exactly one install operation with mutation effect and
// no description, command, or arbitrary code. It mirrors the ecosystem
// operation contract so every adapter rejects forged plans the same way.
func validateNativeResolvedInstallOperation(adapter string, resolved *plan.ResolvedInstallPlan) error {
	if len(resolved.Operations) != 1 {
		return fmt.Errorf("%s: resolved operations are unsupported", adapter)
	}
	op := resolved.Operations[0]
	if op.Kind != "install" || op.Effect != plan.EffectMutation || op.Description != "" || op.Command != nil || op.ArbitraryCode {
		return fmt.Errorf("%s: resolved operations are unsupported", adapter)
	}
	return nil
}

// Compile-time interface checks.
var _ AdapterV2 = (*NativeAdapter)(nil)
var _ AdapterV2 = (*NativeByManagerAdapter)(nil)
var _ Versioner = (*NativeByManagerAdapter)(nil)

// replaceManagerBinary replaces the binary name in a native manager command
// with the actual binary name (e.g. "dnf5" instead of "dnf"). This handles
// the case where a manager kind (e.g. "dnf5") maps to a clan whose default
// binary is different. It skips any known elevation prefix (sudo, pkexec).
func replaceManagerBinary(cmd []string, managerName, clan string) []string {
	if len(cmd) == 0 {
		return cmd
	}
	nm, ok := native.Lookup(clan)
	if !ok {
		return cmd
	}
	// If the manager name matches the clan's default binary, no change needed.
	if managerName == nm.Name {
		return cmd
	}
	// Skip known elevation prefixes to reach the actual manager binary.
	start := 0
	if len(cmd) > 1 && run.IsElevationPrefix(cmd[0]) {
		start = 1
	}
	if start < len(cmd) && cmd[start] == nm.Name {
		cmd[start] = managerName
	}
	return cmd
}
