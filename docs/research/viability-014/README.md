# Viability 014 — reproducible, non-mutating policy check

**Scope:** execute the real depengine CLI on the current host to confirm that changing one tool's candidate order affects the explanation. This is not a substitute for a cross-host or competitor benchmark. The depengine source version is unchanged from 013.

```sh
# From the repository root, using the project-pinned Go toolchain:
go build -o /tmp/depengine-viability-014 .
python3 -B docs/research/viability-014/probe.py /tmp/depengine-viability-014
```

The script uses an ephemeral HOME and XDG state directory and `--no-catalog --no-manifest`. It never installs, updates or removes a package. Output includes per-candidate order and reason codes from `why`, and a list of which competitor executables (if any) are present. For repeatable CI, `--out` writes an observed JSON artifact. The checked-in `observed.json` documents one Debian-host run; other hosts may report different candidate statuses.

The two TOML fixtures differ only in `method_only`. The `cargo` method is restricted to Arch by `when`, so running them on Debian shows a host-condition skip while preserving the requested priority order. The existing unit test `TestCandidateConditionsAcrossRepresentativeHosts` exercises synthetic Linux, Windows, Termux and WSL facts, **not real installations**.

Competitor claims in [decision 014](../2026-11-22-product-direction-014.md) come from official documentation and source discussions. The actual competitor binaries must be run in disposable hosts before any performance or end-to-end adequacy verdict is claimed.
