# Plan: global resource effects and cross-schema ownership

Status: **Design only / implementation gated** (2026-11-18)
Architecture: `docs/design/adr-010-global-resource-effects-and-claims.md`.
Tracking: `dep-vd0`, `dep-fv6`, `dep-xfg`, `dep-1xv`; do not close these based
on design alone.

## Objective and explicit limits

Enable multiple independent schemas to share the same host without silently
replacing, relabeling or removing installations used by another schema. Keep
per-schema lock v2 independent from the host ledger. No implementation,
`state v5` migration, new CLI flag or API break is authorized by this plan.

**Relevant existing evidence:**

| Contract | Where verified in this snapshot |
| --- | --- |
| Facts and `when` | `internal/config/condition.go` (`Match`, `Mismatch`) |
| Conditional `requires` | `internal/config/model.go` (`EffectiveRequires`) |
| Host-specific distributions | `internal/config/specialize.go` (`SpecializeDistribution`), ADR-007 |
| Plan/lock projection | ADR-005, `internal/exec/resolution.go`, `internal/exec/lock_resolution.go` |
| Nine method gates | `internal/exec/execute.go` (`attemptMethod`), `internal/exec/attempt.go` |
| Separate native batching | `internal/exec/batch.go` (`identifyBatchCandidates`) |
| Existing observation evidence | `internal/plan/verification.go`, `internal/httpdownload/observe_integrity.go` |
| Non-operational claims planner | `internal/state/claims.go` |
| Durable v5, WAL and resources | `internal/state/state.go`, ADR-002 |
| Per-schema lock transactions | `internal/lock/transaction.go` |
| Existing multi-schema notes | `.dev/reports/2026-11-18_global-claims-design.md`, `.dev/reports/2026-11-18_http-physical-resource-evidence.md` |

## Invariant matrix (testable, not yet implemented)

Each item is a future acceptance condition. `Outcome` describes **required**
behaviour, not an assertion about the current CLI.

| ID | Scenario / invariant | Required outcome | Future verification |
| --- | --- | --- | --- |
| GRA-01 | Two schemas, same physical slot, different resolved target | Reject second mutation before first effect | Two-schema hermetic integration |
| GRA-02 | Two schemas, same slot, **same** verified target | Share independent claims; no redundant install | Claims state-machine property test |
| GRA-03 | `rust` versus `rustup` use different logical names but collide at proved slot | Conflict detected by resource evidence, not name | Cross-provider contract fixture |
| GRA-04 | Same logical name, provably different namespaces/resources | Do not falsely merge or conflict | User/system/container fixture |
| GRA-05 | Adapter returns empty/missing resource set | Treat as unknown, not disjoint or empty write-set | Prospective effects contract test |
| GRA-06 | `Observe` says Unknown or Broken / inaccessible directory | No destructive action or inferred absence | Probe fault injection |
| GRA-07 | Existing raw artifact is equal by checksum but ownership unknown | No automatic project ownership or uninstall grant | Legacy/adoption test |
| GRA-08 | No match / multiple matches for `distributions` | Skip or hard error per existing semantics, before effects | Config specialization tests |
| GRA-09 | Same schema on glibc vs musl hosts | Identical candidate sequence and key; different supported effective targets | ADR-007 invariance and lock fixtures |
| GRA-10 | Fact changes after lazy prerequisite/source installation | Recheck affected conditions; abort/replan if target/effects differ | Fake platform facts transition |
| GRA-11 | Fallback native → GitHub/HTTP after failure | Recompute envelope and permission; no inherited authorization | Two-adapter failure injection |
| GRA-12 | Hook/source setup may mutate before main adapter install | Must admit before **first** effect or refuse | Hook spy / no-effect assertion |
| GRA-13 | Native batch contains one unsafe/conflicted member | Never partially bypass admission; use admitted serial path or refuse | Batch mixed-claims fixture |
| GRA-14 | Two processes use distinct locks for same resource | Serialize observe→admit→mutate→confirm | Multi-process barrier test |
| GRA-15 | Lock-sets expand at runtime | No lock-order inversion; abort/replan or broaden guard | Controlled deadlock scheduler |
| GRA-16 | Concurrent external manager changes files after plan | Reobserve before destructive step; refuse on changed evidence; acknowledge residual race | External mutation fixture |
| GRA-17 | Process terminates after mutation but before persistence | Pending WAL recoverable, no confirmed false claim | Kill/restart at each boundary |
| GRA-18 | Two projects claim one resource; A removes its request | Release only A's claim; preserve installation for B | Remove/last-claim test |
| GRA-19 | Last claim released, but depengine ownership not proven | No physical uninstall | Foreign installation fixture |
| GRA-20 | Snapshot A predates installing B | `undo A` never removes B or restores ghost records | Undo interleaving fixture |
| GRA-21 | V5 records have singular `SchemaPath` and sticky root boolean | Preserve legacy-unassigned; never infer old owner | Migration golden/corrupt state tests |
| GRA-22 | Equivalent plans/ledgers inserted in different orders | Same decisions and stable diagnostics; no stale indexes | Property / permutation / race tests |

