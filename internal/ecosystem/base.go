// Package ecosystem provides language-ecosystem adapters (cargo, go, pip, pipx,
// uv, aur). Each adapter follows the same pattern — native PATH availability,
// a package query for checks, and a package install command.
//
// The BaseAdapter struct implements exec.AdapterV2 generically; each concrete
// adapter is just a BaseConfig + registration. See the registry.go file
// for the mapping of method names to adapters.
package ecosystem

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/methodkind"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

// BaseConfig describes one language adapter. Most adapters share this
// shape; only AUR needs special handling (configurable helper binary).
type BaseConfig struct {
	// KindName matches the method_order entry in schema.toml.
	KindName string

	// Binary is the name of the tool that must exist on PATH
	// (e.g. "cargo", "go", "pip").
	Binary string

	// CheckTmpl is the command template for checking installation.
	// "{pkg}" is replaced with the package name; "{bin}" with the binary
	// name derived from the package/import path (last path element, or the
	// element after /cmd/).
	CheckTmpl []string

	// CheckPath, when set, checks an executable name directly on PATH instead
	// of running CheckTmpl. It accepts the same placeholders.
	CheckPath string

	// CheckOutput optionally validates stdout after CheckTmpl succeeds.
	CheckOutput CheckOutputMatcher

	// InstallTmpl is the command template for installing.
	// "{pkg}" is replaced with the package name.
	InstallTmpl []string

	// RemoveTmpl is the command template for uninstalling.
	// "{pkg}" is replaced with the package name. When empty, the
	// adapter does not support automated removal.
	RemoveTmpl []string

	// AvailableExtra, if set, is tried as the Available binary when
	// Binary is not found (e.g. "pip3" when "pip" is missing).
	AvailableExtra string
}

// CheckOutputMatcher reports whether command output confirms pkg is installed.
type CheckOutputMatcher func(output, pkg string) bool

// BaseAdapter implements exec.AdapterV2 for a BaseConfig.
type BaseAdapter struct {
	config BaseConfig
}

var errInstalledPackageAbsent = errors.New("installed package is absent")

func absentInstalledPackage(kind, pkg string) error {
	return fmt.Errorf("%s: package %q is not installed: %w", kind, pkg, errInstalledPackageAbsent)
}

// NewBaseAdapter creates an adapter from a static config.
func NewBaseAdapter(config BaseConfig) *BaseAdapter {
	return &BaseAdapter{config: config}
}

func (a *BaseAdapter) Kind() string { return a.config.KindName }

// Available checks whether the required binary exists in PATH.
func (a *BaseAdapter) Available(ctx context.Context, rn run.Runner) bool {
	if run.LookPath(ctx, rn, a.config.Binary) {
		return true
	}
	if a.config.AvailableExtra != "" {
		return run.LookPath(ctx, rn, a.config.AvailableExtra)
	}
	return false
}

// commandForAvailableBinary rewrites commands that invoke Binary when the
// adapter was admitted through AvailableExtra. AvailableExtra is deliberately
// limited to drop-in executable aliases (for example pip3 for pip and
// code-insiders for code), so argv after the executable remains unchanged.
func (a *BaseAdapter) commandForAvailableBinary(ctx context.Context, rn run.Runner, cmd []string) []string {
	if len(cmd) == 0 || a.config.AvailableExtra == "" || cmd[0] != a.config.Binary {
		return cmd
	}
	if run.LookPath(ctx, rn, a.config.Binary) || !run.LookPath(ctx, rn, a.config.AvailableExtra) {
		return cmd
	}
	out := append([]string(nil), cmd...)
	out[0] = a.config.AvailableExtra
	return out
}

func (a *BaseAdapter) runConfiguredBinary(ctx context.Context, rn run.Runner, args ...string) run.Result {
	cmd := append([]string{a.config.Binary}, args...)
	cmd = a.commandForAvailableBinary(ctx, rn, cmd)
	return rn.Run(ctx, cmd[0], cmd[1:]...)
}

// Check runs the check command template. Exit 0 means installed.
// Returns false immediately if the adapter's binary is not available.
func (a *BaseAdapter) Check(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	if !a.Available(ctx, rn) {
		return false
	}
	if a.config.CheckPath != "" {
		name := a.buildCmd([]string{a.config.CheckPath}, tool, mc)[0]
		return run.LookPath(ctx, rn, name)
	}
	if a.config.KindName == "flatpak" {
		return a.checkFlatpak(ctx, rn, tool, mc)
	}
	if a.config.KindName == "snap" {
		return a.checkSnap(ctx, rn, tool, mc)
	}
	if a.config.KindName == "pip" {
		return a.checkPip(ctx, rn, tool, mc)
	}
	if a.config.KindName == "pipx" {
		return a.checkPipx(ctx, rn, tool, mc)
	}
	if a.config.KindName == "uv" {
		return a.checkUV(ctx, rn, tool, mc)
	}
	if a.config.KindName == "gem" {
		return a.checkGem(ctx, rn, tool, mc)
	}
	if a.config.KindName == "composer" {
		return a.checkComposer(ctx, rn, tool, mc)
	}
	if a.config.KindName == "bun" {
		return a.checkBun(ctx, rn, tool, mc)
	}
	if a.config.KindName == "pnpm" {
		return a.checkPNPM(ctx, rn, tool, mc)
	}
	if a.config.KindName == "yarn" {
		return a.checkYarn(ctx, rn, tool, mc)
	}
	if a.config.KindName == "npm" {
		return a.checkNPM(ctx, rn, tool, mc)
	}
	cmd := a.buildCmd(a.config.CheckTmpl, tool, mc)
	if cmd == nil {
		return false
	}
	cmd = a.commandForAvailableBinary(ctx, rn, cmd)
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	if res.Err != nil || res.ExitCode != 0 {
		return false
	}
	if a.config.CheckOutput == nil {
		return true
	}
	return a.config.CheckOutput(string(res.Stdout), resolvedPkg(tool, mc))
}

// ResolvePlan records the package selected by the candidate without rewriting
// planner intent. Version, registry, and other identity dimensions stay
// exactly as the planner projected them; InstallResolved consumes them as
// authoritative.
func (a *BaseAdapter) ResolvePlan(_ context.Context, _ run.Runner, tool *config.Tool, mc *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	if err := validatePackageIntent(a.Kind(), tool, mc, intent); err != nil {
		return nil, err
	}
	resolved := intent.Clone()
	if usesRegistryPin(a.Kind(), mc) {
		resolved.Identity.Version = mc.LockedVersion
	}
	return &resolved, nil
}

func usesRegistryPin(kind string, mc *config.MethodCandidate) bool {
	return (kind == "npm" || kind == "pnpm" || kind == "yarn") && mc.LockedVersion != ""
}

func validatePackageIntent(kind string, tool *config.Tool, mc *config.MethodCandidate, intent *plan.ResolvedInstallPlan) error {
	if intent == nil {
		return errors.New(kind + ": nil plan intent")
	}
	if tool == nil || mc == nil {
		return errors.New(kind + ": tool and method are required")
	}
	if resolvedPkg(tool, mc) == "" {
		return errors.New(kind + ": no package name")
	}
	if intent.Identity.Package == "" {
		return errors.New(kind + ": no package name in plan intent")
	}
	if usesRegistryPin(kind, mc) {
		if version, _ := mc.Config["version"].(string); version != "" {
			return fmt.Errorf("%s: locked version requires an unversioned request", kind)
		}
	}
	return nil
}

