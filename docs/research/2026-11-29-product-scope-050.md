# Decision 050 — reduce and recompose depengine

Date: 2026-11-29. Baseline: `1eb4149`. Revises the scope of
[decision 014](2026-11-22-product-direction-014.md), not its policy-first purpose.
Status: incremental reduction trial; no claim that Gate D is met.

## Why

[Investigation 045](2026-11-27-gate-d-maintenance-045.md) finds the current
maintenance surface unacceptable under Gate D. Backend code alone does not
account for the difference with metapac. The real partial-install experiments
(including [042](2026-11-27-gatec-apt-partial-042.md)) nevertheless justify
retaining a conservative policy/safety layer. Neither immediate archival nor
continuation of the full universal engine follows from this evidence.

## Responsibility boundary

Keep logical tools, conditional method eligibility, explicit preference,
explanation, recorded actual method, verified removal and stopping on unknown
mutation. Preserve existing contracts for version constraints, foreign ownership
and safe fallback. Prefer refusing ambiguous operations over adding universal
arbitration. Do not build the ADR-010 global claim ledger during this trial.

Delegate distribution, installation, upstream verification and runtime handling
where possible to existing native and specialist managers. Use the existing
`asdf` method with `backend = "aqua"` for suitable mise-managed tools; do not
build another Aqua registry, installer or activation manager. The operator
remains responsible for activation and upstream trust settings. An exact mise
version can be represented by a v2 immutable version identity, but is not a
registry snapshot, checksum pin or dependency lock.

Maintain existing adapters and recipes, but freeze expansion. The current 47
recipes have three direct-distribution exceptions: golang (publisher release
metadata and checksum), kubectl (platform-specific checksums) and nvim
(GitHub archives/AppImage and entrypoints). Retain them until a replacement is
shown to meet the required coverage, trust and lifecycle policy. Do not convert
recipes or remove adapters merely to reduce a line count. Review each exception
against actual operator use and the cost of keeping it.

## Lock retirement sequence

1. Stop generating v1 from `update`: whole-schema update writes a complete v2
   projection; profiled update requires a readable v2 input. No partial v2 lock.
2. Design the replacement for v1 install bootstrap and reached-candidate pins.
   Prove durable identity before effects, no resolution of unreached candidates,
   safe fallback and correct frozen coverage. Do not force eager whole-schema
   resolution or manufacture a complete v2 projection from a partial install.
3. Switch the install writer only after that replacement passes regression and
   disposable lifecycle tests. Retain reading and replay of existing v1 locks.
4. Designate an incompatible release and deprecation window before removing the
   v1 reader, validation and application paths. Release and dates are not yet
   decided. Keep explicit whole-schema migration documented and tested.

## Review and stop conditions

Use a bounded maintenance trial, not a rewrite. Proposed initial review window:
30 days with a four-hour weekly maintenance budget, subject to owner confirmation.
Record actual maintenance time, defects, release/check costs, supported workflows,
code surface removed and any safety regressions. Prioritize the owner's Debian/
Mint, Arch, Termux and Windows workflows with compatible disposable runners;
other existing support claims are not silently withdrawn. No runner means an
unverified workflow, not a pass.

Recheck Gate C using the failure/ownership cases in the existing research and
Gate D using measured effort, not LOC alone. Continue only if the reduced
surface preserves a useful policy/safety advantage and fits the agreed budget.
If it cannot, document migration to existing managers and archive the independent
product. Do not expand capabilities to justify continuation. A maintenance budget
and support-matrix retirement require explicit owner approval before enforcement.

## First delivery

Remove the legacy `update` branch and its legacy-only presentation. Verify the
migration and rejection paths, and exercise full/profile update, frozen install,
idempotency and removal using the existing mise/Aqua adapter with an isolated
command double. That test verifies depengine's delegation and bookkeeping only;
real upstream registry, signature, artifact and platform verification remain open.

## Second delivery: isolate the remaining legacy writer

A regenerated v2 envelope no longer carries non-authoritative v1 `ToolPin`
rows. Existing v2 files remain readable, and ordinary install does not rewrite
them. Full and profile updates preserve the authoritative projection and its
integrity carry-forward rules, not opaque legacy fields. The `--prune` flag now
reports obsolete names rather than choosing a separate persistence policy.
`MergeLegacyV1` refuses every non-v1 input; the legacy writer cannot construct a
hybrid v2 document.

The remaining writer cannot be replaced by simply projecting the current
candidate into `depengine.lock`. `plan.LockDocument.Validate` requires one
entry per logical tool, `EntryForPlan` binds the selected candidate, and frozen
validation requires install-closure coverage. A lazy install can safely reach
several candidates for a tool, and `--only`/`--profile` or a failed run may never
reach other tools. Publishing such a document as a normal v2 lock would either
prevent safe fallback or misrepresent completeness. Eager `update` inside
`install` would also change selection and availability semantics.

For the reduction trial, prefer **one authoritative project-lock writer** over
adding a second projection format, draft flag, candidate cache or sidecar
ledger. The proposed end-state is explicit `update` for reproducibility and a
separate non-frozen policy execution contract for installs without a lock. The
latter would preserve existing pre-effect and recovery barriers, but must not
claim the cross-run pinning guarantees of v1. Before switching, determine
whether unlocked installs must persist resolved identity in the existing local
state, whether mutable selectors must require an explicit lock, and how tracked
versions are protected from unintended replacement. Exercise safe fallback,
interrupted hooks/installers, repeated installs, catalog identity changes,
partial selections and concurrent writes. Do not expand the state format or
remove the v1 writer until those contracts are agreed and demonstrated.

This delivery narrows the legacy boundary but does not retire install bootstrap
or change frozen compatibility. The unresolved product trade-off is whether
automatic shared pins on unlocked installs justify their maintenance cost.


## Third delivery: explicit lock generation

Adopt the policy/reproducibility separation for the reduction trial. `update`
is the only CLI writer of project lockfiles. `install` without a lock reaches
candidates lazily and executes their resolved intent without publishing shared
pins. Existing v1 locks apply their available pins read-only. Invalid existing
locks and catalog digest mismatches fail closed. Existing v2/frozen replay is
unchanged. A transaction sidecar still serializes install with update.

This deliberately retires automatic cross-run pinning for unlocked installs;
unversioned registry requests may be resolved by the selected manager instead
of a separate pre-effect version query. Existing local mutation markers,
source rollback and recovery fences remain in use. No new state or lock format
is introduced. Non-frozen installs without a current v2 lock refuse implicit
replacement of drifted targets; missing targets may be installed under current
policy. Explicit update and upgrade are the replacement workflow. Frozen v1
inputs remain supported for the documented compatibility window, which is not
yet scheduled. The old v1 resolver/merge helpers have no CLI callers.

Disposable command-double tests validate the policy path, not upstream manager
integrity or the real Mint stress matrix. Do not claim full reproducibility of
unlocked installs or expand support on this basis.


## Fourth delivery: remove obsolete v1 resolution and merge

The unused eager resolver, merge helper and associated transient fields have
been removed. V1 is a read/application compatibility boundary; tests use
explicit historical pins and verify the existing hash encodings. The v2
resolver and policy executor remain unchanged. The declarative engine
(including native package overrides, method preferences, conditions and safe
fallback) remains the product boundary: mise/Aqua is a preferred delegate
for portable tools and runtimes, not a replacement for native-manager policy.

The reader retirement still requires a designated incompatible release and
a documented deprecation window. Real disposable-host validation remains
open.
