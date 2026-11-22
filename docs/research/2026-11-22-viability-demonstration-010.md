# Depengine viability 010: black-box lifecycle and unsafe fallback

**Status:** controlled execution evidence; product feature freeze remains in
force. **Date:** 2026-11-22. **Tested code:** `c13e61ed` (delivery 009).
**Changes in this delivery:** research fixture, raw-output recipe and normalized
evidence only; no production code, adapter, recipe or schema contract changed.

Continues the [viability decision gate](2026-11-22-product-viability-review.md)
and [observation study 009](2026-11-22-viability-experiments-009.md).

## Method, confidence, and boundaries

- Built the unmodified depengine CLI using Go **1.27.4** and local vendored
  dependencies; binary SHA-256:
  `170af99b691e3cbd40ad571b8eff7835af72e85ade32b3d53d83d252a4708e7c`.
- Executed the CLI in **independent processes** on a Debian 13 Linux x86-64
  environment, with each scenario's `HOME`, XDG directories, manifest, schema,
  lock and state fully isolated. `PATH` exposed **only** generated fake `cargo`
  and/or `npm` executables, implemented as Python JSON-inventory stubs. All
  package mutations are fake and independently logged. Exact inputs and
  rerun steps: [`viability-010/`](viability-010/README.md). Normalized
  observed command sequences and manager inventories:
  [`observed.json`](viability-010/observed.json).
- **Competitor runtimes were not executed.** `metapac`, `mpm`, `onepkg`,
  `Pk` and `mise` are not installed in the test environment, GitHub/PyPI
  downloads cannot resolve, and Docker/Podman are unavailable. Competitive
  assertions remain documentary, not empirical. No claim of unique advantage.
- This is more than a Go fake-runner unit test (the real CLI, files, lock,
  and separate processes execute), but less than a real manager integration
  test. It does not exercise Arch, Termux, Windows/WSL or true package
  transaction/rollback semantics.

## Seven reproducible scenarios

| Scenario | Observed result | Judgment |
| --- | --- | --- |
| **Tracked lifecycle** | Fake Cargo installs `viability-probe@1.2.3`; fresh `status` reports `installed`, method Cargo, version 1.2.3 and `satisfied`; fresh `remove` calls `cargo uninstall`; next `status` is `missing`. | **Works under simulation.** Proof of recorded lifecycle routing, not real Cargo. |
| **Unavailable first method** | With `method_only=["cargo","npm"]` and only fake npm on PATH, `why` reports `cargo:skip_unavailable` and `npm:would_install`; `install` installs with npm. | **Works under simulation.** |
| **Failure before mutation** | Fake Cargo returns nonzero without changing its inventory; depengine installs via npm and reports success. | **Convenient**, but depengine has no evidence that no mutation occurred. |
| **Failure after mutation** | Fake Cargo records version 1.2.3 and then returns nonzero. depengine nevertheless installs the same package via npm and reports a successful npm installation. Immediately before removal, **both** inventories contain the package. | **Unsafe fallback demonstrated** for a generic adapter error with partial side effects. |
| **Remove after partial failure** | Following previous case, `remove` calls **npm only**, returns success, and later `status` is `missing`. Cargo still reports the package installed in its separate inventory. | **Untracked residual installation**, so the user's unified removal expectation fails in this scenario. |
| **Preference change** | First install through Cargo; changing `method_only` to `["npm","cargo"]` makes `why` select npm `would_install` despite Cargo `already_installed`. A second `install` adds npm, leaving Cargo in place. | **Implicit duplicate** without an explicit adopt/coexist/migrate decision. |
| **Pre-existing and drift** | Externally recorded Cargo package: `why` reports `already_installed`, but empty depengine state reports `missing`; removal refuses. For a tracked install externally changed from 1.2.3 to 9.9.9, `status` reports `outdated`/`drifted`; removal preview refuses. | **Conservative ownership boundary**, but imperfect unified UX. |

`remove --dry-run --json` also showed a reporting mismatch: it exited 0
with a `would remove` log line while its structured `failed` list included
the target. This is a secondary CLI-reporting issue, not evidence of host
mutation or a failed actual removal.