// Observe reports installed state using VerificationResult-compatible
// semantics. ExactVersion-capable base kinds query and report the actual
// installed version independently from requested-version equality, so a
// different installed version reconciles as drift instead of absence.
func (a *BaseAdapter) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if tool == nil || mc == nil {
		return plan.Observation{}, errors.New(a.config.KindName + ": tool and method are required")
	}
	pkg := resolvedPkg(tool, mc)
	if pkg == "" {
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	if observation, handled := a.observeSpecializedInventory(ctx, rn, tool, mc, pkg); handled {
		return observation, nil
	}
	requestedVersion, _ := mc.Config["version"].(string)
	// A versionless declaration still needs a verified inventory; a failed
	// boolean Check does not prove absence for methods with version queries.
	if contract, ok := methodkind.Lookup(a.config.KindName); ok && contract.Supports(methodkind.CapabilityExactVersion) {
		installedVersion, err := a.InstalledVersion(ctx, rn, tool, mc)
		return versionObservation(a.config.KindName, pkg, mc, installedVersion, err)
	}
	if !a.Check(ctx, rn, tool, mc) {
		return absentObservation(pkg), nil
	}
	observation := plan.Observation{
		Presence:    plan.PresencePresent,
		Identity:    plan.ObservedIdentity{Package: pkg},
		KnownFields: []plan.IdentityField{plan.FieldPackage},
	}
	if requestedVersion != "" {
		observation.Identity.Version = requestedVersion
		observation.KnownFields = append(observation.KnownFields, plan.FieldVersion)
	}
	projectObservedScope(a.config.KindName, mc, &observation)
	return observation, nil
}

func absentObservation(pkg string) plan.Observation {
	return plan.Observation{
		Presence:    plan.PresenceAbsent,
		Identity:    plan.ObservedIdentity{Package: pkg},
		KnownFields: []plan.IdentityField{plan.FieldPackage},
	}
}

func versionObservation(kind, pkg string, mc *config.MethodCandidate, installedVersion string, err error) (plan.Observation, error) {
	if errors.Is(err, errInstalledPackageAbsent) {
		return absentObservation(pkg), nil
	}
	if err != nil {
		return plan.Observation{Presence: plan.PresenceBroken, Detail: err.Error()}, err
	}
	if installedVersion == "" {
		return plan.Observation{Presence: plan.PresenceUnknown, Detail: kind + ": installed version was not reported"}, nil
	}
	observation := plan.Observation{
		Presence:    plan.PresencePresent,
		Identity:    plan.ObservedIdentity{Package: pkg, Version: installedVersion},
		KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion},
	}
	projectObservedScope(kind, mc, &observation)
	return observation, nil
}

