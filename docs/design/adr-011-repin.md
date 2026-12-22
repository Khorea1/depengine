# ADR-011: Repin — assisted acceptance of declaration drift without re-resolution

Status: **Accepted and implemented** 2026-12-22 (`depengine update --repin`).
Ratified sequencing: repin as a product before the Lua A0/B0 proofs
(`dep-1a5`), because A0 without repin measures the wrong contract. Tracking:
`dep-1a5.1`. Related: `dep-vz3.5` (lock v1 retirement window postponed the
same day), `dep-drc` (delegation stays draft).

## Problem

`update` is the only lock writer, and it re-resolves mutable selectors
(latest, branch, tag, container tag, unversioned ecosystem packages). Frozen
installs refuse intent drift: `methods_hash`, `source_hash` and
`recipe_digest` bind the lock to the declaration that produced it.

That leaves no middle path when a declaration change does not change the
resolved identity — a catalog recipe edit, a fallback candidate added behind
the selected one, a method relabel, a source declaration change. Accepting
the change today means a full update, which may silently move pins to newer
versions as a side effect of an unrelated edit. The operator cannot say
"same pins, new declaration" and have that acceptance recorded.

## Decision

`depengine update --repin` rebinds intent metadata to the current
declaration while keeping every pinned identity byte-identical:

- **Surface.** A flag on the only lock writer, not a new command (`lock` is
  already an alias of `update`). Whole-schema only; `--profile` and
  `--prune` do not combine. `--dry-run` previews, `--format json` reports
  `repin: true` and the per-tool metadata classes rebound (`methods`,
  `sources`, `recipe_digest`, `retention`).
- **No resolution.** Repin probes no adapter, syncs no index and touches no
  network. Mutable selectors are never re-resolved; the stored concrete
  identity is the contract.
- **Proof of non-contradiction.** For each pinned tool, static candidate
  selection (`exec.StaticLockCandidate`) must still select the pinned
  candidate kind, and the unresolved declaration intent must state no
  literal that contradicts the pin (`plan.VerifyLockIntent`): requested
  version intent, package/source/registry, exact version/revision/digest,
  artifact identity (URL templates match the concrete URL resolution baked
  from them) and literal checksums. Fields only resolution can fill are
  empty in the intent and contradict nothing.
- **Acceptance, recorded.** Declaration detail behind the selected
  candidate — fallbacks, hooks, ordering — is not proven equivalent. It is
  what the operator accepts by running the command; the refreshed
  `retention_hash` binds the pin to the accepted declaration, so a later
  profile update retains it only against that declaration.
- **All-or-nothing.** Coverage must match exactly (no added, removed,
  newly-applicable or newly-excluded tools), the recorded Android target
  evidence must still hold, and any refusal leaves the lock byte-identical
  and names a full update as the alternative. The legacy v1 pin payload in
  a v2 envelope is dropped, as a resolving update drops it.
- **Lock v1 is never repinned.** It stays compatibility-only; repin must
  not extend its selector model. A v1 lock migrates through a whole-schema
  resolving update, as before.
- **Concurrency.** Repin holds the same host mutation guard and per-lock
  transaction as a resolving update, and writes through the same atomic
  save. A no-drift repin writes nothing.

## Limits, stated plainly

- Availability is not probed, so a pinned fallback behind a statically
  applicable but unavailable candidate refuses instead of guessing. A full
  update remains the path there.
- Non-contradiction is not equivalence. Removing a registry declaration,
  for example, leaves the pinned registry in force; the retention drift in
  the report is the visible record of that acceptance. Operators who want
  the declaration re-derived from scratch run a full update.
- Repin does not move pins. Wanting newer versions is a resolving update,
  deliberately a separate, visible operation.

## Consequences

Catalog and declaration maintenance no longer forces pin churn: recipe
edits and fallback changes can land with frozen installs green and pins
provably unchanged. The A0 proof can now measure the TOML contract
including its acceptance path, instead of a contract where every
declaration edit is a re-resolution.
