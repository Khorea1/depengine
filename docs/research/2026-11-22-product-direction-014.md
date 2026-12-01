# Viability 014 — product decision: preserve the policy-first depengine

Date: 2026-11-22. Baseline: `7bc616ab` (delivery 013). This is a **decision under uncertainty**, not a claim of competitive superiority or production readiness. **No production behavior is changed.**

> **Scope revised:** [decision 050](2026-11-29-product-scope-050.md) retains
> the policy-first purpose but replaces the continuation of the current scope
> with a bounded reduction/recomposition trial, following Gate D.
> [Decision 051](2026-11-30-product-convergence-051.md) further narrows the
> lifecycle and distribution scope and establishes the convergence sequence.

## Decision (replaces the default-abandonment inference of 012)

**Continue depengine as an independent, policy-first manager-of-managers, with a bounded correctness mandate. Do not rewrite it as a thin wrapper, do not add package-manager backends or catalogs, and do not attempt to out-feature mise/Aqua/mpm.** An independently useful product need not implement an unprecedented primitive; it must offer a coherent choice for its intended user. Existing alternatives do not prove that the desired experience is redundant. Conversely, overlap does not prove depengine is better.

The *product identity question* is adequately resolved to guide engineering; **user demand, full operational safety and broad-platform adequacy are not established**. The feature freeze remains on expansions. Work may now be prioritized against this agreed identity rather than generating more existential reviews.

### Promise we choose to test and implement

> A user declares a logical tool, sets a deliberate, explainable order of **external manager methods** for each environment, and uses one interface for the tool's lifecycle without memorizing which method succeeded. The tool must not silently compromise a version requirement, adopt a foreign installation, retry after indeterminate effects, or migrate to a new manager by creating unnoticed duplicates.

This is **a desired contract**. It is not a description of what every current adapter already guarantees. The user, not a global popularity ranking, owns the preferences. The engine decides among *eligible* candidates according to that policy; actual installation, version/distribution facts and physical inventory come from the external managers or publishers. Failure of every eligible method must remain a valid, explainable outcome.

### Hard boundaries

- **Keep:** per-tool candidates, `method_prefer`/`method_only`, `when`, `why`, graph/plan explanation, method identity, and source-aware lifecycle, where backed by observed evidence.
- **Delegate:** publisher release/version/checksum sources, installation, verification, and removal mechanics to native managers and specialist backends such as mise/Aqua where appropriate; never infer checksums or provenance from the presence of metadata alone.
- **Do not claim:** atomic rollback of external managers, complete reproducibility of all native packages, automatic ownership of previously installed tools, or semantically equivalent versions across managers without an explicit contract.
- **Do not build:** another global package registry, another mise, or an exhaustive generic installer framework to match competitors' feature lists. Existing catalog work is preserved but growth remains frozen.

## Evidence supporting a *plausible distinction*, not a victory

**Depengine, executed locally:** the real CLI's `why` shows ordered method candidates; in the Debian experiment, `when` rejects an Arch-only Cargo path and selects an already-present native ripgrep. Existing tests cover host conditions (including Windows, WSL and Termux) and stable candidate sequences. The 010 fake-manager lifecycle proves tracked method identity survives a process restart. These are narrow validations; 009–011 also demonstrate important contract failures.

**metapac, upstream documentation:** TOML groups associate packages with named managers, hostname-specific groups/backend settings, and Cargo `binstall` (including a per-package option). `sync` operates on the declared groups; this is useful and can implement much of the owner's workflow. In issue #107 (2025-08), a maintainer explicitly favored manager-explicit group files over a proposed implicit `default` backend and potential priority ordering. This is evidence of a different design tradeoff, **not proof that no extension or workaround exists**.

**mpm, upstream CLI reference:** detects managers, lists installations/duplicates, can install/update/remove, respects the user's manager selection order and searches later managers if an earlier search misses the package. This meets substantial lifecycle needs. The cited documented fallback case is a **search miss**, not evidence of behavior after an installer has partially mutated the host. Nor was a persistent conditional *per-logical-tool* policy demonstrated.

**Pk/rspk, upstream README:** supports conditional Needsfiles (`os`, manager presence, flags), discovery, ordered default manager classes, and advertised full lifecycle commands. This is a serious alternative, not a straw man. A persistent per-tool alternative-manager policy and its effects on existing installations still require a real test. The README expressly does not promise transactional rollback.

**mise, upstream documentation:** sophisticated tool backends, registry precedence, versions, Aqua integration and lock semantics. An excellent backend and complement; not proven to implement native Pacman/Scoop/WinGet orchestration and ownership in one policy. **onepkg** has a single manifest and documented fallback syntax; its complete semantics are likewise untested here.

See [evidence protocol](viability-014/README.md) and [013 adequacy review](2026-11-22-alternative-adequacy-review-013.md). External evidence is documentation/source discussion, **not competitor CLI execution**.

## Gaps that block the intended experience in today's depengine