func (a *BaseAdapter) observeSpecializedInventory(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, pkg string) (plan.Observation, bool) {
	switch a.config.KindName {
	case "apm":
		res := a.runConfiguredBinary(ctx, rn, "list", "--installed", "--bare")
		if err := run.CheckResultCompleteOutput(res, "apm: installed package inventory"); err != nil {
			return plan.Observation{Presence: plan.PresenceUnknown, Detail: err.Error()}, true
		}
		var installedVersion string
		for line := range strings.Lines(string(res.Stdout)) {
			row := strings.TrimSpace(line)
			if row == "" {
				continue
			}
			at := strings.LastIndexByte(row, '@')
			if at <= 0 || at == len(row)-1 {
				return plan.Observation{Presence: plan.PresenceBroken, Detail: "apm: malformed installed package row"}, true
			}
			name, version := row[:at], row[at+1:]
			if name == pkg {
				if installedVersion != "" {
					return plan.Observation{Presence: plan.PresenceBroken, Detail: "apm: duplicate installed package row"}, true
				}
				installedVersion = version
			}
		}
		if installedVersion != "" {
			return plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: pkg, Version: installedVersion}, KnownFields: []plan.IdentityField{plan.FieldPackage, plan.FieldVersion}}, true
		}
		return plan.Observation{Presence: plan.PresenceAbsent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, true
	case "snap":
		return a.observeSnapInventory(ctx, rn, pkg), true
	case "vscode", "vscodium":
		return a.observeEditorExtensions(ctx, rn, pkg), true
	case "appman":
		if a.Available(ctx, rn) && run.LookPath(ctx, rn, pkg) {
			return plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, true
		}
		return plan.Observation{Presence: plan.PresenceUnknown, Detail: "appman path lookup cannot prove package absence"}, true
	case "mas":
		for _, ch := range pkg {
			if ch < '0' || ch > '9' {
				return plan.Observation{Presence: plan.PresenceUnknown, Detail: "mas: app list reports numeric IDs only"}, true
			}
		}
		res := a.runConfiguredBinary(ctx, rn, "list")
		if err := run.CheckResultCompleteOutput(res, "mas: installed app inventory"); err != nil {
			return plan.Observation{Presence: plan.PresenceUnknown, Detail: err.Error()}, true
		}
		found := false
		seen := make(map[string]bool)
		for line := range strings.Lines(string(res.Stdout)) {
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			if len(fields) < 2 || seen[fields[0]] {
				return plan.Observation{Presence: plan.PresenceBroken, Detail: "mas: malformed app inventory"}, true
			}
			for _, ch := range fields[0] {
				if ch < '0' || ch > '9' {
					return plan.Observation{Presence: plan.PresenceBroken, Detail: "mas: malformed app inventory"}, true
				}
			}
			seen[fields[0]] = true
			found = found || fields[0] == pkg
		}
		if found {
			return plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, true
		}
		return plan.Observation{Presence: plan.PresenceAbsent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, true
	case "cask":
		// -1 makes the line-oriented inventory explicit even if the
		// invocation environment is changed to a terminal.
		res := a.runConfiguredBinary(ctx, rn, "list", "--cask", "-1")
		if err := run.CheckResultCompleteOutput(res, "brew: cask inventory"); err != nil {
			return plan.Observation{Presence: plan.PresenceUnknown, Detail: err.Error()}, true
		}
		seen := make(map[string]bool)
		found := false
		for line := range strings.Lines(string(res.Stdout)) {
			row := strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			if row == "" {
				continue
			}
			if !validCaskInventoryToken(row) || seen[row] {
				return plan.Observation{Presence: plan.PresenceBroken, Detail: "brew: malformed cask inventory"}, true
			}
			seen[row] = true
			if row == pkg {
				found = true
			}
		}
		if found {
			return plan.Observation{Presence: plan.PresencePresent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, true
		}
		return plan.Observation{Presence: plan.PresenceAbsent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, true
	case "flatpak":
		ref := strings.TrimPrefix(pkg, "app/")
		parts := strings.Split(ref, "/")
		if len(parts) != 1 && len(parts) != 3 || parts[0] == "" {
			return plan.Observation{Presence: plan.PresenceBroken, Detail: "flatpak: invalid application ref"}, true
		}
		refArch, refBranch := "", ""
		if len(parts) == 3 {
			refArch, refBranch = parts[1], parts[2]
		}
		if branch, _ := mc.Config["branch"].(string); branch != "" && refBranch != "" && branch != refBranch {
			return plan.Observation{Presence: plan.PresenceBroken, Detail: "flatpak: conflicting application branches"}, true
		}
		args := []string{"list"}
		if scope := flatpakScopeArg(mc); scope != "" {
			args = append(args, scope)
		}
		args = append(args, "--app", "--columns=application,origin,installation,arch,branch")
		res := rn.Run(ctx, "flatpak", args...)
		if err := run.CheckResultCompleteOutput(res, "flatpak: application inventory"); err != nil {
			return plan.Observation{Presence: plan.PresenceUnknown, Detail: err.Error()}, true
		}
		requestedRemote, _ := mc.Config["remote"].(string)
		requestedBranch, _ := mc.Config["branch"].(string)
		requestedScope, _ := mc.Config["scope"].(string)
		var selected, observed plan.ObservedIdentity
		var hasSelected bool
		matches, exactMatches := 0, 0
		for line := range strings.Lines(string(res.Stdout)) {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			fields := strings.Fields(line)
			if (len(fields) == 5 && strings.EqualFold(fields[0], "application")) ||
				(len(fields) == 6 && strings.EqualFold(fields[0], "application") && strings.EqualFold(fields[1], "id")) {
				continue
			}
			if len(fields) != 5 || fields[0] == "" || fields[1] == "" || fields[2] == "" || fields[3] == "" || fields[4] == "" {
				return plan.Observation{Presence: plan.PresenceBroken, Detail: "flatpak: malformed application inventory row"}, true
			}
			rowScope := ""
			switch fields[2] {
			case "user":
				rowScope = string(plan.ScopeUser)
			case "system", "default":
				rowScope = string(plan.ScopeSystem)
			default:
				return plan.Observation{Presence: plan.PresenceBroken, Detail: "flatpak: unknown installation in application inventory"}, true
			}
			if fields[0] != parts[0] || (requestedScope != "" && requestedScope != rowScope) ||
				(refArch != "" && refArch != fields[3]) || (refBranch != "" && refBranch != fields[4]) {
				continue
			}
			matches++
			identity := plan.ObservedIdentity{
				Package: pkg, Source: fields[1], Architecture: fields[3], Revision: fields[4], Scope: rowScope,
			}
			if (requestedRemote == "" || requestedRemote == fields[1]) &&
				(requestedBranch == "" || requestedBranch == fields[4]) {
				exactMatches++
				selected = identity
				hasSelected = true
			}
			observed = identity
		}
		if exactMatches > 1 {
			return plan.Observation{Presence: plan.PresenceBroken, Detail: "flatpak: ambiguous installed application identity"}, true
		}
		if hasSelected {
			observed = selected
		} else if matches > 1 {
			return plan.Observation{Presence: plan.PresenceBroken, Detail: "flatpak: ambiguous installed application identity"}, true
		}
		if matches == 0 {
			return plan.Observation{Presence: plan.PresenceAbsent, Identity: plan.ObservedIdentity{Package: pkg}, KnownFields: []plan.IdentityField{plan.FieldPackage}}, true
		}
		return plan.Observation{Presence: plan.PresencePresent, Identity: observed, KnownFields: []plan.IdentityField{
			plan.FieldPackage, plan.FieldSource, plan.FieldArchitecture, plan.FieldRevision, plan.FieldScope,
		}}, true
	default:
		return plan.Observation{}, false
	}
}

// Homebrew's `brew list --cask -1` emits bare cask tokens, one per line.
// The accepted punctuation is the Homebrew cask-token alphabet (including
// version/channel suffixes such as @beta), not arbitrary diagnostic text.
func validCaskInventoryToken(token string) bool {
	if token == "" {
		return false
	}
	for _, ch := range token {
		if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || strings.ContainsRune("-_.@+", ch) {
			continue
		}
		return false
	}
	return true
}

func projectObservedScope(kind string, mc *config.MethodCandidate, observation *plan.Observation) {
	if mc == nil || observation == nil || observation.Presence != plan.PresencePresent {
		return
	}
	contract, ok := methodkind.Lookup(kind)
	if !ok {
		return
	}
	field, ok := contract.Fields["scope"]
	if !ok || field.Effects&methodkind.EffectVerify == 0 {
		return
	}
	raw, _ := mc.Config["scope"].(string)
	if raw == "" {
		return
	}
	scope, err := contract.NormalizeScope(raw)
	if err != nil {
		return
	}
	observation.Identity.Scope = string(scope)
	observation.KnownFields = append(observation.KnownFields, plan.FieldScope)
}

// InstallResolved executes only the identity and source selection resolved
// into the plan. Execution-only flags that carry no plan representation
// (for example confinement) still come from the candidate config.
// Explicit operations have no generic interpretation and are rejected rather
// than treated as arbitrary commands.
func (a *BaseAdapter) InstallResolved(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	if err := validatePackageInstall(a.Kind(), rn, resolved); err != nil {
		return err
	}
	if !a.Available(ctx, rn) {
		return fmt.Errorf("%s: binary %q not available on PATH", a.config.KindName, a.config.Binary)
	}
	effectiveTool := tool
	if effectiveTool == nil {
		effectiveTool = &config.Tool{Name: resolved.Tool.Name}
	}
	effectiveMethod, err := resolvedMethodCandidate(mc, resolved)
	if err != nil {
		return fmt.Errorf("%s: resolved method: %w", a.config.KindName, err)
	}
	cmd := a.buildCmd(a.config.InstallTmpl, effectiveTool, effectiveMethod)
	if cmd == nil {
		return fmt.Errorf("%s: no install command", a.config.KindName)
	}
	cmd = a.commandForAvailableBinary(ctx, rn, cmd)
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	return run.CheckResult(res, a.config.KindName+": install")
}

func validatePackageInstall(kind string, rn run.Runner, resolved *plan.ResolvedInstallPlan) error {
	if rn == nil {
		return errors.New(kind + ": runner is required")
	}
	if resolved == nil {
		return errors.New(kind + ": nil resolved plan")
	}
	if err := validateResolvedInstallOperation(kind, resolved); err != nil {
		return err
	}
	if resolved.Identity.Package == "" {
		return errors.New(kind + ": no package name in resolved plan")
	}
	return nil
}

// resolvedMethodCandidate overlays the resolved identity onto a copy of the
// candidate config so buildCmd renders the authoritative package, version,
// source selection, scope, and channel/revision selectors. Execution-only
// fields stay as configured. The input mc is never mutated; a nil mc yields a
// config derived purely from the plan.
func resolvedMethodCandidate(mc *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) (*config.MethodCandidate, error) {
	cfg := make(map[string]any)
	kind := resolved.Candidate.Method
	if mc != nil {
		for key, value := range mc.Config {
			cfg[key] = value
		}
		if mc.Kind != "" {
			kind = mc.Kind
		}
	}
	cfg["pkg"] = resolved.Identity.Package
	if version := resolvedIdentityVersion(resolved.Identity); version != "" {
		cfg["version"] = version
	} else {
		delete(cfg, "version")
	}
	if resolved.Identity.Registry != "" {
		cfg["registry"] = resolved.Identity.Registry
	} else {
		delete(cfg, "registry")
	}
	if resolved.Identity.Source != "" {
		cfg["source"] = resolved.Identity.Source
	} else {
		delete(cfg, "source")
	}

	switch kind {
	case "pip", "pipx":
		setResolvedSourceField(cfg, "index_url", resolved.Sources, plan.SourceIndex)
	case "uv":
		setResolvedSourceField(cfg, "index", resolved.Sources, plan.SourceIndex)
	case "flatpak":
		setResolvedSourceField(cfg, "remote", resolved.Sources, plan.SourceRemote)
	}

	if resolved.Identity.Scope != "" {
		contract, ok := methodkind.Lookup(kind)
		if !ok {
			return nil, fmt.Errorf("unknown method kind %q", kind)
		}
		scope, err := contract.AdapterScope(plan.Scope(resolved.Identity.Scope))
		if err != nil {
			return nil, err
		}
		cfg["scope"] = scope
	}

	applyResolvedSelector(cfg, kind, resolved.Identity.RequestedVersion)
	return &config.MethodCandidate{Kind: kind, Config: cfg}, nil
}

func setResolvedSourceField(cfg map[string]any, field string, sources []plan.SourceReference, role plan.SourceRole) {
	delete(cfg, field)
	for _, source := range sources {
		if source.Role != role {
			continue
		}
		if source.URL != "" {
			cfg[field] = source.URL
		} else if source.Name != "" {
			cfg[field] = source.Name
		}
		return
	}
}

func applyResolvedSelector(cfg map[string]any, kind string, requested *plan.VersionIntent) {
	switch kind {
	case "flatpak":
		delete(cfg, "branch")
		if requested != nil && requested.Mode == plan.VersionGitBranch {
			cfg["branch"] = requested.Value
		}
	case "snap":
		delete(cfg, "channel")
		delete(cfg, "track")
		delete(cfg, "risk")
		delete(cfg, "branch")
		if requested == nil || requested.Mode != plan.VersionChannel || requested.Channel == nil {
			return
		}
		if requested.Channel.Name != "" {
			cfg["channel"] = requested.Channel.Name
		}
		if requested.Channel.Track != "" {
			cfg["track"] = requested.Channel.Track
		}
		if requested.Channel.Risk != "" {
			cfg["risk"] = requested.Channel.Risk
		}
		if requested.Channel.Branch != "" {
			cfg["branch"] = requested.Channel.Branch
		}
	}
}

// resolvedIdentityVersion mirrors plan reconciliation: an exact requested
// version is the desired version even when Identity.Version itself is empty
// (e.g. hand-built plans that only set RequestedVersion).
func resolvedIdentityVersion(identity plan.ResolvedIdentity) string {
	if identity.Version != "" {
		return identity.Version
	}
	if identity.RequestedVersion != nil && identity.RequestedVersion.Mode == plan.VersionExact {
		return identity.RequestedVersion.Value
	}
	return ""
}

func (a *BaseAdapter) CanRemove() bool {
	return len(a.config.RemoveTmpl) > 0
}

// Remove runs the remove command template. Returns nil on success.
func (a *BaseAdapter) Remove(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	cmd := a.buildCmd(a.config.RemoveTmpl, tool, mc)
	if cmd == nil {
		return fmt.Errorf("%s: no remove command", a.config.KindName)
	}
	cmd = a.commandForAvailableBinary(ctx, rn, cmd)
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	return run.CheckResult(res, a.config.KindName+": remove")
}

// buildCmd substitutes {pkg} and {bin} in the template and returns the command.
// {bin} is derived from the resolved package name via goBinaryName — the
// binary name that a Go `go install <import path>` produces (last path
// element, or the element after a "/cmd/" segment when present).
func (a *BaseAdapter) buildCmd(tmpl []string, tool *config.Tool, mc *config.MethodCandidate) []string {
	if len(tmpl) == 0 {
		return nil
	}
	if a.config.KindName == "flatpak" {
		return buildFlatpakCmd(tmpl, tool, mc)
	}
	if a.config.KindName == "npm" && len(tmpl) > 1 {
		return buildNPMCmd(tmpl, tool, mc)
	}
	cmd := exec.SubstitutePkg(tmpl, tool, mc)
	pkg := resolvedPkg(tool, mc)
	if a.config.KindName == "pip" && len(tmpl) > 1 && tmpl[1] == "install" {
		if version, _ := mc.Config["version"].(string); version != "" {
			for i := range cmd {
				if cmd[i] == pkg {
					cmd[i] = pkg + "==" + version
				}
			}
		}
		if indexURL, _ := mc.Config["index_url"].(string); indexURL != "" {
			cmd = append(cmd, "--index-url", indexURL)
		}
	}
	if a.config.KindName == "pipx" {
		cmd = buildPipxCmd(cmd, tool, mc)
	}
	if a.config.KindName == "uv" {
		cmd = buildUVCmd(cmd, tool, mc)
	}
	if a.config.KindName == "gem" {
		cmd = buildGemCmd(cmd, tool, mc)
	}
	if a.config.KindName == "composer" {
		cmd = buildComposerCmd(cmd, tool, mc)
	}
	if a.config.KindName == "bun" {
		cmd = buildBunCmd(cmd, tool, mc)
	}
	if a.config.KindName == "pnpm" {
		cmd = buildPNPMCmd(cmd, tool, mc)
	}
	if a.config.KindName == "yarn" {
		cmd = buildYarnCmd(cmd, tool, mc)
	}
	bin := goBinaryName(pkg)
	for i, arg := range cmd {
		cmd[i] = strings.ReplaceAll(arg, "{bin}", bin)
	}
	if a.config.KindName == "snap" && len(tmpl) > 1 && tmpl[1] == "install" {
		if confinement, _ := mc.Config["confinement"].(string); confinement == "classic" || confinement == "devmode" {
			cmd = append(cmd, "--"+confinement)
		}
		if channel := snapRequestedChannel(mc); channel != "" && channel != "stable" && channel != "latest/stable" {
			cmd = append(cmd, "--channel="+channel)
		}
	}
	return cmd
}

// Match the template slot before substitution. A package may itself be
// named "npm" or "install", neither of which can change the executable or verb.
func buildNPMCmd(tmpl []string, tool *config.Tool, mc *config.MethodCandidate) []string {
	cmd := exec.SubstitutePkg(tmpl, tool, mc)
	pkg := resolvedPkg(tool, mc)
	switch cmd[1] {
	case "install":
		if version, _ := mc.Config["version"].(string); version != "" {
			for i := range cmd {
				if tmpl[i] == "{pkg}" {
					cmd[i] = pkg + "@" + version
				}
			}
		}
		if registry, _ := mc.Config["registry"].(string); registry != "" {
			cmd = append(cmd, "--registry", registry)
		}
		// npm 12 blocks install-time lifecycle scripts unless the package
		// is explicitly allowed. The requested package's own scripts are
		// part of installing it, so scope the allowance to that dependency
		// identity; npm 10/11 accept the unknown config without a warning.
		// --ignore-scripts and strict user policy still take precedence.
		cmd = append(cmd, "--allow-scripts="+registryInventoryName(pkg))
	case "uninstall":
		for i := range cmd {
			if tmpl[i] == "{pkg}" {
				cmd[i] = registryInventoryName(pkg)
			}
		}
	}
	return cmd
}

func snapRequestedChannel(mc *config.MethodCandidate) string {
	if mc == nil {
		return ""
	}
	if channel, _ := mc.Config["channel"].(string); channel != "" {
		return channel
	}
	track, _ := mc.Config["track"].(string)
	risk, _ := mc.Config["risk"].(string)
	branch, _ := mc.Config["branch"].(string)
	if track == "" && risk == "" && branch == "" {
		return ""
	}
	if track == "" {
		track = "latest"
	}
	if risk == "" {
		risk = "stable"
	}
	channel := track + "/" + risk
	if branch != "" {
		channel += "/" + branch
	}
	return channel
}

func snapTrackingFromInfo(output, pkg string) (string, bool) {
	name, tracking, hasTracking := "", "", false
	for _, line := range strings.Split(output, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "name":
			if name != "" {
				return "", false
			}
			name = strings.TrimSpace(value)
		case "tracking":
			if hasTracking {
				return "", false
			}
			tracking, hasTracking = strings.TrimSpace(value), true
		}
	}
	if name != pkg {
		return "", false
	}
	if !hasTracking || tracking == "" {
		return "-", true
	}
	return tracking, validSnapTracking(tracking) && !strings.Contains(tracking, "…")
}

func snapChannelPrefix(channel string) (string, bool) {
	parts := strings.Split(channel, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" {
		return "", false
	}
	return parts[0] + "/" + parts[1], true
}

func snapTrackingFromList(output, pkg string) (string, bool) {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 6 && fields[0] == pkg {
			return fields[3], true
		}
	}
	return "", false
}