## Why the partial-failure result is a product blocker

Both candidate methods explicitly declared **the same requested version
1.2.3**. Thus the duplicate-install result is not a version-policy artifact.
The fake Cargo stub writes its inventory *before* returning exit 19, a
possible ordering for an external process whose failure happened after
visible effects. The adapter returns a generic command error.

`internal/exec/terminal.go` currently documents that **unmarked install
failures retain historical fallback**, while only certain typed errors
(e.g. integrity mismatch, asset ambiguity, source preparation ambiguity)
abort the candidate chain. This explains why checks in 009 for terminal
integrity/source errors did not cover this case. The method state can be
`present` even though the process failed: an exit code alone cannot prove
absence or rollback.

**Safety requirement derived from the owner's original intent:** a failed
installer with unknown side effects must not silently trigger installation
through another manager. Only failures known to happen before mutation,
or attempts whose no-effect state can be verified, may automatically advance.
When outcome is unknown, stop and report the prior manager/package and
recovery options. Existing intentional method coexistence must require an
explicit policy, not follow from reordering priority.

This is a proposal for a **narrow correctness repair**, not authorization to
redesign the product or introduce a new feature set. Before changing code,
write a failing regression against the actual executor and validate the
recovery/safety effects on every supported adapter. A generic "always stop
fallback" patch would eliminate useful behavior and should not be adopted
without a documented method-failure contract and compatibility analysis.

## Falsification progress and competitive comparison

| Decision-gate experiment | Evidence after 010 | Gate status |
| --- | --- | --- |
| A: tool intent and host preference | Real CLI chooses between fake managers on Debian; actual Arch/Termux/Windows and competitor CLIs untested. | **Partial** |
| B: install → new process → status → remove | **Demonstrated** with fake Cargo; preexisting packages intentionally untracked, and a post-fallback residual exists. | **Partial, material limitation** |
| C: failure and preference changes | **Demonstrated** in a controlled hostile-failure case: post-mutation fallback duplicates; changing preference also duplicates. | **Safety gate failed** |
| D: total maintenance relative to alternatives | No like-for-like upstream release/change benchmark or running competitor configuration. | **Open** |

Relevant, documented competitor overlap remains substantial:
[metapac](https://github.com/ripytide/metapac) provides declarative multi-
manager groups and per-host backend configuration;
[Meta Package Manager](https://mpm.run/duplicates/) is an especially strong
counterexample: its documented `--xkcd install` picks the first available
manager by priority, `list --duplicates` finds overlaps and `remove NAME`
can remove the tool from *all* managers; its published configuration allows
a preferred manager order. This overlaps the precise benefits being tested,
not just CLI syntax. These operations were **not executed** here, and broad
cross-manager removals have safety implications of their own.
[onepkg](https://pypi.org/project/onepkg/) publishes a
cross-platform manifest with fallback syntax; and
[Pk](https://github.com/vi-is-ramen/rspk) publishes host-conditioned
manager selection. No absence-of-capability conclusion is supported from
these descriptions. Comparisons will be credible only when the exact same
inputs and disposable hosts are exercised with each tool.

## Decision and next tightly bounded investigation

**Keep the feature freeze. Do not claim the product's safe, unified manager
choice is demonstrated.** The current simulation directly contradicts a
central safety expectation. The proper next work is a correctness spike,
with one minimal executor-level test reproducing fail-after-mutation and one
compatibility study of which failures can be proven pre-mutation. Do not
expand Aqua/mise support or the catalog to work around this result.

After the safety boundary is specified and verified, run actual disposable
host comparisons for the same three-tool declaration. At least metapac and
onepkg/Pk or mpm must be executed, not only inspected. If their workflows
provide equivalent benefit with lower ongoing effort, recommend
**reduce/recompose** rather than defending the existing architecture.

**Current viability verdict: unresolved, with a concrete safety blocker.**
Neither a positive uniqueness claim nor an irreversible archive decision is
supported yet. The record is evidence against complacency, not evidence
against the owner's goals.
