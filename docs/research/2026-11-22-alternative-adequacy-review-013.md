# Viability 013: are the alternatives *adequate* for depengine's intended future?

Date: 2026-11-22

Baseline: `b11ab7cd` (delivery 012); documentation-only review. No feature changes or competitor binary execution.

Status: **correction to the inference in decision 012**. The feature freeze remains in effect.

## Correct the question

The assertion *"most of the proposal has alternatives"* establishes **capability overlap**, not **adequate substitution**. Its use to justify a negative product-investment verdict was too strong. The existence of multiple editors, browsers, or package managers does not itself determine which can best serve a given user's preferences.

Separate three propositions:

1. Other projects offer portions of the same capabilities: **supported by their documentation**.
2. One other project, or a practical composition, satisfies the user's *full intended workflow* well enough: **not established**.
3. Therefore depengine should be abandoned or reduced: **does not follow from (1)**.

The question is also not whether depengine currently does everything promised. Demonstrations 009–011 already show it does **not**; especially under partial install failures. The comparison must test the **target experience**, then evaluate the engineering work needed for each candidate to achieve it.

## Target experience: owner-provided requirements, not project marketing

A user declares a **logical tool** once. Different hosts deliberately prefer different managers and distribution strategies: cargo-binstall on Termux, a source build on Arch, Scoop or WinGet/WSL according to a Windows machine's policy. `method_order`/`method_prefer`/`method_only` and `when` express user choice, not a mandatory universal ranking. The user can inspect *why* a method is preferred, request an exact version, discover the installed origin, and later update or remove the selected installation without memorizing the manager. Changes of preference must have an explicit coexist/adopt/migrate policy. Errors must not accidentally create untracked duplicates.

This implies **one coherent per-tool/per-host policy with source-aware lifecycle**, not just a large manager catalog. It must respect external managers rather than replacing their installation semantics. Version and platform guarantees have to be explicit and may differ by manager.

### Adequacy gates (same input, host and versions for every product)

| Gate | An acceptable demonstration |
| --- | --- |
| Policy | One logical tool with *ordered* per-host manager candidates, including unavailable methods and changed priorities; no hand-maintained duplicate logical intent. |
| Version | An exact request is honored or rejected on **every** candidate, never silently degraded when switching managers. |
| Explanation | Before installation, the tool shows candidate order, conditional rejections, version support, and the intended effects. |
| Lifecycle | Following installation and process restart, observe the actual manager; update/remove the intended copy. State behavior for already-existing, not-yet-adopted installations. |
| Changes/failures | A partial install failure blocks unsafe fallback. A manager-preference change does not silently create a second copy or remove an unmanaged one. |
| Maintenance | Count actual configuration duplicated per host, work needed to add/update tools, upstream metadata upkeep, and complexity of combining tools; evaluate observed effort, not code-line counts alone. |

No existing product, **including depengine**, has passed all these gates in controlled end-to-end tests.

## Competitors: what official documentation establishes

"Not established" below means *unverified*, not *missing from the competitor*.