### Additional adversarial scenarios

| Dimension pair or interaction | Cases to include | Motivation |
| --- | --- | --- |
| `when` × facts | OS/arch/libc, unknown WSL/container, distro version min/max | Unknown cannot be treated as a free ownership namespace |
| Specialization × lock | One distribution, ambiguous distributions, changed digest after resolution | No silent re-resolution of frozen target |
| Method × effect class | Native package, direct HTTP file, archive, installer, language manager, container, arbitrary hook | Distinguish exact, bounded and unknown footprint |
| Scope × alias | Symlink parent, hardlink, mount alias, case-folding, user/system, container namespaces | Canonical path != complete physical overlap proof |
| Lifecycle × ownership | Install, already, upgrade, remove, `remove --all`, undo, interrupted recovery | Prevent bypass via another entry point |
| Fallback × preparation | Sources retained/reverted, lazy requires, hook with unknown effects, post-hook failure | Respect ADR-002 WAL and compensation boundaries |
| Concurrent actor × resource | Two schema locks, two processes, external manager | Host serialization is not identical to manager atomicity |

Test technique: deterministic property tests for the core decision table;
pairwise covering arrays for mostly independent facts; targeted higher-order
cases for facts × fallback × preinstall × scope; per-adapter contract suites;
and process-level fault injection at persisted boundaries. A complete
Cartesian-product test matrix is neither necessary nor a useful safety proof.

## Implementation phases and release gates

### Phase 0 — establish design and observable coverage (this delivery)

- [x] Reconcile ADR-002/005/007, runtime contracts, ledger prototype and v5.
- [x] Define resource/effects/claims vocabulary and explicit uncertainty.
- [x] Define invariants and cross-adapter/fact/lifecycle test matrix.
- [ ] Review open policy decisions with maintainers before any behaviour change.

Exit: ADR reviewed; test matrix agreed; no runtime behaviour altered.

### Phase 1 — pure prospective effect envelopes

- [x] Prototype an **internal**, read-only effects inventory for one validated
  resolved candidate and operation context; no `AdapterV2` changes.
  **Checkpoint:** all effects remain `unknown`; not yet a trusted classifier.
- [ ] Emit `exact`, `bounded` or `unknown` with clear evidence, including
  preinstall hooks, source setup, method prerequisites and fallback targets.
- [x] Add **partial, prospective** raw HTTP file-slot target evidence for a
  concrete single-artifact install with an existing explicit install root.
  Still `unknown`: not a complete effect set, no runtime admission, and no
  target when paths cannot be identified safely. See ADR-010 checkpoint.
- [x] Test conservative defaults, implicit adapter mutation, lifecycle coverage,
  unknown dominance and refusal of malformed plans.
- [ ] Add provider contract tests for absent HTTP targets, packages with
  install scripts, archives, mutable registries and `PATH` probes.
- [ ] Preserve ADR-007 candidate identity, ADR-005 single resolution and
  version/digest pin semantics.

Exit: each supported method can produce an honest envelope; unsupported
methods return **unknown**. No enforcement or claim persistence. The current
checkpoint is only the unclassified effect inventory, **not** Phase 1 exit.

### Phase 2 — host namespace, overlap and pure admission

- [x] Introduce a pure, conservative target/envelope overlap diagnostic: identical nonempty target keys yield `same`, otherwise `unknown`; reserve `disjoint` until authoritative separation evidence exists. This is **not** the Phase 2 acceptance gate.
- [x] Add an optional **host-read-only** positive alias probe for existing or absent raw file slots: symlinked/bind-mounted parent directory identity and hardlinks can prove a collision at observation time; never infer `disjoint` or ownership. No executor caller or host lock yet.
- [x] Add an optional positive alias probe for **existing manager state-root objects** (file or directory). Same inode yields `same` at observation time, otherwise `unknown`; no manager emits the namespace key yet, and this does not prove complete manager confinement.
- [ ] Define canonical host/scope/resource keys and cross-kind overlaps.
- [ ] Formalize project identity for rename/copy and dual installs.
- [ ] Make `PlanInstallationClaim`/successor accept effect envelopes, detected
  legacy-unassigned resources and full existing ledger integrity checks.