func (a *BaseAdapter) checkSnap(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	pkg := resolvedPkg(tool, mc)
	res := rn.Run(ctx, "snap", "list", pkg)
	if res.Err != nil || res.ExitCode != 0 {
		return false
	}
	want := snapRequestedChannel(mc)
	if want == "" {
		return true
	}
	got, found := snapTrackingFromList(string(res.Stdout), pkg)
	if found && !strings.Contains(got, "…") {
		if !strings.Contains(want, "/") {
			want = "latest/" + want
		}
		return got == want
	}
	listTracking := got
	// `snap list` abbreviates branches, so use `snap info` for the full
	// daemon-reported tracking channel before comparing it.
	res = rn.Run(ctx, "snap", "info", pkg)
	if err := run.CheckResultCompleteOutput(res, "snap: tracking channel"); err != nil {
		return false
	}
	got, ok := snapTrackingFromInfo(string(res.Stdout), pkg)
	if !ok {
		return false
	}
	if found {
		listPrefix, listOK := snapChannelPrefix(listTracking)
		infoPrefix, infoOK := snapChannelPrefix(got)
		if strings.Contains(listTracking, "…") && (!listOK || !infoOK || listPrefix != infoPrefix) {
			return false
		}
	}
	if !strings.Contains(want, "/") {
		want = "latest/" + want
	}
	return got == want
}

func flatpakRef(tool *config.Tool, mc *config.MethodCandidate) string {
	ref := resolvedPkg(tool, mc)
	if branch, _ := mc.Config["branch"].(string); branch != "" {
		switch {
		case strings.HasSuffix(ref, "/"):
			ref += branch
		case !strings.Contains(strings.TrimPrefix(ref, "app/"), "/"):
			ref += "//" + branch
		}
	}
	return ref
}

func flatpakScopeArg(mc *config.MethodCandidate) string {
	if mc == nil {
		return ""
	}
	scope, _ := mc.Config["scope"].(string)
	switch scope {
	case "user":
		return "--user"
	case "system":
		return "--system"
	default:
		return ""
	}
}

