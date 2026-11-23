# Delivery 024 — Cross-state ownership is not enforced

> **Superseded for live roots (2026-11-23):** [delivery 030](2026-11-23-cross-state-refusal-030.md)
> adds a per-user host registry that refuses a removal while another live state
> root still tracks the same declared package (real npm, 32/32 checks). This
> document remains the historical reproduction; the durable-ledger limits and
> the temp-cleanup blind spot are recorded in 030.

**Base:** delivery 023, `e4cd921e`. **Date:** 2026-11-22 (America/Recife).
**Scope:** reproducible safety evidence and decision boundary; no production behavior change.

## Decision and observed result

**Cross-state resource ownership is the highest-priority unresolved safety problem within the scenarios currently executable here.** A regression-suite consolidation would miss this failure without adding a new physical-identity scenario. We therefore probed it first.

[Real npm isolation probe](cross-state-024/README.md) and [normalized result](cross-state-024/observed.json) record **30/30 experimental assertions**, including a deliberate demonstration of the missing guarantee. Under two separate `XDG_STATE_HOME` roots pointing to one npm global prefix, state A installs a package, state B records the same package as externally observed, and A successfully removes it. B remains stale. A dry-run in A also would have permitted removal.

The control uses two *separate schema files* with a *shared state root*. Delivery 023's kind+package guard correctly blocks both preview and removal until the alias is explicitly forgotten. **The boundary is the state namespace, not the schema file.**

## Why no narrow production fix was applied

`internal/state.LockMutationsContext` already serializes cooperating CLI processes through a per-user host lock across different state roots. Serialization is not ownership arbitration; the lock contains no claims. `internal/state.ClaimLedger` deliberately does not persist its claims and is not consulted by mutation paths. `State.SchemaPath` records the last schema writer, not a list of interested schemas. Independent state roots are not generally discoverable from the current state.

Adding another check over `state.Tools` in the current process would be ineffective. Scanning directories for `state.json` would miss arbitrary `XDG_STATE_HOME`, other OS users, divergent hosts/prefixes and stale/offline states, giving false assurances. Treating a physical package as owned because one state claims it would also be unsafe. These shortcuts would conflict with the evidence requirements in ADR-010.

## Required design gate before modifying ownership admission

1. **Define physical resource identity and scope per adapter** (e.g. npm prefix + normalized package identity), with explicit `unknown` results. A method/package string alone is a collision hint, not proof of disjointness.
2. **Provide a durable host-level claim/interest ledger** and an operation protocol that coordinates it with each state file and write-ahead journals under a stable cross-root lock. The design must specify crash boundaries, cleanup, replay, stale claims and revalidation against the actual manager.
3. **Migrate or quarantine legacy/unmarked state conservatively**; never infer cross-state exclusivity from a missing ledger record. Do not interpret `observed_only` as ownership, but recognize it as another tracked interest that may be affected by removal.
4. **Apply admission to install, remove, upgrade, undo, automatic prerequisite cleanup and recovery**, not just the visible `remove` command; include direct executor callers or state their exclusion explicitly.
5. **Require a before/after executable acceptance matrix**: independent states with shared prefix (currently unsafe), separate schemas in one state (currently blocked), disjoint prefixes (must not be falsely blocked), interrupted transactions, external modifications, legacy state and method aliases.

Until the design is proven, **do not claim cross-state removal safety**. Operator workaround: use one canonical `XDG_STATE_HOME` for configurations that share physical manager namespaces and inspect inventory/other states before destructive actions. This does not protect against unmanaged external programs or unmodelled physical aliases.

## Decision on scope

No production code was changed in 024: the minimal safe patch is not obvious, and a fabricated partial solution would be riskier than documenting the gap. Prioritize ADR-010 protocol and a controlled implementation slice before new features or a generic suite cleanup. The product-first direction and feature freeze remain intact.
