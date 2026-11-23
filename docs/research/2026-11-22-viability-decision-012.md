# depengine viability decision 012: would we build it today?

> **Subsequent correction (review 013):** The presence of overlapping
> alternatives does not establish that those alternatives adequately replace
> the intended depengine experience. The 012 default-to-composition investment
> hypothesis is **not a verified sufficiency finding**; read the
> [adequacy reassessment](2026-11-22-alternative-adequacy-review-013.md).
> The feature freeze remains in effect; no rewrite or abandonment is approved.

Date: 2026-11-22
Baseline: `da88c2fa` (delivery 011)
Scope: product viability and smallest defensible scope; **no implementation changes**.
Verdict: **do not start or expand a general-purpose manager-of-managers today. Preserve the project under feature freeze; treat a narrow per-tool policy layer as a conditional research option, not an approved roadmap.**

## Decision, not another feature proposal

If starting from zero with current knowledge, **we would first compose existing tools**, not start building the present depengine. This is a recommendation about **investment**, not a claim that existing competitors meet every detail of the user's intent. The current code should be preserved; neither deletion nor a wholesale rewrite follows from this decision.

The owner's target problem is valid: declare one logical tool across devices while *deliberately preserving different installer preferences* (e.g. build from Cargo source on one host, use cargo-binstall on another; prefer Scoop or WinGet per Windows machine) and then manage the installed result without memorizing which installer won. The strongest possible niche is a **per-tool, host-dependent, explainable selection policy** that delegates to external managers, plus source-aware lifecycle tracking. Merely wrapping many managers, supporting platform-specific declarations, offering fallback, or showing an installed inventory **does not distinguish** depengine.

The remaining niche is *not yet empirically superior*. The safety problems in demonstrations 010–011 also prevent recommending the current implementation for unguarded failover or automatic manager migration. Therefore the appropriate decision is **reduce the proposed scope in principle, hold implementation frozen in practice**.

## Evidence hierarchy

1. **Executed with depengine:** `why` on Debian under isolated XDG directories; 009 controlled native observation; 010 seven controlled lifecycle scenarios using a fake Cargo/npm inventory; 011 targeted executor tests and temporary prototype.
2. **Inspected in code/repository:** schema, executor fallback, ownership and lock boundaries; tracked-file maintenance inventory from the delivery 011 commit.
3. **Official competitor documentation:** source-backed examples and advertised CLI behavior. No competitor binary or installer was executed in this run, so **no comparative benchmark, measured performance, or feature-absence claim** is warranted.
4. **Inference:** likely duplication, maintenance burden and potential narrower product value; highlighted as inference below.

### Scenario A — different preferences per host

**User's requirement:** one logical tool, different prioritization by environment and version constraints, without silently dropping constraints.

- **depengine, observed:** one schema can list `cargo` then `native`, with per-method `when` and `why` reasons. In the read-only Debian probe (`viability-012/observed.json`), Cargo is skipped because `distro_family=arch` fails, and native is observed. This proves condition evaluation/order on the current host, **not** successful installation on Arch/Termux or exact-version portability. Delivery 009 also showed that a version pinned on one *method* does not automatically constrain a different method.
- **metapac, documented:** TOML groups, per-host enabled backends and group selection, plus global/per-package `cargo binstall` options. It can express different *assignments* on hosts without depengine; unlike depengine's `method_only`, the cited group examples do **not** establish a list of alternative managers for *one logical tool* that tries the second after the first fails. See `viability-012/examples/` for source-backed illustrative TOML (syntax parse only). Its Termux execution was not verified.
- **mpm, documented:** selected manager order drives an untied `install`; searches the next selected manager when the current cannot find the package. This overlaps the core priority/fallback story. A portable persistent per-tool/host policy equivalent to `when` was not established by the consulted documentation (not proof of absence).
- **mise, documented:** configurable backend selection by tool and platform, version constraints, and lockfile-backed backend identity; native system-package management remains outside its primary backend family. A combination with an OS package manager or automation is plausible but unmeasured.
- **onepkg/Pk, documented:** platform manifest with fallback syntax (onepkg) and conditional Needsfile (Pk). Neither should be dismissed merely because syntax differs. Built-in native Arch package support is not listed among onepkg's ten documented backends; no real run established actual limits.

