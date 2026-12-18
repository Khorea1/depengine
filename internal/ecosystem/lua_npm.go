package ecosystem

import (
	"context"
	"errors"
	"fmt"

	"github.com/Khorea1/depengine/internal/config"
	"github.com/Khorea1/depengine/internal/exec"
	"github.com/Khorea1/depengine/internal/luaadapter"
	"github.com/Khorea1/depengine/internal/plan"
	"github.com/Khorea1/depengine/internal/platform"
	"github.com/Khorea1/depengine/internal/run"
)

// luaNPM replaces the npm implementation under the existing method contract.
// No BaseAdapter is registered for npm while this adapter is selected.
type luaNPM struct {
	program *luaadapter.Program
}

var _ exec.AdapterV2 = (*luaNPM)(nil)
var _ exec.Versioner = (*luaNPM)(nil)

func LoadLuaNPM(path, digest string) (exec.AdapterV2, error) {
	p, err := luaadapter.Load(path, digest, "npm")
	if err != nil {
		return nil, fmt.Errorf("npm: %w", err)
	}
	return &luaNPM{program: p}, nil
}

func (*luaNPM) Kind() string    { return "npm" }
func (*luaNPM) CanRemove() bool { return true }
func (*luaNPM) Available(ctx context.Context, rn run.Runner) bool {
	return run.LookPath(ctx, rn, "npm")
}
func (*luaNPM) CheckAvailable(context.Context, run.Runner, *config.Tool, *config.MethodCandidate) bool {
	return true
}
func (*luaNPM) CheckHostCompatibility(*config.Tool, *config.MethodCandidate, *plan.ResolvedInstallPlan, *platform.Facts, string) error {
	return nil
}

func (a *luaNPM) ResolvePlan(_ context.Context, _ run.Runner, tool *config.Tool, mc *config.MethodCandidate, intent *plan.ResolvedInstallPlan) (*plan.ResolvedInstallPlan, error) {
	if err := validatePackageIntent(a.Kind(), tool, mc, intent); err != nil {
		return nil, err
	}
	version, err := a.program.Text(map[string]any{
		"phase": "resolve", "version": intent.Identity.Version, "locked": mc.LockedVersion,
	}, "version")
	if err != nil {
		return nil, err
	}
	if (mc.LockedVersion != "" && version != mc.LockedVersion) || (mc.LockedVersion == "" && version != intent.Identity.Version) {
		return nil, errors.New("npm: Lua proposal changed the authorized version")
	}
	resolved := intent.Clone()
	resolved.Identity.Version = version
	return &resolved, nil
}

func (a *luaNPM) Observe(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (plan.Observation, error) {
	if tool == nil || mc == nil {
		return plan.Observation{}, errors.New("npm: tool and method are required")
	}
	pkg := resolvedPkg(tool, mc)
	if pkg == "" {
		return plan.Observation{Presence: plan.PresenceAbsent}, nil
	}
	version, err := a.InstalledVersion(ctx, rn, tool, mc)
	return versionObservation("npm", pkg, mc, version, err)
}

func (a *luaNPM) InstalledVersion(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) (string, error) {
	pkg := registryInventoryName(resolvedPkg(tool, mc))
	cmd, err := a.program.Command(map[string]any{"phase": "probe"}, []string{"npm", "ls", "-g", "--depth=0", "--json"})
	if err != nil {
		return "", err
	}
	res := rn.Run(ctx, cmd[0], cmd[1:]...)
	list, err := parseNPMList(res)
	if err != nil {
		return "", err
	}

	// Expose only the target's evidence, never stderr or unrelated packages.
	entry, found := list.Dependencies[pkg]
	var version string
	if found {
		version = entry.Version
	}
	missing := !found && list.reportsMissing(pkg)
	success := res.ExitCode == 0
	presence, err := a.program.Text(map[string]any{
		"phase": "observe", "found": found, "version": version, "missing": missing, "success": success,
	}, "presence")
	if err != nil {
		return "", err
	}

	// A proposal cannot invent evidence or turn a failed lookup into absence.
	switch {
	case presence == "absent" && !found && (success || missing):
		return "", absentInstalledPackage("npm", pkg)
	case presence == "present" && success && found && version != "":
		return version, nil
	case presence == "unknown" && success && found && version == "":
		return "", nil
	case presence == "broken" && !success:
		return "", run.CheckResult(res, "npm: list installed version")
	}
	return "", errors.New("npm: Lua observation contradicts inventory")
}

func (a *luaNPM) InstallResolved(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate, resolved *plan.ResolvedInstallPlan) error {
	if err := validatePackageInstall(a.Kind(), rn, resolved); err != nil {
		return err
	}
	if !a.Available(ctx, rn) {
		return errors.New("npm: binary \"npm\" not available on PATH")
	}
	effective, err := resolvedMethodCandidate(mc, resolved)
	if err != nil {
		return fmt.Errorf("npm: resolved method: %w", err)
	}
	if tool == nil {
		tool = &config.Tool{Name: resolved.Tool.Name}
	}
	return a.mutate(ctx, rn, "install", Configs["npm"].InstallTmpl, tool, effective)
}

func (a *luaNPM) Remove(ctx context.Context, rn run.Runner, tool *config.Tool, mc *config.MethodCandidate) error {
	return a.mutate(ctx, rn, "remove", Configs["npm"].RemoveTmpl, tool, mc)
}

func (a *luaNPM) mutate(ctx context.Context, rn run.Runner, phase string, tmpl []string, tool *config.Tool, mc *config.MethodCandidate) error {
	pkg := resolvedPkg(tool, mc)
	in := map[string]any{"phase": phase, "inventory": registryInventoryName(pkg)}
	if phase == "install" {
		version, _ := mc.Config["version"].(string)
		registry, _ := mc.Config["registry"].(string)
		in["pkg"], in["version"], in["registry"] = pkg, version, registry
	}
	// Reuse the existing command policy as a ceiling, including the exact
	// package authorized to run lifecycle scripts. Execute only Lua's argv.
	grant := buildNPMCmd(tmpl, tool, mc)
	cmd, err := a.program.Command(in, grant)
	if err != nil {
		return err
	}
	return run.CheckResult(rn.Run(ctx, cmd[0], cmd[1:]...), "npm: "+phase)
}