| Contract | Evidence | Consequence / required rule |
| --- | --- | --- |
| Method-specific vs tool-wide version | 009: Cargo `version=99.0.0` did not constrain native fallback | Do not promise global exact-version fulfillment until the constraint applies to every candidate or the request explicitly opts into method-local requirements. |
| Pre-existing installation | 009: `why` sees native APT ripgrep but empty state makes `status` say `missing`; remove refuses | The product must distinguish **observed** from **managed**. Adoption must be explicit, never inferred from a binary name. |
| Partial failed install | 010: fake Cargo mutates then fails, npm fallback leaves two copies; remove only knows npm | Unknown effect => **stop**, inspect, report, preserve both inventories; never promise automatic safe retry. |
| Changed preference | 010: flip to npm silently installs a second copy beside existing Cargo | Prefer explicit reuse/coexist/migration decision; no automatic duplicate under a policy change. |
| Cargo-binstall on Termux | Current `cargo` adapter uses `cargo install`; `cargo-binstall` is not represented as a dedicated adapter option | A signature example of the owner's desired future is **not currently implemented** in depengine; metapac already documents it. Do not advertise support today. |
| Host-specific order | Candidate sequence remains host-independent by design (ADR-007); `when` filters eligibility | A single declaration can filter methods by host; arbitrary reordering by host is not automatically inferred. User-local policy needs exact semantics and tests. |

The vulnerabilities are not reasons to abandon the product automatically; they **are** reasons not to expand its support matrix yet. In particular, a conservative refusal is better than hidden changes to the host.

## One bounded engineering investment — no general expansion

The next accepted work is **correctness-only**, with acceptance results in disposable environments:

1. **Phase/effect-aware install outcome:** classify failed-before-mutation, proven non-mutating failure, and failed-after/unknown-effects. Only the first two permit retry. Include serial and native batch paths. Retain controlled fallback on demonstrably clean failures.
2. **Preference-change integrity:** never install the same logical tool by another method merely because order changed, unless the user has explicitly chosen coexistence or a verifiable migration. Track origin across process restarts. Unmanaged installations must not be removed implicitly.
3. **Global version obligation:** an exact tool-level request, when made, cannot silently disappear on another candidate. Distinguish methods that cannot supply the version from methods that fail installation.
4. **Minimal native verification:** repeat key flows with real managers in disposable Arch-like and Debian-like hosts, then Windows/Termux where a compatible runner is available. Unknown host behavior is reported as unknown. No destructive host tests.

These are **milestones and acceptance criteria, not authorization for a wholesale rearchitecture**. A regression that makes a safe fallback impossible is not an acceptable fix. A proof of control in mock adapters does not become a universal claim about real managers.

**Maintenance guardrail:** preserve the existing 47 curated recipes, but add none until the lifecycle safety gates pass; prefer upstream metadata rather than duplicating it. Any new adapter must demonstrate a concrete owner workflow not already well served by existing backends, and come with state/observe/remove tests. Affected packages, not code line counts alone, determine maintenance exposure.

## Decision and confidence register

| Question | Verdict | Confidence |
| --- | --- | --- |
| Is a manager-of-managers categorically redundant? | **No.** Design philosophies and policy models vary; alternatives can be excellent without being sufficient for every user. | High (logical claim) |
| Is depengine's intended experience coherent and worth preserving? | **Yes, as a focused engineering bet for users with deliberate multi-host manager preferences.** | Medium (specific owner need, source contracts) |
| Is it better than competing programs today? | **Not demonstrated**; some alternatives are better in individual dimensions. | High (evidence limit) |
| Is the current implementation safe enough for broad claims? | **No** on fallback after partial mutation and implicit duplicate creation. | High (010 reproducible controls) |
| Must we run another existential audit before doing anything? | **No.** The positioning decision is made; next work must close observable correctness gates. | Decision |

**Stop conditions for further investment:** if the safety gates cannot be met without broadly replacing delegated manager semantics; if repeated real-host workflows expose irreducible identity ambiguity; or if a *tested* competitor composition delivers the full target interaction with materially lower continuing cost. Do not invoke sunk cost or lack of novelty alone. These are revisitable investment criteria, not automatic shutdown timers.

## Validation, limitations, and provenance

- Production files are unchanged in 014; this is a decision and reproducible, non-mutating policy probe only.
- Targeted Go tests for host conditions, sequence stability, two known terminal fallback cases passed at the 013 code baseline. **They do not cover the generic installer failure defect in 010.**
- `viability-014/probe.py` runs the real depengine `why` twice with isolated user state, validates TOML examples and records observed reasons. On this Debian host it does not simulate Arch/Termux/Windows execution.
- No metapac, mpm, Pk or mise binary was installed or executed; they were not available in this sandbox, and direct outbound fetching was unavailable. Comparison of those products relies on official upstream text and explicitly named unknowns.
- Source links checked 2026-11-22: https://github.com/ripytide/metapac ; https://github.com/ripytide/metapac/issues/107 ; https://mpm.run/cli-parameters/ ; https://github.com/vi-is-ramen/rspk ; https://mise.jdx.dev/dev-tools/backends/ ; https://pypi.org/project/onepkg/ .

**Summary: do not close depengine, do not rebrand it as a generic reconciler, and do not clone competitors. Preserve the owner's policy-first experience and repair the conditions required to make that promise true.**
