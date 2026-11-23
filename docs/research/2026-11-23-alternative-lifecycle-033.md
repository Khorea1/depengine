# Alternative lifecycle comparison 033: depengine vs metapac

Status: **investigation; first real comparative evidence, not a viability verdict**

Date: 2026-11-23

Code baseline: `408035e` (delivery 032), metapac 0.10.3

Evidence: [probe scripts and raw transcripts](alternative-lifecycle-033/README.md)

Scope: one Linux container host, two real managers (npm, pipx), one logical
tool name. No host mutation outside the containers.

## Why this exists

The [viability review](2026-11-22-product-viability-review.md) froze feature
development because the product's mechanism is clear but its independent
necessity is not. Its Gate A (host-specific intent), Gate B (lifecycle without
remembering the manager) and Gate C (safe preference change and fallback) all
required **real comparisons**, and the review explicitly recorded that no
alternative had been installed or run. This probe runs the closest documented
cross-manager alternative, metapac, against depengine on the same scenarios.

## Method

`alternative-lifecycle-033/Dockerfile` builds one image with Debian node 18 /
npm 9, apt `pipx` (Python 3.11) and metapac 0.10.3 compiled from crates.io.
`probe.py` builds depengine from the working tree with `CGO_ENABLED=0`, then
runs each scenario in a fresh `docker run --rm` container. Packages are real:
npm `cowsay` 1.6.0 and PyPI `cowsay` 6.1, both small and side-effect free, with
the same command name. Full transcripts and exit codes are in
`alternative-lifecycle-033/observed.json`.

## Observations

| # | Scenario | depengine | metapac |
|---|---|---|---|
| 1 | One tool declared for two managers | — | Installs both copies; `cowsay` resolves to npm 1.6.0 while the pipx 6.1 copy is shadowed. After dropping the npm declaration, `clean` removes the npm copy; the pipx copy still exists at `~/.local/bin/cowsay` but `PATH` no longer resolves it. |
| 2 | Package installed outside the tool, then absent from the declaration | — | `metapac clean --no-confirm` removes the externally installed npm package. |
| 3 | Same pre-existing package, depengine | `install` reports `already installed` / `observed`, records no ownership; `remove` exits 1 with "depengine did not install it"; the package remains. | — |
| 4 | Same tool, preference changed from npm to pipx | Refuses as an implicit cross-method migration; no pipx copy installed; npm copy preserved. | — |
| 5 | One unchanged schema preferring pipx, host A without pipx and host B with it | Installs npm on A, pipx on B, tracking the actual method per host. | With both backends enabled, installs npm on A, errors on the missing pipx backend, then installs a second pipx copy on B. |
| 6 | Two logical tools, npm and pipx, same package name | Installs both; removing the npm tool removes only its copy. Cross-kind overlap is not detected. | — |

## What this establishes

- **Gate B, narrow form:** with real npm and pipx, depengine distinguishes an
  installation it created from one it merely observed, and refuses to remove
  the latter. metapac's declarative model treats the same package as removable
  once it is not declared.
- **Gate C, narrow form:** a preference change for the same logical tool is a
  refusal, not a second installation, whereas metapac's identity is the
  backend/package declaration, so two declarations produce two copies.
- **Gate A, mechanism only:** one schema selects a different real manager on a
  host where the preferred backend exists or is missing. metapac expresses the
  same policy through per-backend declarations, not per-tool fallback ordering,
  and does not detect the resulting duplicate.
- **Counter-evidence for depengine:** scenario 6 shows depengine also installs
  two physical copies of the same package name when two logical tools use
  different kinds. It removes only its own record's copy, but the duplicate
  command conflict is not detected. This is the documented ADR-010 cross-kind
  `unknown`, not a solved capability, and must not be described as manager
  identity.

## What this does not establish

- No Arch, Termux, Windows or WSL run; the example policies from the review
  (`cargo-binstall` on Termux, compiled on Arch) were not exercised.
- Scenario 5 masks the pipx binary in one container instead of using two
  machines. It demonstrates selection, not synchronization or drift across
  hosts.
- metapac's `clean` is documented, explicit and confirmed; declaring one tool
  in two backend groups is user configuration. The result is a behavioral
  difference under identical input, not an assertion that metapac is unsafe
  when used as designed.
- Gate C's partial-mutation and failure branches (manager mutates then reports
  failure, ambiguous observation) were not run.
- Gate D (maintenance and integration cost) was not measured at all.
- One package, two managers, one container image. No conclusion about the
  broader support matrix follows.

## Decision input

The evidence supports a **narrow continuation**, not unfreezing: depengine has
a reproducible behavioral difference in ownership tracking, duplicate refusal
and per-host method selection, but it does not yet show lower total maintenance
(Gate D) or match alternatives on the multi-host and failure paths. The
viability review's freeze and its remaining gates stay in force.

The next highest-value experiment is Gate C's partial-failure branch with a real
manager, using the existing 019/021 harnesses as the baseline, followed by a
scoped Gate D count of configuration and code needed for one new tool. Until
those run, "safer than metapac" is supported only for the scenarios above.