func buildFlatpakCmd(tmpl []string, tool *config.Tool, mc *config.MethodCandidate) []string {
	if len(tmpl) < 2 {
		return exec.SubstitutePkg(tmpl, tool, mc)
	}
	ref := flatpakRef(tool, mc)
	scope := flatpakScopeArg(mc)
	switch tmpl[1] {
	case "install":
		cmd := []string{"flatpak", "install", "-y"}
		if scope != "" {
			cmd = append(cmd, scope)
		}
		if remote, _ := mc.Config["remote"].(string); remote != "" {
			cmd = append(cmd, remote)
		}
		return append(cmd, ref)
	case "uninstall":
		cmd := []string{"flatpak", "uninstall", "-y"}
		if scope != "" {
			cmd = append(cmd, scope)
		}
		return append(cmd, ref)
	case "info":
		cmd := []string{"flatpak", "info"}
		if scope != "" {
			cmd = append(cmd, scope)
		}
		return append(cmd, ref)
	default:
		return exec.SubstitutePkg(tmpl, tool, mc)
	}
}

func (a *BaseAdapter) checkFlatpak(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	cmd := []string{"flatpak", "info"}
	if scope := flatpakScopeArg(mc); scope != "" {
		cmd = append(cmd, scope)
	}
	remote, _ := mc.Config["remote"].(string)
	if remote != "" {
		cmd = append(cmd, "--show-origin")
	}
	cmd = append(cmd, flatpakRef(tool, mc))
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	if res.Err != nil || res.ExitCode != 0 {
		return false
	}
	if remote == "" {
		return true
	}
	return strings.TrimSpace(string(res.Stdout)) == remote
}

func pipVersionFromShow(output string) (string, bool) {
	for _, line := range strings.Split(output, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "Version") {
			continue
		}
		version := strings.TrimSpace(value)
		return version, version != ""
	}
	return "", false
}

func pipShowReportsMissing(stderr, pkg string) bool {
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "WARNING:"))
		if strings.EqualFold(line, "Package(s) not found: "+pkg) {
			return true
		}
	}
	return false
}

func (a *BaseAdapter) checkPip(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	pkg := resolvedPkg(tool, mc)
	res := a.runConfiguredBinary(ctx, rn, "show", pkg)
	if res.Err != nil || res.ExitCode != 0 {
		return false
	}
	want, _ := mc.Config["version"].(string)
	if want == "" {
		return true
	}
	got, ok := pipVersionFromShow(string(res.Stdout))
	return ok && got == want
}

// InstalledVersion reports versions for BaseAdapter methods whose underlying
// CLI exposes a stable installed-version query. Methods without such a query
// return an empty version rather than inferring one from the requested config.
func (a *BaseAdapter) InstalledVersion(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (string, error) {
	pkg := resolvedPkg(tool, mc)
	switch a.config.KindName {
	case "pip":
		res := a.runConfiguredBinary(ctx, rn, "show", pkg)
		if err := run.CheckResultCompleteOutput(res, "pip: show installed version"); err != nil {
			if res.Err == nil && res.WaitErr == nil && res.ExitCode != 0 && pipShowReportsMissing(string(res.Stderr), pkg) {
				return "", absentInstalledPackage("pip", pkg)
			}
			return "", err
		}
		version, ok := pipVersionFromShow(string(res.Stdout))
		if !ok {
			return "", fmt.Errorf("pip: installed package %q did not report a Version field", pkg)
		}
		return version, nil
	case "pipx":
		return a.pipxInstalledVersion(ctx, rn, pkg, mc)
	case "uv":
		return a.uvInstalledVersion(ctx, rn, pkg)
	case "gem":
		requested, _ := mc.Config["version"].(string)
		return a.gemInstalledVersion(ctx, rn, pkg, requested)
	case "composer":
		return a.composerInstalledVersion(ctx, rn, pkg)
	case "bun":
		return a.bunInstalledVersion(ctx, rn, pkg)
	case "pnpm":
		return a.pnpmInstalledVersion(ctx, rn, pkg)
	case "yarn":
		return a.yarnInstalledVersion(ctx, rn, pkg)
	case "npm":
		return a.npmInstalledVersion(ctx, rn, pkg)
	default:
		return "", nil
	}
}

type pipxListOutput struct {
	Venvs map[string]*struct {
		Metadata *struct {
			MainPackage *struct {
				Package        string `json:"package"`
				PackageVersion string `json:"package_version"`
			} `json:"main_package"`
		} `json:"metadata"`
	} `json:"venvs"`
}

func buildPipxCmd(cmd []string, tool *config.Tool, mc *config.MethodCandidate) []string {
	if len(cmd) < 2 {
		return cmd
	}
	pkg := resolvedPkg(tool, mc)
	version, _ := mc.Config["version"].(string)
	scope, _ := mc.Config["scope"].(string)
	indexURL, _ := mc.Config["index_url"].(string)
	switch cmd[1] {
	case "install":
		out := []string{"pipx", "install"}
		if scope == "global" {
			out = append(out, "--global")
		}
		if indexURL != "" {
			out = append(out, "--index-url", indexURL)
		}
		spec := pkg
		if version != "" {
			spec += "==" + version
		}
		return append(out, spec)
	case "uninstall":
		out := []string{"pipx", "uninstall"}
		if scope == "global" {
			out = append(out, "--global")
		}
		return append(out, pkg)
	}
	return cmd
}

func (a *BaseAdapter) pipxInstalledVersion(ctx context.Context, rn run.Runner, pkg string, mc *config.MethodCandidate) (string, error) {
	args := []string{"list", "--json"}
	if scope, _ := mc.Config["scope"].(string); scope == "global" {
		args = append(args, "--global")
	}
	res := a.runConfiguredBinary(ctx, rn, args...)
	if err := run.CheckResultCompleteOutput(res, "pipx: list installed version"); err != nil {
		return "", err
	}
	var parsed pipxListOutput
	if err := json.Unmarshal(res.Stdout, &parsed); err != nil || parsed.Venvs == nil {
		return "", fmt.Errorf("pipx: invalid list output")
	}

	exactFound := false
	exactVersion := ""
	fallbackFound := false
	fallbackVersion := ""
	fallbackAmbiguous := false
	want := pipxCanonicalName(pkg)
	for key, venv := range parsed.Venvs {
		if venv == nil || venv.Metadata == nil || venv.Metadata.MainPackage == nil {
			return "", fmt.Errorf("pipx: invalid list output")
		}
		main := venv.Metadata.MainPackage
		if pipxCanonicalName(key) == want {
			if pipxCanonicalName(main.Package) != want {
				// A venv named like the requested package whose metadata
				// names a different (or no) package — e.g. a --suffix
				// install or renamed venv — proves neither presence nor
				// absence.
				return "", nil
			}
			exactFound = true
			exactVersion = main.PackageVersion
		}
		if pipxCanonicalName(main.Package) == want {
			if !fallbackFound {
				fallbackFound = true
				fallbackVersion = main.PackageVersion
			} else if fallbackVersion != main.PackageVersion {
				fallbackAmbiguous = true
			}
		}
	}
	if exactFound {
		return exactVersion, nil
	}
	if !fallbackFound {
		return "", absentInstalledPackage("pipx", pkg)
	}
	if fallbackAmbiguous {
		return "", nil
	}
	return fallbackVersion, nil
}

// pipxCanonicalName normalizes a Python distribution name per PEP 503:
// runs of '-', '_' and '.' collapse to '-', and the result compares
// case-insensitively. pipx applies the same normalization to venv directory
// names, so demo_pkg, demo.pkg and demo-pkg identify one installation.
func pipxCanonicalName(name string) string {
	lower := strings.ToLower(name)
	var b strings.Builder
	b.Grow(len(lower))
	dash := false
	for i := 0; i < len(lower); i++ {
		if c := lower[i]; c == '-' || c == '_' || c == '.' {
			if !dash {
				b.WriteByte('-')
				dash = true
			}
			continue
		}
		b.WriteByte(lower[i])
		dash = false
	}
	return b.String()
}

func (a *BaseAdapter) checkPipx(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	pkg := resolvedPkg(tool, mc)
	version, err := a.pipxInstalledVersion(ctx, rn, pkg, mc)
	if err != nil {
		return false
	}
	want, _ := mc.Config["version"].(string)
	return want == "" || version == want
}

func buildUVCmd(cmd []string, tool *config.Tool, mc *config.MethodCandidate) []string {
	if len(cmd) < 3 || cmd[0] != "uv" || cmd[1] != "tool" {
		return cmd
	}
	pkg := resolvedPkg(tool, mc)
	switch cmd[2] {
	case "install":
		out := []string{"uv", "tool", "install"}
		if index, _ := mc.Config["index"].(string); index != "" {
			out = append(out, "--index", index)
		}
		if version, _ := mc.Config["version"].(string); version != "" {
			pkg += "==" + version
		}
		return append(out, pkg)
	case "uninstall":
		return []string{"uv", "tool", "uninstall", pkg}
	}
	return cmd
}

func uvVersionFromList(output, pkg string) (string, bool) {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 || fields[0] != pkg {
			continue
		}
		return strings.TrimPrefix(fields[1], "v"), true
	}
	return "", false
}

