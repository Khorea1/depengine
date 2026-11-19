# Global claim coordination: incremental design note

## Current evidence (snapshot 7816f69 + local changes)

- `internal/state/state.go` v5 stores one `SchemaPath`, one `Tools[name]` record, and a sticky boolean `RootRequested`.
- `internal/exec/state.go` writes successful `already`/`installed` results over `Tools[name]` and resets the singular `SchemaPath` on each run. This is not a per-project ownership ledger.
- `internal/app/undo.go` compares global tool names to snapshots. Before the current patch it unconditionally restored `snapshot.Tools` after removal, resurrecting records removed independently.
- Lock v2 belongs to a schema; independent locks cannot arbitrate a shared physical target. File locks introduced for lock update/install serialize the *same lockfile*, not different project locks or physical operations.

## Model proposed for dep-vd0 (NOT YET IMPLEMENTED)

1. Keep portable per-schema lock v2 and host-local installation state distinct. The lock specifies desired immutable identity, not a host ownership grant.
2. Introduce host-local *claims* (`schema identity`, `tool key`, `desired resolved identity`, `scope`, `resource keys`, `lifecycle status`) and physical resource identities (`manager/provider`, `package`, `scope`, and paths/capabilities when observable). These are **not** interchangeable with tool display names. Evaluate Rust and rustup by the actual supplied executables/paths and manager ownership; neither identical names nor distinct names alone prove a physical conflict.
3. Declare resources shared only when the resolved identity and install semantics are compatible. A conflict, incomplete observation, or legacy-unassigned state blocks replacement/removal; report the claimant(s) and resource(s). Releasing the last claim is necessary but not sufficient to remove a resource: verify depengine ownership and current host identity.
4. Migrate v5 conservatively: existing `Tools` entries become *legacy unassigned* and remain observable; don't backfill a project ID from the singular `SchemaPath`. Adoption must be an explicit, evidence-backed operation. Design a state format revision only after defining recovery and rollback semantics.
5. Add OS-backed synchronization for the complete observe → decide → mutate → persist transaction over global resource keys. Establish lock ordering relative to existing per-schema lock transactions to avoid deadlock; lock independence does not imply safe shared host mutations.
6. Distinguish `remove` of a claim (desired-state change) from physical uninstall, and make `undo` operate on claim deltas, never whole-host snapshots. Audit, dry-run and JSON reports should explain any denied transition.

## Next verifications

- Hermetic adapters: (a) same logical name requested by A/B with different versions, (b) distinct names `rust`/`rustup` pointing to same observed physical resource, (c) independent identities with no conflict, (d) missing/ambiguous inventories.
- Crash and concurrency cases for simultaneous update/install/remove of the same shared resource via **distinct** lockfiles; preserve WAL invariants.
- Benchmarks using 1, 10 and 100 schemas with repeated claims, tracking state size, lookup and reconciliation cost.

## Safety mitigation in this delivery

- `undo` now refuses clearly stale or cross-schema snapshots **before** entering adapters, while preserving first-install compatibility; this is not a complete ownership check.
- `mergeUndoTools` only drops successfully removed additions, so deleted entries aren't resurrected.
- `dep-xfg` remains open for full claim semantics, `remove` and `remove --all`. `dep-vd0` remains open for the ledger, identity model, migration and benchmarks.