**Assessment:** depengine shows a potentially more *integrated* policy notation than metapac's explicit host group assignment, but offers **no proven meaningful end-user or maintenance advantage** yet. The policy-value hypothesis is **open**, not confirmed.

### Scenario B — manage tools without knowing the original manager

- **depengine, executed:** a tool installed through its own tracked fake-Cargo path can be observed after process restart and removed through the recorded manager (010). A preexisting APT installation with no depengine state was recognized by `why` but appeared `missing` to `status` and could not be removed from empty state (009). This distinction is safety-conscious but fails the full original promise for preexisting tools.
- **mpm, documented:** installed, outdated, duplicate listing, and remove across managers, without needing depengine to have initiated the install. Its documented `mpm remove <name>` can remove **all** same-name copies, a different safety trade-off. This is currently the stronger demonstrated *advertised* unified-inventory story.
- **metapac, documented:** `unmanaged` inventory and declarative `sync`/`clean`; `clean` can remove explicitly installed packages not declared in groups and warns users. It is a different ownership model, not directly comparable to depengine's claim-based removal.

**Assessment:** depengine's tracked-only lifecycle is real, but its desired cross-manager, preexisting-installation experience is **not demonstrated** and overlaps other solutions.

### Scenario C — preference change and partial failure

- **depengine, executed with isolated manager fakes (010):** a generic installation failure *after creating an inventory entry* triggered fallback to npm. Both inventories then contained the tool; later removal removed only the selected npm copy and reported `missing`. Changing the preferred method after a successful install also produced a second copy without an explicit migration decision. These are *real behaviors of the current executor with fake managers*, not merely theoretical warnings.
- **depengine, 011 prototype:** blocking all generic post-install failures stopped unsafe fallback but broke seven existing executor tests. A phase-aware, effect-aware contract has not been completed.
- **alternatives:** documentation does not establish how each handles partly completed installs and method changes. It would be wrong to label them safe by default.

**Assessment:** **hard fail** against depengine's own proposed safety gate today. A policy can be elegant yet counterproductive if its retries leave state the tool cannot account for.

### Scenario D — maintenance cost

Read-only inventory at `da88c2fa`, using `git ls-files` and physical line counts, includes comments and blank lines; **not** a quality or complexity metric:

| Tracked area | Files | Physical lines |
| --- | ---: | ---: |
| Production Go under `internal/` | 290 | 69,117 |
| Tests Go under `internal/` | 411 | 96,096 |
| Other production Go | 4 | 570 |
| Other Go tests | 9 | 1,181 |
| Curated recipe TOML | 47 | 675 |

See `viability-012/observed.json` for machine-readable counts. These numbers show a **substantial existing surface to maintain**, not a comparable code-size benchmark against competitors. The 006–007 work already had to integrate version/checksum sources and mise/Aqua behavior while the product's identity remained unproven. Delegating installers reduces some work but does not eliminate adapter semantics, version interpretation, observation, ownership, regressions, and host-specific verification.

**Assessment:** the required claim that depengine has **lower total ongoing maintenance** than composing existing tools has not been demonstrated. Given the current surface and known fallback defect, the burden of proof is high.

## Counterevidence and fair reading