func (a *BaseAdapter) uvInstalledVersion(ctx context.Context, rn run.Runner, pkg string) (string, error) {
	res := a.runConfiguredBinary(ctx, rn, "tool", "list")
	if err := run.CheckResultCompleteOutput(res, "uv: list installed version"); err != nil {
		return "", err
	}
	stdout := string(res.Stdout)
	if strings.TrimSpace(stdout) == "" && strings.EqualFold(strings.TrimSpace(string(res.Stderr)), "No tools installed") {
		return "", absentInstalledPackage("uv", pkg)
	}
	if !uvToolListValid(stdout) {
		// uv's human-readable list format can vary. An unrecognized response
		// does not prove absence, so leave observation uncertain.
		return "", nil
	}
	version, ok := uvVersionFromList(stdout, pkg)
	if !ok {
		return "", absentInstalledPackage("uv", pkg)
	}
	return version, nil
}

func uvToolListValid(output string) bool {
	output = strings.TrimSpace(output)
	if strings.EqualFold(output, "No tools installed") {
		return true
	}
	if output == "" {
		return false
	}
	seenTool := false
	lines := strings.Split(output, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "- ") {
			if !seenTool {
				return false
			}
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.HasPrefix(fields[1], "v") || strings.TrimPrefix(fields[1], "v") == "" {
			return false
		}
		seenTool = true
	}
	return seenTool
}

func (a *BaseAdapter) checkUV(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	version, err := a.uvInstalledVersion(ctx, rn, resolvedPkg(tool, mc))
	if err != nil || version == "" {
		return false
	}
	want, _ := mc.Config["version"].(string)
	return want == "" || version == want
}

func buildGemCmd(cmd []string, tool *config.Tool, mc *config.MethodCandidate) []string {
	if len(cmd) < 2 || cmd[0] != "gem" {
		return cmd
	}
	pkg := resolvedPkg(tool, mc)
	version, _ := mc.Config["version"].(string)
	source, _ := mc.Config["source"].(string)
	scope, _ := mc.Config["scope"].(string)
	switch cmd[1] {
	case "install":
		out := []string{"gem", "install", pkg}
		if version != "" {
			out = append(out, "--version", version)
		}
		if source != "" {
			out = append(out, "--clear-sources", "--source", source)
		}
		if scope == "user" {
			out = append(out, "--user-install")
		}
		return out
	case "uninstall":
		out := []string{"gem", "uninstall", pkg, "--executables", "--ignore-dependencies"}
		if version != "" {
			out = append(out, "--version", version)
		}
		if scope == "user" {
			out = append(out, "--user-install")
		}
		return out
	}
	return cmd
}

func gemVersionsFromList(output, pkg string) ([]string, bool) {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, pkg+" (") || !strings.HasSuffix(line, ")") {
			continue
		}
		raw := strings.TrimSuffix(strings.TrimPrefix(line, pkg+" ("), ")")
		parts := strings.Split(raw, ",")
		versions := make([]string, 0, len(parts))
		for _, part := range parts {
			if version := strings.TrimSpace(part); version != "" {
				versions = append(versions, version)
			}
		}
		return versions, true
	}
	return nil, false
}

func (a *BaseAdapter) gemInstalledVersion(ctx context.Context, rn run.Runner, pkg, requested string) (string, error) {
	res := a.runConfiguredBinary(ctx, rn, "list", "--local", "--exact", pkg, "--all")
	if err := run.CheckResultCompleteOutput(res, "gem: list installed version"); err != nil {
		return "", err
	}
	versions, found := gemVersionsFromList(string(res.Stdout), pkg)
	if found {
		if len(versions) == 0 {
			return "", nil
		}
		for _, version := range versions {
			if requested != "" && version == requested {
				return version, nil
			}
		}
		return versions[0], nil
	}
	if !gemListOutputValid(string(res.Stdout)) {
		return "", nil
	}
	return "", absentInstalledPackage("gem", pkg)
}

func gemListOutputValid(output string) bool {
	// An exact-name query with no matches prints nothing (RubyGems emits a
	// lone newline for zero matches), and the bare header reports an empty
	// gem home. All of these mean absent, not broken.
	trimmed := strings.TrimSpace(output)
	if trimmed == "" || trimmed == "*** LOCAL GEMS ***" {
		return true
	}
	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		name, versions, ok := strings.Cut(line, " (")
		if !ok || name == "" || !strings.HasSuffix(versions, ")") {
			return false
		}
		versions = strings.TrimSuffix(versions, ")")
		if strings.TrimSpace(versions) == "" {
			return false
		}
	}
	return true
}

func (a *BaseAdapter) checkGem(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	pkg := resolvedPkg(tool, mc)
	res := a.runConfiguredBinary(ctx, rn, "list", "--local", "--exact", pkg, "--all")
	if res.Err != nil || res.ExitCode != 0 {
		return false
	}
	versions, found := gemVersionsFromList(string(res.Stdout), pkg)
	if !found || len(versions) == 0 {
		return false
	}
	want, _ := mc.Config["version"].(string)
	if want == "" {
		return true
	}
	for _, got := range versions {
		if got == want {
			return true
		}
	}
	return false
}

func buildComposerCmd(cmd []string, tool *config.Tool, mc *config.MethodCandidate) []string {
	if len(cmd) < 3 || cmd[0] != "composer" || cmd[1] != "global" {
		return cmd
	}
	pkg := resolvedPkg(tool, mc)
	version, _ := mc.Config["version"].(string)
	switch cmd[2] {
	case "require":
		if version != "" {
			pkg += ":" + version
		}
		return []string{"composer", "global", "require", "--no-interaction", pkg}
	case "remove":
		return []string{"composer", "global", "remove", "--no-interaction", pkg}
	case "show":
		return []string{"composer", "global", "show", "--locked", pkg}
	}
	return cmd
}

func composerVersionFromShow(output string) (string, bool) {
	for _, line := range strings.Split(output, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) != "versions" {
			continue
		}
		for _, field := range strings.Fields(value) {
			if field == "*" {
				continue
			}
			if field != "" {
				return strings.TrimPrefix(field, "v"), true
			}
		}
	}
	return "", false
}

func composerReportsMissingPackage(output, pkg string) bool {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Package \"") || !strings.HasSuffix(line, "\" not found.") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(line, "Package \""), "\" not found.")
		if name == pkg {
			return true
		}
	}
	return false
}

func (a *BaseAdapter) composerInstalledVersion(ctx context.Context, rn run.Runner, pkg string) (string, error) {
	res := a.runConfiguredBinary(ctx, rn, "global", "show", "--locked", pkg)
	if err := run.CheckResultCompleteOutput(res, "composer: show installed version"); err != nil {
		output := string(res.Stdout) + "\n" + string(res.Stderr)
		if res.Err == nil && res.WaitErr == nil && res.ExitCode != 0 && composerReportsMissingPackage(output, pkg) {
			return "", absentInstalledPackage("composer", pkg)
		}
		return "", err
	}
	version, ok := composerVersionFromShow(string(res.Stdout))
	if !ok {
		return "", fmt.Errorf("composer: invalid show output for package %q", pkg)
	}
	return version, nil
}

