# Gate D: measured maintenance surface against metapac 0.10.3

Status: **investigation, not a new architecture decision**

Date: 2026-11-27

Baselines: depengine `698ffab` (2026-11-27), metapac `a2261bc` / v0.10.3
(2026-11-15, the same version used by research 033 and 042).

## Why this measurement

The [viability review](2026-11-22-product-viability-review.md) left Gate D
unmeasured: it asks whether depengine has **lower total ongoing maintenance**
for the specific workflow than composing existing tools. Gates A–C have
real-host evidence (033, 035, 042); D does not. Without a measurement the
freeze cannot be reviewed on evidence.

This note does not claim a time-and-motion study. It records the static size,
the manager-facing surface and the recent change volume of both projects, then
walks the three scenarios Gate D names. All counts are reproducible with the
commands below.

## Measurements

### Repository size at the baseline

| Metric | depengine | metapac 0.10.3 | Ratio |
| --- | ---: | ---: | ---: |
| Production source files | 309 Go | 35 Rust | 8.8x |
| Production source lines | 72,048 | 5,801 | 12.4x |
| Test files | 453 | 1 | 453x |
| Test lines | 102,163 | 47 | ~2,170x |
| Manager backends | `internal/native` + `internal/ecosystem`: 7,025 lines | `src/backends`: 4,470 lines, 20 backends | 1.6x lines, more managers |

The backend comparison is the fairest one: metapac's 4,470 backend lines cover
20 managers; depengine spends 7,025 lines on native/ecosystem manager knowledge
and supports a larger set (apt, dnf, pacman, apk, zypper, xbps, brew, port,
choco, scoop, winget, npm, pnpm, Yarn, Bun, Cargo, pipx, snap, flatpak, mas,
nix, go, asdf/mise, rustup, sdkman, conda, AUR, pacstall, SteamCMD, and more).
Per manager, the two are close. The 12x production and ~30x total difference
comes from the layer metapac does not have: durable state, locks, provenance,
planning and recovery.

### Change volume in the same window (2026-07-09 → 2026-11-27)

| Metric | depengine | metapac |
| --- | ---: | ---: |
| Commits | 957 | 16 |
| Commits touching manager backends | 84 | 6 |
| Backend production-line churn (tests excluded) | +7,974 / −920 | +119 / −36 |

Caveat: depengine's window is its entire initial construction; metapac is a
mature project at steady state. The comparison therefore bounds depengine's
**current** cost, not its future steady-state cost. It does not show that
metapac would absorb depengine's safety layer for 4,470 lines; it shows that
the composition depengine is measured against changes far less.

### Workflow configuration, same one-tool, two-host case

The existing [012 fixtures](viability-012/examples) express "Cargo on Arch,
native elsewhere" as:

- depengine: 14 lines in one schema.
- metapac: 19 lines across one config plus two host group files, and it cannot
  express ordered fallback; the host selects one backend set.

Counter-evidence to a blanket "depengine costs more configuration": for a
multi-host ordered preference, depengine's single schema is the leaner form.
The config cost grows by roughly six lines per tool for depengine; metapac's
group files grow by about one line per tool per host, plus fixed backend
configuration. Neither form dominates for every tool/host count.

## The three Gate D scenarios

| Scenario | depengine touch points | metapac 0.10.3 | Reading |
| --- | --- | --- | --- |
| Publisher renames an asset or changes its version source | The recipe's `asset`/`url`/`release` fields (47 recipes in-tree), then `update` to refresh the lock; no user-schema edit when the recipe is catalog-supplied. | No first-class arbitrary GitHub asset backend. The equivalent is delegated to mise's `aqua`/`github` backend, where the upstream Aqua registry absorbs the rename. | depengine owns a mapping metapac does not; delegation is cheaper where the registry covers the tool. |
| Manager changes output format | The manager parser and its tests (`dpkg_observe.go`, `rpm_observe.go`, ecosystem inventories), plus any fixtures that encode the old format. | The backend module that parses the same output (e.g. `src/backends/apt.rs`), plus a very small test suite. | Comparable per manager; depengine carries more parsers because it covers more managers, and far more tests. |
| New tool exists only as an Aqua recipe | `asdf` method with `backend = "aqua"` through mise, or `catalog new --from aqua`; one declaration plus a generated recipe. | mise backend with the Aqua registry; one group entry. | Delegation is equivalent in configuration. depengine adds recipe generation, which is optional for this path. |