- [x] Build reusable validated indexes by canonical resource, with stable
  diagnostic ordering and no allocations proportional to *all* schemas on
  each query when avoidable. `LoadClaimLedger`/`ClaimLedger.Plan` validate the
  whole ledger once, order diagnostics canonically (GRA-22 locally) and avoid
  per-query work proportional to unrelated schemas. See the ADR-010 index
  checkpoint. Envelope ingestion is still open in the item above; a damaged
  ledger remains a hard error.

Exit: acceptance matrix GRA-01..GRA-11 and GRA-22 passes in hermetic tests.

### Phase 3 — transaction and recovery simulation

- [ ] Prove lock order with schema lock, host guards, manager locks, state
  writer and WAL locks; acquire a canonical sorted set without inversions.
- [ ] Reobserve and revalidate facts/target/write-set inside the host guard;
  restart when the set changes rather than incrementally lock unsafely.
- [ ] Model pending/confirmed/recovering claim transitions with crash points
  before and after external mutations. Do not persist a confirmed claim until
  verified.
- [ ] Simulate conflicting CLI writers with **different schema locks**; test
  external interference and blocked recovery.

Exit: GRA-12..GRA-17 pass, including forced kill/restart. No host mutations
on an unadmitted claim.

### Phase 4 — persist an opt-in shadow ledger and migrate safely

- [ ] Specify an on-disk version and recovery rules; preserve existing
  `OwnedResources` and older WAL readers without invented owners.
- [ ] Represent preexisting v5 records as legacy-unassigned; design an
  explicit, independently verified adoption flow.
- [ ] Run shadow decisions and compare with existing outcomes without
  granting ownership or automatically mutating contested resources.
- [ ] Prove checksum, atomic write/recovery and migration rollback/downgrade
  policy before any format bump.

Exit: GRA-07, GRA-17, GRA-19 and GRA-21 pass against fixtures; no false
ownership assigned after restore or migration.

### Phase 5 — controlled enforcement for all lifecycle paths

- [ ] Gate the **first side effect**, including hooks/sources/prerequisites,
  then serial install, native batch, fallback and upgrade.
- [ ] Separate project claim release from physical cleanup in remove and
  undo; distinguish external install and source/preparation ownership.
- [ ] Surface reasons in human and JSON reports, inspect/dry-run/audit.
- [ ] Roll out with explicit compatibility policy and adapter-by-adapter
  safety certification; no automatic broad exemption for arbitrary code.

Exit: GRA-01..GRA-22 pass for certified adapters and whole-CLI fault paths.

### Phase 6 — integration and performance gates

- [ ] Measure 1/10/100 schemas on cold/warm lookups, persisted ledger size,
  p95 admission latency, cross-process contention, and full reconciliation;
  compare to the existing pure-planner baseline (~0.74/6.9/65 µs for
  1/10/100 claims, **not** a host-level benchmark).
- [ ] Run `go build ./...`, `go vet ./...`, focused then full `go test -race`
  with captured exit status; Docker integration where available; Windows,
  macOS and musl tests for namespace semantics.
- [ ] Failure injections: lock contention, cancellation, hard kill, corrupt
  ledger, symlink changes, inaccessible manager inventory and incomplete WAL.

Exit: recorded benchmarks, correctness tests and compatibility policy. No
performance claim without measured full end-to-end data.

## Stop conditions and explicitly unresolved policy

Do not enable global mutations based on this plan if any of these remain:

- A method can mutate before admission, especially in the native batch path
  or preinstall hooks.
- Unknown effect footprints are treated as empty.
- A proposed physical identity is synthesized only from tool name, URL or
  `schema_path` without host evidence.
- Different schema locks can execute conflicting physical transactions
  concurrently, or host/manager/state lock order is not proven.
- Restart can mark an unverified effect as confirmed ownership.
- Another project's claim can be implicitly released by `remove` or `undo`.

Policy choices to settle first: exact project identity and lifecycle; cross-
provider resource alias and scope rules; bounded/unknown effect override
policy; transaction lock hierarchy and crash semantics; state-format migration
and explicit legacy adoption. Track them as subissues of `dep-vd0` when they
become independent implementation deliverables, not as ad hoc code changes.