func (a *BaseAdapter) checkComposer(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	version, err := a.composerInstalledVersion(ctx, rn, resolvedPkg(tool, mc))
	if err != nil {
		return false
	}
	want, _ := mc.Config["version"].(string)
	want = strings.TrimPrefix(want, "v")
	return want == "" || version == want
}

func buildBunCmd(cmd []string, tool *config.Tool, mc *config.MethodCandidate) []string {
	if len(cmd) < 2 || cmd[0] != "bun" {
		return cmd
	}
	pkg := resolvedPkg(tool, mc)
	version, _ := mc.Config["version"].(string)
	registry, _ := mc.Config["registry"].(string)
	switch cmd[1] {
	case "add":
		out := []string{"bun", "add", "-g"}
		if registry != "" {
			out = append(out, "--registry", registry)
		}
		if version != "" {
			pkg += "@" + version
		}
		return append(out, pkg)
	case "remove":
		return []string{"bun", "remove", "-g", registryInventoryName(pkg)}
	}
	return cmd
}

func (a *BaseAdapter) bunInstalledVersion(ctx context.Context, rn run.Runner, pkg string) (string, error) {
	res := a.runConfiguredBinary(ctx, rn, "pm", "ls", "-g")
	if err := run.CheckResultCompleteOutput(res, "bun: list installed version"); err != nil {
		return "", err
	}
	version, found, valid := bunGlobalList(string(res.Stdout), pkg)
	if !valid {
		return "", nil
	}
	if !found {
		return "", absentInstalledPackage("bun", pkg)
	}
	if bunLocalSourceVersion(version) {
		return "", nil
	}
	return version, nil
}

func bunLocalSourceVersion(version string) bool {
	return strings.HasPrefix(version, "./") || strings.HasPrefix(version, "../") ||
		strings.HasPrefix(version, ".\\") || strings.HasPrefix(version, "..\\") ||
		strings.HasPrefix(version, "/") || strings.HasPrefix(version, "\\\\") ||
		strings.HasPrefix(version, "file:")
}

func bunGlobalList(output, pkg string) (version string, found, valid bool) {
	pkg = registryInventoryName(pkg)
	output = strings.TrimSpace(output)
	if output == "" {
		return "", false, false
	}
	first, remaining, hasNewline := strings.Cut(output, "\n")
	count, hasHeader := bunGlobalListHeader(strings.TrimSpace(first))
	if !hasHeader {
		remaining = output
		count = -1
	} else if !hasNewline {
		remaining = ""
	}

	entries := 0
	for remaining != "" {
		line, rest, more := strings.Cut(remaining, "\n")
		remaining = rest
		if !more {
			remaining = ""
		}
		line = strings.TrimSpace(line)
		var row string
		switch {
		case strings.HasPrefix(line, "├──"):
			row = strings.TrimSpace(strings.TrimPrefix(line, "├──"))
		case strings.HasPrefix(line, "└──"):
			row = strings.TrimSpace(strings.TrimPrefix(line, "└──"))
		default:
			return "", false, false
		}
		var separator int
		if strings.HasPrefix(row, "@") {
			slash := strings.IndexByte(row, '/')
			if slash <= 1 || slash == len(row)-1 {
				return "", false, false
			}
			relative := strings.IndexByte(row[slash+1:], '@')
			if relative < 1 {
				return "", false, false
			}
			separator = slash + 1 + relative
		} else {
			separator = strings.IndexByte(row, '@')
			if separator <= 0 {
				return "", false, false
			}
		}
		if separator == len(row)-1 {
			return "", false, false
		}
		entries++
		if row[:separator] == pkg {
			found = true
			version = row[separator+1:]
		}
	}
	if count >= 0 && entries != count {
		return "", false, false
	}
	if !hasHeader && entries == 0 {
		return "", false, false
	}
	return version, found, true
}

func bunGlobalListHeader(line string) (int, bool) {
	if !strings.HasSuffix(line, " installed)") {
		return 0, false
	}
	path, count, ok := strings.Cut(line, " (")
	if !ok {
		return 0, false
	}
	var root string
	switch {
	case strings.HasSuffix(path, " node_modules"):
		root = strings.TrimSuffix(path, " node_modules")
	case strings.HasSuffix(path, "/node_modules"):
		root = strings.TrimSuffix(path, "/node_modules")
	case strings.HasSuffix(path, "\\node_modules"):
		root = strings.TrimSuffix(path, "\\node_modules")
	default:
		return 0, false
	}
	if !bunAbsolutePath(root) {
		return 0, false
	}
	parsed, err := strconv.Atoi(strings.TrimSuffix(count, " installed)"))
	return parsed, err == nil && parsed >= 0
}

func bunAbsolutePath(path string) bool {
	if strings.HasPrefix(path, "/") || strings.HasPrefix(path, "\\") {
		return true
	}
	return len(path) >= 3 && path[1] == ':' && (path[2] == '\\' || path[2] == '/')
}

func (a *BaseAdapter) checkBun(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	version, err := a.bunInstalledVersion(ctx, rn, resolvedPkg(tool, mc))
	if err != nil || version == "" {
		return false
	}
	want, _ := mc.Config["version"].(string)
	return want == "" || version == want
}

type pnpmListOutput struct {
	Dependencies map[string]*pnpmListEntry `json:"dependencies"`
}

type pnpmListEntry struct {
	Version string `json:"version"`
}

func buildPNPMCmd(cmd []string, tool *config.Tool, mc *config.MethodCandidate) []string {
	if len(cmd) < 2 || cmd[0] != "pnpm" {
		return cmd
	}
	pkg := resolvedPkg(tool, mc)
	if version, _ := mc.Config["version"].(string); version != "" {
		pkg += "@" + version
	}
	switch cmd[1] {
	case "add":
		return []string{"pnpm", "add", "-g", pkg}
	case "remove":
		return []string{"pnpm", "remove", "-g", registryInventoryName(resolvedPkg(tool, mc))}
	}
	return cmd
}

func (a *BaseAdapter) pnpmInstalledVersion(ctx context.Context, rn run.Runner, pkg string) (string, error) {
	pkg = registryInventoryName(pkg)
	res := a.runConfiguredBinary(ctx, rn, "list", "-g", "--depth=0", "--json")
	if err := run.CheckResultCompleteOutput(res, "pnpm: list installed version"); err != nil {
		return "", err
	}
	var roots []*pnpmListOutput
	if err := json.Unmarshal(res.Stdout, &roots); err != nil || roots == nil {
		return "", fmt.Errorf("pnpm: invalid list output")
	}
	found := false
	version := ""
	for _, root := range roots {
		if root == nil || root.Dependencies == nil {
			return "", fmt.Errorf("pnpm: invalid list output")
		}
		for name, dependency := range root.Dependencies {
			if dependency == nil {
				return "", fmt.Errorf("pnpm: invalid list output")
			}
			if name == pkg {
				found = true
				if dependency.Version != "" {
					version = dependency.Version
				}
			}
		}
	}
	if !found {
		return "", absentInstalledPackage("pnpm", pkg)
	}
	return version, nil
}

func (a *BaseAdapter) checkPNPM(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	version, err := a.pnpmInstalledVersion(ctx, rn, resolvedPkg(tool, mc))
	if err != nil {
		return false
	}
	want, _ := mc.Config["version"].(string)
	return want == "" || version == want
}

func buildYarnCmd(cmd []string, tool *config.Tool, mc *config.MethodCandidate) []string {
	if len(cmd) < 3 || cmd[0] != "yarn" || cmd[1] != "global" {
		return cmd
	}
	pkg := resolvedPkg(tool, mc)
	switch cmd[2] {
	case "add":
		if version, _ := mc.Config["version"].(string); version != "" {
			pkg += "@" + version
		}
		return []string{"yarn", "global", "add", pkg}
	case "remove":
		return []string{"yarn", "global", "remove", registryInventoryName(pkg)}
	}
	return cmd
}