| Alternative | Demonstrated/documented strengths | What remains to test against the full target |
| --- | --- | --- |
| [metapac](https://github.com/ripytide/metapac) | Declarative TOML groups, hostname-dependent backend/group selection, `sync`/`clean`, package-level Cargo `binstall` and manager families including Scoop/WinGet/mise. It can express the owner's Arch-vs-binstall **assignment** using host configurations. | One logical-tool declaration with ordered alternatives across **different managers**, candidate-by-candidate failure semantics and explanation, version constraints across all candidate methods, Termux behavior. Its group-based ownership/clean behavior differs from the requested per-tool origin policy. |
| [Meta Package Manager / mpm](https://mpm.run/cli-parameters/) | Broad cross-manager installed/outdated/duplicate inventory, update/remove, and install priority selected by manager order. For an unknown package, documented installation skips to the next manager **when search does not find it**. A plain remove can remove every matching copy; precise selectors can target one. | Persistent per-tool/per-host conditional ordering, exact-version behavior across candidate managers, and fallback on an *installation error* rather than a search miss. Availability is not evidence of the desired lifecycle safety semantics. |
| [mise](https://mise.jdx.dev/dev-tools/backends/) | Mature tool-backend selection, versions, lockfiles, Aqua metadata, language ecosystems, and Cargo `binstall` / source fallback options. Its `tool --backend` and config are explanatory for mise backends. | Native manager orchestration (Pacman, Scoop, WinGet, Termux pkg) under the same logical-tool policy and lifecycle. mise is not necessarily the product's replacement; it is an excellent backend to reuse. |
| [onepkg](https://pypi.org/project/onepkg/) | Single YAML manifest, platform selections, a documented fallback form, updates and lock operation. | More general ordered fallback and exact-version behavior, coverage of Arch/Termux and Windows-native managers, provenance/partial-effect safety. Do not infer the fallback's semantics from the marketing label. |
| [Pk / rspk](https://github.com/vi-is-ramen/rspk) | Declarative conditional Needsfile (`os`, manager presence, features), cross-ecosystem resolution, priority-driven installation and full management verbs advertised. The README explicitly excludes transactional rollback. | User-defined *per-tool* ordered alternative lists rather than the default global manager order; origin persistence across sessions; ambiguous failure and preference migration; real-world support and maintainability. |
| [Ansible `package`](https://docs.ansible.com/projects/ansible/latest/collections/ansible/builtin/package_module.html) | Host-aware generic operating-system manager proxy; tasks can select a manager explicitly. | Heterogeneous language ecosystem methods require other modules/tasks; the target experience may be expressed with automation but configuration burden has not been measured. |

**Distinctions worth preserving:** metapac supports `cargo-binstall`; do not misrepresent it as a depengine-only capability. The mpm fallback specified in its CLI docs is for *package-search misses*; do not call it equivalent to safe fallback after a failed installer. Pk has host-dependent conditions; do not dismiss it simply because its syntax differs. Mise includes sophisticated backend choice, but its native-system-manager boundary matters. None of these observations proves that a competitor lacks an undocumented feature.

### Multiple tools are not a free substitute

A composition of metapac for declarations, mpm for inventory/updates, and mise for versions can plausibly meet many ordinary workflows. However, it also creates **multiple configuration and identity models**. Do these tools share the same logical-tool intent? Which program owns an already-installed copy? Will a change of a manager in one configuration be respected by the others? No interoperability contract has been verified. A composition must be tested as one user journey rather than treating the union of its feature lists as a working product.

Conversely, an integrated depengine does not get these properties merely by having a unified CLI: controlled experiments 009–011 exposed preexisting-install limits, a version constraint that was only per-method, untracked duplicates after a partial failure, and unsafe implicit duplicates after a priority change. These are **target failures** to correct *if* the product proves its value, not differentiators to celebrate.

## Revised investment assessment

**Evidence supports keeping the viability question open, not inferring abandonment.** There is an internally coherent future vision potentially distinct in user experience: personalized, per-tool, host-dependent choice of *external* managers with one explainable lifecycle. Whether it is better, simpler or maintainable is still unproven.

Decision 012's warning against indiscriminate expansion remains useful. Its **default recommendation "compose existing managers" is a candidate hypothesis to test**, not a proven superior replacement. The associated suggestion that mere capability overlap warrants giving up a universal-manager direction is withdrawn. We should not preemptively force depengine into an artificially tiny policy shim, either.

**Do not unfreeze features or begin a rewrite based on this review.** The next comparison must execute equivalent scenarios, using disposable native or simulated-manager environments as labeled, with at least depengine, metapac and mpm, plus Pk or mise for the appropriate scenario. Record observable outcome and time/steps/config required for a change of preference. If a competitor or reasonable composition passes the target gates with tolerable maintenance, use it; if depengine's *integrated user experience* wins on meaningful repeated workflows, that is evidence for continuing. A single failure in any product's safety gate is not a free pass to call another superior.

### Evidence limits

This review inspected the current project docs/contracts (`docs/schema-reference.md`, viability reviews 009–012) and the linked official competitor documentation. It did not install or execute competitor binaries, validate their Termux/Arch/Windows behavior or measure longitudinal maintainer effort. Neither "depengine is uniquely needed" nor "its alternatives are good enough" is an experimentally grounded conclusion today.