## Verdict

**Gate D is not met on this evidence.** The gate requires lower *total* ongoing
maintenance. depengine maintains 12.4x the production lines, ~2,170x the test
lines and ~1.6x the per-manager backend lines, and its recent production
adapter churn is roughly 67x the mature alternative's added lines in the same
window.
Per-manager parser cost is close, and multi-host intent can be leaner in
depengine's schema, but those do not offset the layer the project carries for
state, locks, provenance and recovery — the layer that produced the Gate C
advantage.

This is not a claim that the safety layer is worthless. Research 042 shows a
real behavior metapac 0.10.3 does not provide: an unresolved dpkg state is
recorded and retried safely, while metapac reports success and its `clean`
removes unrelated packages. The comparison says that **the current independent
scope pays for that behavior with a maintenance surface the gate does not
accept**, not that the behavior is imaginary.

Consequences, recorded rather than implemented:

1. The feature freeze and the ADR-010 gate stay. Nothing here authorizes new
   features or a rewrite.
2. The **continue, narrowly** branch requires a smaller support matrix and a
   maintenance budget, neither of which exists yet. Choosing it is a scope
   decision, not a refactor.
3. The **reduce/recompose** branch is now the better-supported continuation:
   keep the partial-failure/ownership policy as a thin layer over existing
   managers and delegate installation, rather than maintaining a full universal
   engine.
4. **Archive as an independent product** remains valid if the safety layer
   cannot be narrowed. Gate C is the only demonstrated advantage, and it is
   currently attached to the entire surface.

## Limits

- LOC and commit churn are proxies, not maintenance time. Review effort,
  debugging and release engineering are unmeasured.
- metapac is mature and small; depengine is four months into initial
  construction. The window comparison is not a steady-state forecast.
- The manager counts are not identical; depengine covers more managers and more
  methods per manager.
- No user workflow was timed end to end, and no third alternative (mpm, onepkg,
  Pk) was measured in this note.
- Test volume reflects the project's safety claims and is itself a maintenance
  cost; it is not evidence of unnecessary tests.

## Reproducing the counts

```sh
# depengine, from the repository root
find . -name '*.go' ! -name '*_test.go' -not -path './vendor/*' | wc -l
find . -name '*.go' ! -name '*_test.go' -not -path './vendor/*' -print0 | xargs -0 cat | wc -l
find . -name '*_test.go' -not -path './vendor/*' -print0 | xargs -0 cat | wc -l
find internal/native internal/ecosystem -name '*.go' ! -name '*_test.go' -print0 | xargs -0 cat | wc -l
git log --since=2026-07-09 --until=2026-11-27 --oneline | wc -l
git log --since=2026-07-09 --until=2026-11-27 --numstat -- internal/ecosystem internal/native \
  ':(exclude)**/*_test.go' | awk 'NF==3 {a+=$1; d+=$2} END {print a, d}'

# metapac 0.10.3, from a checkout of a2261bc
find src -name '*.rs' -print0 | xargs -0 cat | wc -l
find src/backends -name '*.rs' -print0 | xargs -0 cat | wc -l
wc -l tests/cli_tests.rs
git log --since=2026-07-09 --until=2026-11-27 --oneline | wc -l
git log --since=2026-07-09 --until=2026-11-27 --numstat -- src/backends |
  awk 'NF==3 {a+=$1; d+=$2} END {print a, d}'
```