func (a *BaseAdapter) yarnInstalledVersion(ctx context.Context, rn run.Runner, pkg string) (string, error) {
	res := a.runConfiguredBinary(ctx, rn, "global", "list", "--depth=0")
	if err := run.CheckResultCompleteOutput(res, "yarn: list installed version"); err != nil {
		return "", err
	}
	version, found, valid := yarnGlobalList(string(res.Stdout), pkg)
	if !valid {
		return "", nil
	}
	if !found {
		return "", absentInstalledPackage("yarn", pkg)
	}
	return version, nil
}

func yarnGlobalList(output, pkg string) (version string, found, valid bool) {
	pkg = registryInventoryName(pkg)
	output = strings.TrimSpace(output)
	if output == "" {
		return "", false, false
	}
	header, remaining, hasNewline := strings.Cut(output, "\n")
	headerVersion := strings.TrimPrefix(strings.TrimSpace(header), "yarn global v")
	if !hasNewline || headerVersion == strings.TrimSpace(header) || headerVersion == "" || strings.ContainsAny(headerVersion, " \t") {
		return "", false, false
	}

	hasPackage := false
	for remaining != "" {
		line, rest, hasNewline := strings.Cut(remaining, "\n")
		remaining = rest
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Done in ") {
			if remaining != "" || !yarnListFooter(line) {
				return "", false, false
			}
			return version, found, true
		}
		if strings.HasPrefix(line, "info ") {
			name, entryVersion, ok := yarnListEntry(line)
			if !ok {
				return "", false, false
			}
			hasPackage = true
			if name == pkg {
				found = true
				version = entryVersion
			}
		} else if !strings.HasPrefix(line, "- ") || strings.TrimSpace(strings.TrimPrefix(line, "- ")) == "" || !hasPackage {
			return "", false, false
		}
		if !hasNewline {
			return "", false, false
		}
	}
	return "", false, false
}

func yarnListFooter(line string) bool {
	if !strings.HasPrefix(line, "Done in ") || !strings.HasSuffix(line, "s.") {
		return false
	}
	duration := strings.TrimSuffix(strings.TrimPrefix(line, "Done in "), "s.")
	seconds, err := strconv.ParseFloat(duration, 64)
	return err == nil && seconds >= 0
}

func yarnListEntry(line string) (name, version string, ok bool) {
	const prefix = "info \""
	if !strings.HasPrefix(line, prefix) {
		return "", "", false
	}
	quoted := strings.TrimPrefix(line, prefix)
	end := strings.IndexByte(quoted, '"')
	if end < 0 || quoted[end+1:] != " has binaries:" {
		return "", "", false
	}
	nameVersion := quoted[:end]
	var separator int
	if strings.HasPrefix(nameVersion, "@") {
		slash := strings.IndexByte(nameVersion, '/')
		if slash <= 1 || slash == len(nameVersion)-1 {
			return "", "", false
		}
		relative := strings.IndexByte(nameVersion[slash+1:], '@')
		if relative < 1 {
			return "", "", false
		}
		separator = slash + 1 + relative
	} else {
		separator = strings.IndexByte(nameVersion, '@')
		if separator <= 0 {
			return "", "", false
		}
	}
	return nameVersion[:separator], nameVersion[separator+1:], true
}

func (a *BaseAdapter) checkYarn(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	version, err := a.yarnInstalledVersion(ctx, rn, resolvedPkg(tool, mc))
	if err != nil {
		return false
	}
	want, _ := mc.Config["version"].(string)
	return want == "" || version == want
}

type npmListOutput struct {
	Name         string `json:"name"`
	Dependencies map[string]*struct {
		Version string `json:"version"`
	} `json:"dependencies"`
	Problems []string `json:"problems"`
}

func (a *BaseAdapter) npmInstalledVersion(ctx context.Context, rn run.Runner, pkg string) (string, error) {
	pkg = registryInventoryName(pkg)
	// Query the complete global inventory instead of filtering by package: a
	// filtered query for a missing package exits nonzero with a bare
	// `{"name": ...}` document that proves nothing, while a successful full
	// listing proves absence when it omits the package.
	res := a.runConfiguredBinary(ctx, rn, "ls", "-g", "--depth=0", "--json")
	parsed, err := parseNPMList(res)
	if err != nil {
		return "", err
	}
	entry, found := parsed.Dependencies[pkg]
	if found {
		if res.ExitCode != 0 {
			return "", run.CheckResult(res, "npm: list installed version")
		}
		return entry.Version, nil
	}
	if parsed.reportsMissing(pkg) {
		return "", absentInstalledPackage("npm", pkg)
	}
	if res.ExitCode != 0 {
		return "", run.CheckResult(res, "npm: list installed version")
	}
	return "", absentInstalledPackage("npm", pkg)
}

func parseNPMList(res run.Result) (npmListOutput, error) {
	// npm can return a structured missing-package diagnostic on nonzero exit,
	// but an incomplete capture cannot be trusted even in that case.
	if res.Err != nil || res.WaitErr != nil {
		return npmListOutput{}, run.CheckResultCompleteOutput(res, "npm: list installed version")
	}
	var parsed npmListOutput
	if err := json.Unmarshal(res.Stdout, &parsed); err != nil || (parsed.Dependencies == nil && parsed.Problems == nil && parsed.Name == "") {
		return npmListOutput{}, fmt.Errorf("npm: invalid list output")
	}
	for _, entry := range parsed.Dependencies {
		if entry == nil {
			return npmListOutput{}, fmt.Errorf("npm: invalid list output")
		}
	}
	return parsed, nil
}

func (parsed npmListOutput) reportsMissing(pkg string) bool {
	for _, problem := range parsed.Problems {
		const prefix = "missing: "
		if !strings.HasPrefix(problem, prefix+pkg+"@") {
			continue
		}
		diagnostic := strings.TrimPrefix(problem, prefix+pkg+"@")
		const separator = ", required by "
		if requiredBy := strings.Index(diagnostic, separator); requiredBy > 0 && strings.TrimSpace(diagnostic[:requiredBy]) != "" && strings.TrimSpace(diagnostic[requiredBy+len(separator):]) != "" {
			return true
		}
	}
	return false
}

func (a *BaseAdapter) checkNPM(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) bool {
	pkg := resolvedPkg(tool, mc)
	version, err := a.npmInstalledVersion(ctx, rn, pkg)
	if err != nil {
		return false
	}
	want, _ := mc.Config["version"].(string)
	return want == "" || version == want
}

func registryInventoryName(pkg string) string {
	if alias, _, ok := strings.Cut(pkg, "@npm:"); ok {
		return alias
	}
	return pkg
}

func resolvedPkg(tool *config.Tool, mc *config.MethodCandidate) string {
	if pkg, ok := mc.Config["pkg"].(string); ok && pkg != "" {
		return pkg
	}
	return tool.Name
}

func checkExactLine(output, pkg string) bool {
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == pkg {
			return true
		}
	}
	return false
}

func checkFirstField(output, pkg string) bool {
	return checkField(output, pkg, 0, false)
}

func checkLastFieldVersion(output, pkg string) bool {
	return checkField(output, pkg, -1, true)
}

func checkSecondFieldVersion(output, pkg string) bool {
	return checkField(output, pkg, 1, true)
}

func checkField(output, pkg string, index int, versioned bool) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		fieldIndex := index
		if fieldIndex < 0 {
			fieldIndex = len(fields) + fieldIndex
		}
		if fieldIndex < 0 || fieldIndex >= len(fields) {
			continue
		}
		field := strings.Trim(fields[fieldIndex], `"`)
		if (!versioned && field == pkg) || (versioned && strings.HasPrefix(field, pkg+"@")) {
			return true
		}
	}
	return false
}

func checkCargoPackage(output, pkg string) bool {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == pkg && strings.HasPrefix(fields[1], "v") {
			return true
		}
	}
	return false
}

// Compile-time interface checks.
// CheckAvailable assumes availability: these managers have no cheap local
// index to probe, so an unknown package surfaces at install time.
func (a *BaseAdapter) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}

// CheckHostCompatibility imposes no host constraints beyond adapter
// availability.
func (a *BaseAdapter) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

var _ exec.Versioner = (*BaseAdapter)(nil)
var _ exec.AdapterV2 = (*BaseAdapter)(nil)
