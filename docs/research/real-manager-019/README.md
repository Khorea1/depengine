# 019: real npm postinstall failure and fallback boundary

This fixture executes the **real npm 10.x CLI** and real depengine binary on
Linux. It serves a locally packed package through a registry bound to
`127.0.0.1`. Its controlled `postinstall` script writes a marker **outside**
`npm_config_prefix` and exits 42. This demonstrates an external effect that
npm's own rollback cannot erase. It does not install from the public registry.

## Reproduce

Requires Linux, Python 3, Node/npm, pipx, and Go 1.27.1+ with the project's Go
modules available locally. Run from the repository root:

```sh
go build -o /tmp/depengine-019 .
python3 -B docs/research/real-manager-019/probe.py \
  /tmp/depengine-019 /tmp/depengine-real-019-run
```

The output directory **must not exist**. The script creates isolated HOME,
XDG config/state/cache, `npm_config_prefix`, npm cache, pipx home/bin, and
temporary directories. It also shadows `apt-get`, `apt`, `dpkg`, and `sudo`
with fail-closed guards. The pipx wrapper delegates read-only queries to the
actual pipx binary but refuses `install`, `inject` and `uninstall` should a
regression attempt them. These guards cover normal PATH-based execution, not
hard-coded absolute host paths. Review the script before use on another host.

Artifacts under the run directory:

- `observed.json`: normalized acceptance results without absolute local paths.
- `commands.json`: full local npm/depengine commands and terminal output.
- `postinstall-side-effect.txt`: **proof that npm executed the failing script**.
- `pipx-calls.log`: actual read-only pipx commands; no install expected.
- `blocked-commands.log`: present only if a guarded command was attempted.

The committed [`observed.json`](observed.json) records one Debian 13 run;
values in log files, loopback ports and timestamped npm caches vary. The
probe must report all ten checks passing. It also verifies via `why` that
pipx **would install** before invoking the failing npm method; otherwise a
missing/ineligible fallback would give a misleading pass.

## What it does not establish

npm can remove its own partially unpacked package while leaving arbitrary
side effects from its install scripts. Thus this probe demonstrates an actual
*partial external effect*, **not** a surviving duplicate package. It does
not test Cargo, real APT/dpkg mutations, pipx installation, Arch, Termux,
Windows, crash recovery or multi-process concurrency. The user must inspect
such outcomes manually before retrying.
