# Evidence fixture: manager choice, observation, and version scope

This is a **read-only** experiment, not an installation benchmark. It uses the
current `depengine why`, `status`, and `remove --dry-run` commands with a
separate temporary `HOME`, `XDG_CONFIG_HOME`, and `XDG_STATE_HOME`. It never
calls a package-manager install, upgrade, or removal operation. Probes may
read the host's installed-package database.

Build from the repository root with the pinned Go toolchain, then run:

```sh
go build -o /tmp/depengine-viability .
python3 docs/research/viability-009/observe.py \
  /tmp/depengine-viability /tmp/depengine-viability-evidence
cat /tmp/depengine-viability-evidence/summary.json
```

The script asserts the priority **candidate order**, not that the same manager
exists on every host. Raw CLI stdout/stderr is saved beside `summary.json`.
Expect `remove --dry-run` to exit 1 for the untracked tool in an empty
isolated state, even when `why` sees an externally installed copy.

| Fixture | Distinction tested |
| --- | --- |
| `cargo-first.toml` | Cargo first, native second. |
| `native-first.toml` | Same candidates with inverted preference. |
| `arch-cargo-first.toml` | Cargo candidate only eligible on Arch; host guard is recorded separately from priority. |
| `cargo-version-only.toml` | Cargo's exact version is **method-local**; no version constraint is inherited by native. |

The third fixture **does not simulate Arch**. For other host conditions,
including Termux, see the separate fake-host unit test
`TestCandidateConditionsAcrossRepresentativeHosts`. A real Arch/Termux/Windows
installation and a competitor comparison remain to be performed on suitable
hosts. Do not use this fixture as evidence of those outcomes.