- **For depengine:** a single logical-tool intent plus per-method `when`, deterministic order and `why` diagnostics is a genuinely coherent interface. Explicit method policy may be more understandable than scattering package assignments into per-host lists. Reusing current code could cost less than rebuilding a *narrow* solution from scratch. No tested competitor has been shown to replicate **all** of that in one invocation.
- **Against depengine:** metapac already covers host groups and Cargo binstall; mpm covers prioritized cross-manager installation and global inventory/removal; mise covers sophisticated tool backends and versions; onepkg/Pk cover some conditional/fallback declarations. In addition, depengine does not consistently enforce a cross-method version, adopt preexisting installations, safely migrate preferences, or stop after all ambiguous installer failures. The full original promise is **not met**.
- **What is unresolved:** user-study evidence on the value of per-tool dynamic policies, real behavior of alternatives under identical constraints, Termux/Windows and WSL semantics, and multi-manager failures in disposable environments. The evidence is insufficient to claim a unique gap or production readiness.

## Recommendation and decision rule

**Do not build or market a new universal package manager.** Keep delivery 011 code/data recoverable, keep the feature freeze, and **do not authorize** the proposed `mise`/Aqua expansion, more recipes, adaptation of every native manager, or a comprehensive error-contract refactor as a *product roadmap*.

If any independent depengine product survives, it should be evaluated as **a thin policy router**: given a logical tool and host facts, choose a user-ordered, known-compatible external manager, explain the choice, hand off execution, and preserve evidence of the selected method. The thin-router idea is **not approved for implementation**; it must win a narrowly scoped comparison first. Reuse mpm/metapac/mise directly when they already satisfy the target workflow.

**One final falsification test before committing to any rewrite:** two disposable systems (one Arch-like, one Debian-like, or equivalent CI images), one tool present through two plausible managers, per-host preferred order, first-choice unavailable, then a controlled failure with partial effect. Evaluate *the current depengine* and **metapac plus mpm** with equivalent requested outcomes. Capture configuration, invocations, selected origins, extra installations, post-restart update/remove behavior, and maintenance steps. Do **not** silently use fake manager test results as a substitute for integration evidence. Before starting, define whether a simpler composition achieves acceptable results.

**Release the freeze only if** (a) the policy layer demonstrates a *meaningful* benefit over realistic composition, (b) unsafe duplicate/fallback behavior is corrected and validated on disposable hosts, and (c) the reduced supported adapter matrix has an explicit test/maintenance budget. Otherwise **archive the independent product or maintain it as a personal experiment**, preserving docs and a migration guide. No automatic time-based promise or background work is implied.

## Verification and provenance

- `docs/research/viability-012/probe.py` is a read-only real-CLI probe of depengine's `why` with an isolated HOME/XDG. It validates *TOML syntax only* for the metapac examples and intentionally cannot execute metapac.
- `docs/research/viability-012/measure.py` inventories tracked code/recipes, with its counting method documented in the script.
- `docs/research/viability-012/observed.json` records output from this environment and the exact code revision. Running the probe on another host may yield different `status`/`selected` fields.
- Earlier evidence: [viability review](2026-11-22-product-viability-review.md), [009](2026-11-22-viability-experiments-009.md), [010](2026-11-22-viability-demonstration-010.md), [011](2026-11-22-fallback-contract-spike-011.md).

### Official external sources reviewed 2026-11-22

- metapac: https://github.com/ripytide/metapac — enabled backends, hostname groups, `cargo.binstall`, group files, `sync` and `clean`.
- mpm CLI: https://mpm.run/cli-parameters/ — `install` candidates/priority; https://mpm.run/duplicates/ — installed duplicates and manager-specific / broad removals.
- mise: https://mise.jdx.dev/dev-tools/backends/ and https://mise.jdx.dev/contributing/registry.html — backend precedence, versions and platform entries.
- onepkg: https://pypi.org/project/onepkg/ — platform manifests, fallback syntax and advertised managers.
- Pk: https://github.com/vi-is-ramen/rspk — conditional Needsfile and manager selection. Maturity and operational claims were not independently verified.

**Bottom line:** The project has a plausible but unproven *small* niche, and a demonstrable *large* implementation burden. The default choice is **compose existing managers**, not resume depengine's growth. This decision is **revisable by contradictory experimental evidence**, not by adding more features.
