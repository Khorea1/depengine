# Depengine viability: reproducible observation, competitive pressure

Status: **partial evidence; feature freeze remains in force**

Date: 2026-11-22. Baseline `85c9c910` (delivery 008, with catalog/mise changes
from delivery 007). This is a research-only change; no product behavior was
modified. It continues the [viability decision gate](2026-11-22-product-viability-review.md).

## What this investigation actually executed

- Built the depengine CLI with Go 1.27.4 and the checked-out vendored modules.
- Executed the four complete schemas in
  [`viability-009/fixtures/`](viability-009/fixtures/) via the
  [read-only observation script](viability-009/README.md). Command output and
  an independently saved summary are available by rerunning the script.
- Ran the focused existing tests cited below using mocked hosts, managers and
  install adapters. No installer was invoked against the real host.
- Read the upstream documentation for metapac, mpm, onepkg, Pk and mise.
  **No competitor binary was run.** These are documented capability overlaps,
  *not* comparative execution results.

**Test environment:** Debian GNU/Linux 13 (trixie), Linux x86_64,
`apt-get` present, `cargo` absent, `ripgrep` already installed via APT.
`HOME`, `XDG_CONFIG_HOME` and `XDG_STATE_HOME` were isolated to temporary
paths. The test explicitly disabled project catalog and personal manifest
merging. The state was empty. Only read-only queries and removal dry-run ran.

## A. Choice and explanation: observed on Debian

| Fixture | Reported candidate order | Observed status | Selected |
| --- | --- | --- | --- |
| `cargo-first` | cargo → native | cargo `skip_unavailable`; native `already_installed` | native (APT) |
| `native-first` | native → cargo | native `already_installed`; cargo `skip_unavailable` | native (APT) |
| `arch-cargo-first` | cargo → native | cargo `skip_when`; native `already_installed` | native (APT) |
| `cargo-version-only` | cargo → native | cargo `skip_unavailable` (`version=99.0.0`); native `already_installed` (no version request) | native (APT) |

**Confirmed:** user-defined priority is visible and stable; a missing manager
and an unmatched host guard have different reason codes; the inspected APT
installation can be reused without installing another package.

**Not confirmed:** actual candidate-to-candidate installation fallback across
Arch/Termux/Windows; tool version satisfaction across *all* methods; whether
any competitor reaches the same outcome with fewer user-maintained policies.

**Version-policy gap:** version requirements are attached to candidates. An
exact `99.0.0` on the Cargo method does *not* constrain the native method in
the same tool. The resulting `why` selects existing APT ripgrep although that
method declares no version. This behavior is valid under the present schema,
but the product cannot interpret a method-local version as a tool-wide
requirement. It is unsafe to advertise tool-wide exact version semantics
without an explicit cross-method contract.

## B. Identifying and managing a pre-existing installation

On the *same host and schema*:

| Read-only command | Actual result |
| --- | --- |
| `why ripgrep --json` | `native` / `already_installed` |
| `status --json` with empty depengine state | `ripgrep: missing` |
| `remove ripgrep --dry-run --json` | exit 1, `failed: ["ripgrep"]`, no removal |

This is **not** proof of a destructive defect: `why` describes external host
presence, whereas `status`/`remove` require tracked installation state. The
refusal prevents inferring ownership of a package installed independently.
But the distinction currently leaks into the user experience: "already
installed" does not imply that depengine can later update or remove it.

The stronger desired promise needs a precise boundary: either only packages
installed/tracked through depengine are lifecycle-managed, or the product
adds an *explicit*, evidence-based adoption procedure. Neither an arbitrary
binary name nor the presence of a system package proves depengine ownership.

**Evidence for the tracked path is narrower:**
`TestRunRemoveAURWithoutSchemaUsesPersistedProvider` confirms mocked removal
through the stored manager (`yay`) without requiring the old schema;
`TestFindTrackedMethodCandidateUsesPersistedLabel` covers method identity.
`TestRemoveDriftedPhysicalIdentityNeverInvokesRemover` and
`TestRemoveUnknownOrBrokenTargetPreservesTracking` verify refusal when
tracking cannot be reconciled. No fresh-process real-install/remove sequence
was executed in this review.

## C. Safe fallback: confirmed in focused tests only

Selected existing tests passed at the baseline:

- `TestCandidateSequenceIndependentOfHostFacts` and
  `TestCandidateConditionsAcrossRepresentativeHosts` (including Termux,
  Windows, WSL, macOS and multiple Linux configurations): selection and host
  guards in controlled cases, **not real installations**.
- `TestExecutorStopsFallbackWhenSourceAddOutcomeIsAmbiguous`: ambiguous source
  preparation fails and does **not** call the next adapter.
- `TestInstallIntegrityFailureAbortsWithoutFallback`: checksum verification
  failure fails and does **not** try another method.
- `TestDryRunMatrixLeavesZeroHostMutations`: dry-run does not mutate through
  the test's injected adapters.
