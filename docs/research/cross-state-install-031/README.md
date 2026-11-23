# 031 — Cross-state install refusal with real npm and two versions

Verifies that depengine refuses to replace a package another independent state
root owns at a different concrete version. Real npm, loopback registry, two
hand-built versions, disposable prefix. No public network, no host manager.

## Run

```sh
go build -o /tmp/depengine-031 .
python3 -B docs/research/cross-state-install-031/probe.py \
  --binary /tmp/depengine-031 \
  --out /tmp/depengine-031-run
```

The output directory **must not exist**. `HOME`, `XDG_CONFIG_HOME`, both
`XDG_STATE_HOME` roots, `TMPDIR`, the npm prefix/cache and package-manager
shims are private to the run.

## Checks (23/23)

1. Root B installs `depengine-cross-state-031@1.2.3` and owns it.
2. A `install --dry-run` pinned to `2.0.0` exits 1; npm stays at 1.2.3.
3. A real install pinned to `2.0.0` also exits 1, npm stays at 1.2.3, and A
   records nothing.
4. A pinned to `1.2.3` is accepted as an external observation of the same
   package (`observed_only`), with npm unchanged.
5. B's removal is refused while A still tracks the package; the package and B's
   record survive.
6. After A's explicit `forget`, B's removal succeeds and the package is gone.
7. No shadowed system package manager is invoked.

## Scope and limits

The guard compares declared `kind`, `package` and concrete versions. Unknown or
equal versions stay compatible, so shared use is allowed and only replacement is
blocked. Cross-kind overlap remains `unknown`. The coordination registry lives
in the per-user configuration directory, so it survives a reboot; roots with a
different `XDG_CONFIG_HOME`, other OS users or external package-manager
actions remain invisible. That is a documented blind spot, never a proof of
disjointness. The probe does not exercise
authenticated registries, native managers or concurrent depengine processes.
