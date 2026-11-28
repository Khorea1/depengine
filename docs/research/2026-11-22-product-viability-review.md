# depengine product viability: freeze and falsifiable decision gate

Status: **investigation, not a new architecture decision**

Date: 2026-11-22

Code baseline: `15f77d8a` (delivery 007)

Scope: product necessity, alternatives, operational claims, and maintenance cost. No new features.

## Decision in effect

**Freeze feature development and catalog growth.** Allow only demonstrable
security/correctness fixes and work needed to obtain evidence for the product
viability decision. Preserve the current code, interfaces, and existing work;
do not redesign or deprecate them on the strength of this review alone.

**Provisional verdict: the project's *mechanism* is clear, its independent
*necessity* is not yet demonstrated.** No assertion of uniqueness is supported
by the evidence below. The burden of proof is on depengine, not on its users.

## Problem statement, independent of the implementation

A user wants the same *tools* across distinct devices but not necessarily the
same *packages, managers, or installation strategies*. Preferences can depend
on OS, distro, hardware, manager availability, and user choice. The user also
wants a consistent way to inspect, update, or remove a tool without remembering
which manager installed the chosen package.

Example supplied by the project owner: prefer `cargo-binstall` on Termux but
compile from source on Arch. On Windows, prefer Scoop, WinGet, or WSL bridging
according to the machine. These are **examples of desired policy**, not proof
that every named path works in the current implementation.

The product hypothesis is therefore **portable tool intent with
host-specific, user-controlled execution policies and source-aware lifecycle
operations**. This is more precise than either "a package manager" or
"a manager of managers". It remains a hypothesis until tested against other
tools in realistic scenarios.

## Confirmed depengine contracts, and their limits

Reviewed against `docs/schema-reference.md`, `docs/architecture.md`,
`docs/support-boundary.md`, ADR-007, ADR-010, and implementation/test names
under `internal/config`, `internal/exec`, and `internal/app` at the baseline.

| Area | What the repository supports | What this does **not** prove |
| --- | --- | --- |
| Method policy | `method_prefer` is an ordered priority prefix; `method_only` is an exclusive ordered selection. `method_order` remains a compatibility name in defaults. | Good defaults on every supported host, or a tangible usability advantage. |
| Host conditions | `when` and `distributions` affect eligibility/specialization without altering the identity-bearing candidate sequence (ADR-007). | Correct behavior in every distro/hardware/WSL configuration. |
| Fallback | The executor attempts eligible methods in order; integrity and ambiguous-source errors can terminate fallback. | That every failed installer can be safely retried with another manager. |
| Explanation | `why` and graph views exist, and have focused tests. | That users can readily predict every side effect or compare with alternatives. |
| Lifecycle | State, selected method, lock projections, observation and removal paths exist. | That arbitrary pre-existing packages are owned, cross-manager-equivalent, or safe to remove. |
| Reproducibility | Lock v2 supports selected *resolved* identities under its documented coverage. | Closure reproducibility or a universal Aqua registry/artifact identity lock. |
| Ownership | ADR-010 defines prospective effects, observations, and claims; preparatory probes exist. | Complete cross-schema admission, safe destructive overlap handling, or universal undo. |
| Extensibility | Recipes, catalog auditing, mise/Aqua delegation exist. | That maintaining all of these layers is cheaper than composing existing tools. |

A candidate can fail before mutation, fail after partial side effects, or
leave an inconclusive observation. Those outcomes must not be collapsed into a
single "try next" state. See `TestExecutorStopsFallbackWhenSourceAddOutcomeIsAmbiguous`,
`TestInstallIntegrityFailureAbortsWithoutFallback`, and the `unknown != absent`
contract in ADR-010. Universal rollback is **not** an existing guarantee.

## Closest alternatives: documented overlap

Sources were read on 2026-11-22. These are **documentation-level findings**;
not comparative installations, benchmarks, or a guarantee about unmentioned
capabilities. "Not established" means not established by the material reviewed,
not unsupported by the other product.