- `TestExecutorRollsBackAddedSourcesBeforeFallback` covers a known
  source-preparation rollback; it does **not** establish universal rollback
  of arbitrary package-manager transactions.

**Missing operational evidence:** interruption during a real package manager
transaction; safe retry after package-manager partial mutation; coexistence
and method migration between managers; successful cross-device installation.

## D. Maintenance cost: measurable local inventory, not a victory claim

| Maintained recipe | LOC in this revision | What depengine currently maintains |
| --- | ---: | --- |
| `recipes/ripgrep.toml` | 14 | Per-manager names plus native/AUR/Cargo choices |
| `recipes/nvim.toml` | 65 | Platform-specific pinned binary URLs/hashes alongside manager choices |
| `recipes/kubectl.toml` | 42 | Four version-pinned raw binaries and hashes alongside native packages |
| `recipes/golang.toml` | 28 | Go-specific version-source and checksum-JSON contract alongside native packages |

The workload does not vanish merely because installation is delegated.
Keeping publication/version/asset details in depengine duplicates facts that
Aqua/mise or the publisher already maintains. Conversely, copying an entire
Aqua registry into the depengine catalog would create a second maintenance
surface. Neither plan should proceed without measuring the actual change
burden on a real upstream release.

## Closest competing implementations (upstream docs)

| Project | Overlap relevant to the user's original problem | Still unverified |
| --- | --- | --- |
| [metapac](https://github.com/ripytide/metapac) | TOML groups by manager; hostname-specific groups and enabled backends; Cargo binstall option, native managers, mise, Scoop, WinGet, sync/clean. | A single logical tool with *ordered alternative manager candidates* and safe retry is not established by its group-file docs. |
| [Meta Package Manager](https://mpm.run/) | Broad cross-manager inventory, duplicate detection, install/remove/upgrade, snapshot/restore and manager inclusion/exclusion. | Comparable declarative per-tool host-conditional alternative selection is not established by reviewed docs. |
| [onepkg](https://pypi.org/project/onepkg/) | Cross-platform YAML, lock, update/remove, a published fallback syntax such as `tmux:brew`. | Exact fallback semantics and observed-source ownership need runtime testing. |
| [Pk / rspk](https://github.com/vi-is-ramen/rspk) | `Needsfile` conditions by OS and manager presence, priority selection, Termux/Arch/WinGet/Scoop coverage claims, install/remove, dry-run. | Equivalent per-tool prioritized fallback and safety on partially mutated hosts require testing; project maturity not assessed. |
| [mise](https://mise.jdx.dev/dev-tools/backends/) | Multiple tool backends with priority/version-specific selection and locks; Aqua metadata/verification. | Native system-manager lifecycle is not the same boundary as mise-managed tools. |

An earlier hypothesis that only depengine unifies manager commands or has
cross-platform conditions is **refuted by these sources**. The surviving
hypothesis is a narrower combination: per-*tool* ordered alternatives
conditioned on host *and* verifiable lifecycle delegation, without requiring
users to commit permanently to one manager. This is not yet proven unique or
valuable enough to justify the cost.

## Gate status, without a fabricated numerical score

| Required experiment | Evidence status | Outcome |
| --- | --- | --- |
| A. Device-specific intent | Debian read-only CLI + mocked multi-host tests | **Partial**; Arch/Termux/WinGet/Scoop live comparison missing |
| B. Lifecycle source identity | Pre-existing APT probe + tracked-method unit tests | **Partial**; no real tracked lifecycle across process restart |
| C. Safe fallback after mutation | Fake-adapter and integrity tests | **Partial**; no real partial mutation exercise |
| D. Sustainable maintenance | Recipe LOC and upstream functional overlap | **Partial**; no release-change time/cost benchmark |

**Decision:** feature freeze remains. No code migration, registry expansion,
new abstraction, or new semantic guarantee is justified by this evidence.
The project is an *unproven orchestration product*, not an established
competitive advantage. A strong alternative performing the same workflow
with less configuration and maintenance would favor **reduce/recompose**;
unsafe lifecycle semantics that cannot be supported economically would favor
**archive**. Only a clear, repeated comparative benefit plus maintainable
safety would justify **continue narrowly**.

### Next falsifiable experiment, no new features

1. Run the **same actual three-tool intent** on Arch and Termux (optionally
   Windows) with depengine and metapac plus Pk or onepkg. Record platform,
   exact manager versions, existing tools, configs, outputs and manual edits.
2. In disposable containers/VMs, perform an **actual install → new process →
   inspect → update → remove**; separately test an install that predates
   depengine and an intentional preference change. Keep existing host package
   state out of the test.
3. Simulate **failure after host mutation** with a disposable or mocked
   manager and prove whether retry is safe, refused with a useful reason, or
   incorrectly proceeds.
4. Change one version/artifact upstream (or use two historical releases) and
   measure recipe maintenance work relative to the competitors. This is the
   required cost evidence, not a speculative LOC score.

**No user decisions are required to preserve this freeze.** Unknowns remain
open until evidence exists. Any future experiment must distinguish read-only
probes, mocked execution and real host mutation in its results.