| Alternative | Documented overlapping capabilities | Unresolved relative to depengine |
| --- | --- | --- |
| [metapac](https://github.com/ripytide/metapac) | Declarative TOML package groups, multi-manager sync/clean, per-host enabled backends and groups, hooks, including mise, Cargo, Scoop, WinGet. | Whether one *logical tool* can have per-host alternative manager ordering and safe candidate-by-candidate fallback. |
| [Meta Package Manager / mpm](https://mpm.run/) | Broad cross-manager discovery, installed/outdated/duplicate inventory, install/remove/upgrade, snapshots/restores and manager selectors. | Whether declarative per-tool, conditional choice and controlled fallback match depengine's intended policy. |
| [onepkg](https://pypi.org/project/onepkg/) | One manifest, platform-specific package lists, version locks, update/remove, and documented fallback syntax. | How powerful its fallback rules are and how it treats partial mutations, versions and observed prior installations. |
| [Pk / rspk](https://github.com/vi-is-ramen/rspk) | Detects many managers, resolves cross-ecosystem names, offers a conditional `Needsfile`, automatic priorities, install/upgrade/uninstall and dry-run. | Safe handling of partly completed operations and per-tool lifecycle identity; maturity and behavior require direct tests. |
| [mise](https://mise.jdx.dev/dev-tools/backends/) | Tool backends with version selection, configured precedence and backend-specific locks; Aqua and language package ecosystems. | Its operational boundary differs from system-native managers; the difference is not proof of a market gap. |
| [Ansible `package`](https://docs.ansible.com/projects/ansible/latest/collections/ansible/builtin/package_module.html) | Proxies to an OS manager with install/remove, explicit manager selection and host-aware automation. | Composing multiple ecosystem backends is more verbose, but no like-for-like task comparison was run. |

**Correction to the earlier positioning:** it is false to treat "unified interface
for many package managers" as a differentiator. Also, conditional
cross-platform manifests and even some fallback syntax already exist outside
depengine. Any surviving differentiation must be demonstrated through behavior
and maintenance costs, not terminology.

## Acceptance experiments (required before unfreezing)

All comparisons use the **same requested tools and hosts**, with package names
and prerequisite availability fixed in advance. Run each with depengine and at
least metapac plus the strongest relevant alternative (mpm, onepkg, Pk or
mise+Ansible), not a straw-man shell script. Record command transcripts,
configuration, observations, side effects and maintainership effort. Do not
claim an absent feature merely because it was not found in a README.

### A. Intent and host-specific preference

*Input:* one logical tool on Arch and Termux; one optional Windows case with
WinGet/Scoop. The intended priority differs by host; requested version must
match exactly when specified. Test manager absence and a version available only
on a lower-priority method.

*Measure:* number of independent manifests and manual changes, candidate order
and reason output, chosen package identity and version, actual install result.

*Gate:* the selected method follows explicit user policy without hidden
replacement of a version constraint or unnoticed cross-manager installation.
If another tool achieves the same with equal or lower complexity, record that
honestly.

### B. Lifecycle without remembering the manager

*Input:* a tool installed through one manager, then an update/remove from the
same declaration after a fresh process start; test a verified installation
that predates depengine separately.

*Measure:* whether the manager/package/installation can be identified from
sound evidence, exact version and namespace, correct ownership warning,
reporting and commands required by the user.

*Gate:* no inferred ownership from a binary's name or a separate project
schema. An unknown prior installation is *not* silently adopted or removed.

### C. Preference change, partial failure, and safe fallback

*Input:* first manager unavailable; then first manager fails with no side effects;
then first manager mutates and reports failure or inconclusive observation.
Repeat with a later preference for another manager.

*Measure:* deterministic `why`/plan, skipped vs terminal reasons, actual host
state after the attempt, accidental duplicate installations, safe reuse or
refusal, and recovery information.

*Gate:* attempt the next candidate only when the previous outcome is known
safe for retry. Never claim universal rollback or removal across ownership
boundaries. An explicit, understandable refusal counts as a safe result.

### D. Maintenance and integration cost

*Input:* one publisher changes asset names/version source; one manager changes
output format; one new tool has only an upstream Aqua recipe.

*Measure:* lines/configuration maintained, number of duplicated package facts,
tests touched, recovery/debug time, and upstream changes that can be delegated.

*Gate:* depengine must demonstrate **lower total ongoing maintenance** for the
specific user workflow than a composition of existing tools, not merely less
configuration for a single install.

## Evaluation rubric and decision

No numerical score is defensible yet. For each experiment, record: (1) exact
scenario and host facts, (2) configuration artifacts, (3) transcript/results,
(4) expected vs actual behavior, (5) verified side effects, (6) relative
complexity and security boundaries, and (7) residual uncertainty.

* **Continue, narrowly:** A–C show a reproducible user benefit *not matched*
  by realistic alternatives; D shows tolerable costs. Keep delegation, remove
  redundant responsibilities, and define the smallest support matrix.
* **Reduce/recompose:** alternatives cover most cases, but a small reusable
  policy/orchestration component would still make meaningful improvements.
  Prefer a thin integration rather than another full package universe.
* **Archive as an independent product:** no meaningful advantage remains, or
  credible safety requires maintenance disproportionate to the benefit.
  Preserve source/docs and offer a migration path; this is a valid outcome.

The decision must record contrary evidence. **Do not restart feature delivery
because a roadmap is long, a catalog is growing, or sunk work is substantial.**

## Immediate scope and known unknowns

In scope now: comparative experiments, static analysis, safe fake-adapter
simulations, security fixes with a reproduced failure, and documentation of
bounds. Out of scope: new recipe providers, wider platform/method coverage,
new release sources, refactors to fit an unproven vision, and roadmap expansion.

Open uncertainties include: whether the user experience beats alternatives;
which methods can prove post-failure absence; whether cross-host lock strategy
matches the intended portability; how to distinguish pre-existing tool
presence from depengine-owned installation; and the minimum adapter support
matrix. These are research questions, not permission to add features.

## Reproducible local evidence for this review

Using Go 1.27.4 and vendored dependencies, the following **selected existing
unit tests** passed against `15f77d8a` (no packages installed on the host):

```sh
go test ./internal/config ./internal/exec ./internal/app \
  -run '^(TestExecutorFallback|TestExecutorStopsFallbackWhenSourceAddOutcomeIsAmbiguous|TestExecutorMethodOnlyExcludesDeclaredFallback|TestExecuteUsesSchemaMethodOrderThenConfiguredFallback|TestInstallIntegrityFailureAbortsWithoutFallback|TestBuildWhyReportSelectsFirstRunnable|TestBatchV2ProbeStatesPreserveSerialFallback|TestWhyJSONAuditReportsRecipeProvenanceAndOverrides|TestCandidateSequenceIsHostIndependent)$' \
  -count=1
```

`internal/config` reported **no matching tests** for that exact expression.
These tests provide evidence of selected implementation properties, **not**
real-host success or competitive superiority. At the time of this review no
alternative CLI was installed or run; competitor comparisons above were made
from their primary documentation.

## Addendum 2026-11-27: surviving partial install on a native backend

[Research 042](2026-11-27-gatec-apt-partial-042.md) closes the branch that 033
and 035 could not reproduce. A real Debian package whose `postinst` exits 42
leaves dpkg itself at `iF install ok half-configured`. depengine records the
unknown outcome and refuses the retry (exit 3, maintainer script runs once);
metapac 0.10.3's next `sync` exits 0 with "nothing to install" on that same
residue, and its `clean` also removes base-image packages it never installed;
plain apt repeats the failing configuration. This is the strongest Gate C
evidence so far, on a real non-npm backend. It also exposed depengine's own
dead-end message after `forget`, now replaced with the dpkg state and repair
commands. Gate D is unchanged and still unfavorable to depengine, so the
freeze and decision gate remain in force.

## Addendum 2026-11-27: Gate D measured against metapac 0.10.3

[Research 045](2026-11-27-gate-d-maintenance-045.md) replaces the standing
"unmeasured" status with static counts and change volume at fixed baselines.
depengine maintains 12.4x the production lines, about 2,170x the test lines and
1.6x the manager-backend lines of metapac, while covering more managers and the
state/lock/recovery layer that produced the Gate C advantage. Production
adapter churn is roughly 67x larger. Per-manager parser cost is close and
multi-host intent can be leaner in depengine's schema, but neither offsets the
surface. Gate D is therefore **not met**: the current independent scope does not
demonstrate lower total maintenance. The freeze and ADR-010 gate stay. The
measured evidence supports narrowing toward a thin partial-failure/ownership
layer over existing managers, or archiving the independent product; choosing
between them is a scope decision, not an implementation step. LOC and commit
churn are proxies, and the window compares depengine's initial construction
with a mature project's steady state.

## Addendum 2026-11-23: first comparative probe

[Research 033](2026-11-23-alternative-lifecycle-033.md) installed metapac 0.10.3
and ran it against real npm and pipx in disposable containers, alongside
depengine at `408035e`. It found reproducible differences in ownership tracking,
duplicate refusal, per-host method selection and interrupted-install recovery,
plus counter-evidence: depengine also installs two copies when two logical tools
use different kinds for the same package name. Gate C's surviving-partial-install
branch and Gate D's maintenance cost remain unmeasured, so the freeze and the
decision gate are unchanged.
