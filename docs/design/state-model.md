# State model

This is the normative model for desired-state reconciliation and durable ownership. It names existing boundaries; it does not define new state or persistence formats. See [schema reference](../schema-reference.md), [support boundary](../support-boundary.md), and the linked ADRs for format and operational details.

## Conceptual pipeline

```text
schema + manifest
    ↓
declared intent
    ↓
resolved install plan
    ↓
lock projection
    ↓
prepared sources / prerequisites
    ↓
observed machine state
    ↓
recorded ownership / installed state
```

This is an order of authority, not a requirement that every command materialize every stage. `status`, `why`, `remove`, and `update` use the applicable subset. Configuration merges project schema and manifest according to the [schema contract](../schema-reference.md); explicit project values win field conflicts, while parser-added platform defaults follow candidate-aware merge rules.

## Invariant matrix

| Boundary | Invariant | Readers | Producer or mutator | If the invariant fails |
|---|---|---|---|---|
| Declared intent | Normalized user intent; construction does not probe or mutate the host. | Planner, executor, explain | Configuration and planner | Reject before candidate resolution. |
| Resolved plan | Adapter resolution enriches allowed concrete identity but preserves candidate and stable intent; `ValidateResolution` checks this boundary. | Observation, execution, lock, report | Adapter `ResolvePlan`, validated by `internal/plan` | Reject the candidate; do not observe or execute a rewritten intent. |
| Lock projection | Immutable identity and requested intent are checked for the covered tool set; v2 universal projection is all-or-nothing. Lock coverage is limited to its supported closure and adapter resolution guarantees. | Install, upgrade, update | Lock projection from resolved plans | Fail closed on missing coverage or mismatch; legacy v1 retains only its documented method-specific guarantees. |
| Preparation (state-tracked execution) | Persist the write-ahead journal before each host mutation; retain exact plan and ownership evidence for recovery. | Executor and recovery | Locked `internal/state` transaction APIs | Block on ambiguous outcomes; never infer that an in-flight mutation did not happen. |
| Observation | Read-only report of presence and only authoritative known identity fields for the resolved target. Ecosystem checks may probe the package-manager executable for runtime availability; installed tool identity comes from that manager’s version metadata or install target, not the tool executable. | Reconciliation, status, remove, upgrade | Adapter `Observe` | Invalid observations become `broken`; insufficient authoritative evidence remains `unknown`. |
| Reconciled verification | `plan.Reconcile` distinguishes all five states below; presence alone is not proof of desired identity. | Executor and command workflows | `internal/plan` | Apply the operation-specific policy; destructive operations fail closed for `unknown` or `broken`. |
| Recorded state / ownership (state-tracked execution) | Persist only completed or evidence-backed transitions; resource ownership and references govern cleanup, not inferred host presence. | Status, remove, recovery, reports | `internal/state` under its lock | Persistence/recovery failure leaves the run incomplete and prevents unsafe cleanup. |

## Reconciliation states

`internal/plan/verification.go` (`Reconcile`) is authoritative:

- **`satisfied`**: target is present and every desired identity field is authoritatively known and equal.
- **`absent`**: the adapter authoritatively reports no target. This is not equivalent to an uncertain probe.
- **`drifted`**: target is present and at least one known identity field differs; known drift takes precedence over other unverifiable fields.
- **`unknown`**: presence cannot be established, or a present target lacks authoritative values for one or more desired identity fields, with no known mismatch.
- **`broken`**: desired identity, presence value, observation field set, or verification probe is invalid or failed.

A missing known field is not an empty value: `KnownFields` determines which reported values are authoritative. The support boundary describes command-specific behavior; notably, remove and undo stop on `drifted`/`unknown`/`broken` (a projected removal identity that no longer matches the host could target another version or package), upgrade stops on `unknown`/`broken`, and proven absence can release tracked ownership without invoking a remover.

## Adapter verification after install

After `InstallResolved` succeeds, the executor verifies the same effective resolved target with the method's existing `EffectVerify` observation projection before it finalizes installed state or runs post-install hooks. Only `satisfied` completes the install. `absent`, `drifted`, `unknown`, `broken`, or an observation error fails the candidate terminally: no fallback, retry, rollback, further post-install hooks, or state adoption. If a preparation WAL is active, it remains unresolved in `Committing`; absence after a successful command is not proof that mutation did not occur. Without a transaction, the failure report may note that external effects remain. Adapter-error reconciliation is a separate path and is unchanged. Android cached-APK verification limitations and immutable-native replay remain unchanged.

## Authority and precedence

1. The merged schema and manifest define requested intent; explicit project values win field conflicts under the configuration contract. Parser-added platform defaults are not unconditional constraints and are preserved across layers only for matching candidates.
2. A candidate resolver may enrich concrete version, revision, digest, source, or artifact identity, but may not redefine stable intent (`ADR-005`).
3. A lock constrains that resolution only where its immutable entry and coverage are available; it also detects requested-intent and resolved-identity drift (`ADR-001`).
4. Observation describes the host and does not rewrite desired identity.
5. Persisted state records depengine's proven install and ownership transitions. It is not an assertion of absolute machine truth; ownership evidence governs depengine cleanup (`ADR-002`).

## Preparation, ambiguity, and failure domains

In state-tracked execution, preparation and candidate commit use a write-ahead journal. The journal records an applying/committing boundary before host mutation; recovery may finalize a commit only when reconciliation proves `satisfied`. An ambiguous external outcome remains blocked until explicit evidence resolves it. Do not replay commit or rollback mutations merely because a process restarted. Ownership is finalized with the commit. Removing a tool releases its resource references but retains package sources and prerequisites.

State-tracked upgrades pass the discovery-time `ToolState` into the required
`ExecuteResolvedUpgradeCandidate` API. At API entry it deep-clones the snapshot
config before initialization, recovery, or prerequisite execution can mutate
shared input. Under the state lock, the executor deep-compares it with current
durable state before creating replacement WAL or crossing the removal
boundary; stale or missing state fails closed. `config.FindMethodCandidate`
looks up the previous schema candidate by its persisted method kind and label.
The WAL stores the previous tracked state, exact immutable replacement target,
and resource-use claims before removal. The executor journals removal and
installation boundaries before those mutations, then verifies the exact target.
Installed `ToolState`, release of the old dependent resource claims, new
replacement ownership claims, preparation completion, and the `Installed`
phase are persisted together while the replacement WAL remains active.

An existing `removing` or `installing` phase blocks automatic recovery of
the entire replacement set, including journals from older releases. A manager
may leave a child running or remove its package after a script changes the
host. Neither presence nor absence establishes that execution has stopped.
Inspect the process tree, package inventory and script effects. Stop if the
outcome remains uncertain. Once safe to repeat the interrupted step, run
`depengine install --resume-replacement TOOL` with the original schema and
matching v2 lock. Restore the original lock if necessary. The CLI requires
an immutable pin matching the journal. This invocation may reconcile or retry
only that replacement, including its linked preparation and scheduled hooks.
It skips the normal graph. Permission is never stored. A second interruption
in either phase requires a fresh decision.

In `removed`, the installer has not entered. If the desired package appears
in this gap, recovery blocks even on an exact version match. Writing an
installation boundary after observing the package would falsely claim an
external install. Preserve the journal and investigate who owns the target.

Recovery independently observes old and desired identities and
resumes only a phase justified by those observations; unknown, broken,
conflicting, or ambiguous states block. For legacy transactions, resource
claims may be recovered from a matching preparation plan; if required claims
cannot be established, recovery fails closed. The after-upgrade hook is marked
`PostHookRunning` before execution. The postinstall-completion flag and WAL
removal are saved atomically, including when the hook reports failure; a
restart in `PostHookRunning` blocks rather than replaying an arbitrary hook
whose outcome is unknown. A post-hook error leaves the new
installation committed and does not trigger compensating removal.

State-tracked installs, including those with preparation journals, persist an
installer-entry boundary in `install_attempts` before the first before-install
hook that can run, and before the adapter when no hook ran. A hook is arbitrary
code, so its effects are unknown even when it succeeds. The boundary is
released only by a committed install recorded in the same atomic save or by an
explicit `forget`; a retry, or another method candidate, cannot silently re-run
the hook or the installer. A killed depengine process can leave its installer
and descendants running after its mutation locks are released. Before using
`forget` to release an attempt, the operator must ensure those processes have
stopped, inspect inventory and external effects, and repair them as needed.
`forget` does not verify process termination or lifecycle completion. New `remove`
and `undo` mutations are also refused while any ordinary attempt remains in
the current state root, even for another logical tool: the unknown effects
may overlap. Read-only removal previews and snapshot listing remain available.
The same refusal applies to any active preparation or replacement WAL,
including `remove --all --force`. `forget` must not drop tracking or ownership
claims while either WAL exists: those records are recovery evidence. If an
ordinary attempt coexists with either WAL, `forget <tool>` for that attempt
acknowledges only the attempt, preserving every tracked tool, claim and WAL.
This avoids deadlocking the executor's ordinary-attempt-first recovery order.
Its JSON result adds `data.attempt_only: true`; after recovery, run `forget`
again if dropping tracking is still needed. For WAL-only recovery, ensure
previous installers and descendants have stopped, inspect the host and run
`install` with the original schema and matching lockfile when applicable.
Recovery may still refuse ambiguous outcomes; do not delete WALs to bypass it.
This is not a cross-state or cross-user recovery fence.
Once a before-hook has run, a later failure in that
candidate, including a failed prerequisite, is terminal for the tool instead of
a fallback. A before-upgrade hook gets the same marker, but the replacement WAL
is the durable boundary once it exists: creating that WAL deletes the marker in
the same atomic save, so a crash after WAL creation cannot block the recovery
that resolves it. A preparation journal and an attempt serve different purposes.
The journal retains the plan and claims. The attempt blocks automatic
reconciliation until the installer or hook outcome has been inspected.
For new prepared installations without a before-hook, one save publishes
both the attempt and the committing phase. Older journals without an attempt
continue to use identity reconciliation, as do acknowledged journals.
Candidates with before-hooks are excluded from native batching; those
boundaries are documented in `ADR-002` and the replacement section below.

Library callers that leave `schemaPath` empty use the existing best-effort preparation branch instead: it does not persist the durable WAL and provides no restart recovery for those preparations. These state-tracking and recovery guarantees do not apply to that untracked branch.

An in-flight source `add-source` in the `applying` phase is resolved by a read-only presence probe before the recovery planner runs: presence records the mutation as applied, absence as not applied. An applied add that no committed tool or claim depends on is rolled back rather than adopted, so a resumed install prepares the source again from a clean boundary. On Fedora dnf5 this produces the real sequence enable, remove, enable, and the final state owns exactly one source. The probe uses `dnf copr list` and accepts only repositories not reported as disabled; `--enabled` is not portable to dnf5.

The failure domain of a failed tool is its transitive dependent closure, not its prerequisite closure: declared and lazy prerequisites propagate failure to dependents, and the failed tool's descendants are blocked. Independent siblings and unrelated branches continue; failure is not a global abort. In state-tracked execution, a recovered, proven commit may satisfy a dependency without replaying its host operations. Caller cancellation stops new host mutations, but does not cancel persistence of the final completed state and journal needed to record already-completed work. This final persistence retains the existing blocking lock-acquisition behavior and may wait indefinitely for the state lock; it is not abandoned merely because the request context was canceled.

Subprocess failure and incomplete captured output are distinct: a direct process failure is reported as such, while incomplete output capture does not by itself establish that the process failed. This documents the executor/recovery contract, not a scheduler or retry policy.

## CLI mutation isolation (interim)

`install`, `upgrade`, `remove`, `undo` (except `--list`), `forget`, and
non-dry-run `update` first acquire an owner-only, cross-process
`host.mutations.lock` in the per-user configuration directory
(`$XDG_CONFIG_HOME/depengine` on Unix, the user config directory on Windows),
then the legacy `host.mutations.lock` in the OS-specific per-user private
temp/cache root, then the original `state.json.mutations.lock` in the chosen
state root. The config-root lock serializes cooperating CLI processes even when
both `XDG_STATE_HOME` and `TMPDIR` differ, and shares the namespace of the
durable host registry; the temp-root lock preserves coordination with older
clients that only use it; the state-root lock preserves coordination with
clients that only use the state root. All precede actionable state reads and
schema lockfile transactions. `update` participates because refreshing the
desired lockfile while `upgrade` executes a physical replacement could change
the target during reconciliation.
If any lock cannot be established, the mutation fails before host changes.
Both host locks and the state lock remain
held through physical operations, final persistence, and journal reporting. The
lock order is **config-root host → temp-root host → state-root mutation →
lockfile/state**; short-lived state locks and write-ahead recovery still
apply. Dry runs acquire none of these mutation locks.
A canceled acquisition fails before touching host state. OS lock release
after a process crash does not resolve ambiguous WAL outcomes.
On Unix, lock-file opening refuses symbolic links, multiply linked files and
non-regular targets before tightening permissions; an unexpected pathname
change during acquisition fails rather than proceeding on a stale inode.
The private per-user and state directories and their lock pathnames must
not be replaced while a mutation is active. The OS releases both locks on
process exit. Cooperating current clients must share the same configuration
directory; coordination with older clients also requires the same temp root.
Neither lock constrains other programs that do not cooperate with this protocol.

Cross-process regression coverage exercises the vulnerable upgrade-style gap
between an initial state read and a later state commit, with a controlled
physical adapter running while the ordinary state lock is free. A concurrent
`forget` times out on the mutation guard, then succeeds on retry after the
physical phase finishes, with both state updates preserved. Another process
using a different state root also blocks during that physical phase; direct
cross-root lock acquisition and release are independently tested. A separate
cross-process update regression holds the host mutation guard and verifies
that a lockfile refresh times out without writing; after release, the retry
writes a valid lock. An `update --dry-run` still runs without acquiring the
guard or writing a lockfile. A separate
process-kill test confirms that an external effect completed before state
commit does not fabricate a commit and that the OS releases the lock for
subsequent commands. These tests are controlled process simulations, not
full CLI upgrade integration or recovery proof for ambiguous host effects.

This deliberately coarse guard prevents these CLI writers from interleaving
against each other within **one per-user configuration namespace**, and, when
that namespace is unavailable, within one temp/cache namespace, including
different state roots that share either. It does not establish physical
resource ownership, validate cross-schema compatibility, coordinate different
OS users, separate configuration namespaces, or a legacy temp-only client with
a different `TMPDIR`, cover external package managers, or protect library
callers that invoke executor APIs directly.
It is an interim concurrency safeguard, **not**
completion of the global claims/admission protocol in ADR-010. Long-running
installs can delay unrelated mutations; fine-grained concurrency remains open.

## Cross-state coordination is best-effort, not ownership

The [delivery 024 real npm probe](../research/2026-11-22-cross-state-ownership-024.md)
showed that two independent `XDG_STATE_HOME` roots can share one npm prefix and
that state A's `remove` deleted a package state B still recorded. Delivery 030
adds a per-user host registry (`$XDG_CONFIG_HOME/depengine/host-roots.json`,
0600) that each successful state write publishes, keyed by canonical state file path with the
schema path and every tracked `kind`/`package`. Reading it never creates the
config directory or any file: only a real publication writes, so dry runs and
read-only cross-root checks stay side-effect free. A mutating command may create
the directory earlier for its cross-root host lock. Removal refuses when another
**live** root still tracks the same declared resource; an entry is trusted only
after the named state file loads and still contains it. Missing files are
abandoned entries. An unreadable registry or registered state file makes a
mutating install, removal, or undo refuse, and `why` reports the same failure;
it is never treated as proof of disjointness. Publication does not overwrite a
corrupt registry, and only a state file proven absent is dropped.

Removal — including the `undo` path, which checks before adapter lookup —
refuses on any tracked resource. An install or upgrade mutates the shared
package only when both roots prove the *same concrete version*; a different
concrete version, a missing version or a mutable channel on either side is an
unproven conflict and refuses. Unknown is not equal: a version that cannot be
compared could still resolve to different bytes, so a compatible shared use is
never assumed.

The comparison is by declared kind plus package, except for kinds that mutate
the same physical package database: `aur` (pacman), `deb` (dpkg), the host's
`native` manager and explicit manager kinds such as `pacman`, `apt` or `winget`
are compared as one namespace, because a removal through any of those paths
uninstalls the same package. Other kinds — language managers,
Flatpak, Snap and so on — keep their own namespaces; a different database stays
unknown overlap, not proven disjointness.

Under the shared lock and registry assumptions, the live-roots case was tested by the
[030 real npm probe](../research/2026-11-23-cross-state-refusal-030.md) (32/32
checks, removal path) and by the
[031 real npm two-version probe](../research/2026-11-23-cross-state-install-031.md)
(23/23, install/upgrade path). It is not the ADR-010 durable ledger: the registry survives reboots but roots with a
different `XDG_CONFIG_HOME` are invisible; a legacy temp-backed registry is
read as fallback until the new location exists; it is per OS user, matches only declared kind plus package
(cross-kind overlap stays `unknown`), and assumes the host mutation lock held by
the CLI. Registry loss removes the refusal but is never proof of safety.

Delivery 043 makes the config-root lock the first host lock. Two processes with
different temporary directories and different state roots now serialize when
they share `XDG_CONFIG_HOME`, so they cannot race registry publication; when the
configuration namespace is unavailable, coordination degrades to the temp
namespace with a warning. The legacy temp-root lock is still acquired, so a new
client waits for an older temp-only client that shares `TMPDIR`. Roots with
different configuration directories remain invisible to each other, a legacy
client with a different `TMPDIR` is not serialized, and a global claims protocol
is still not implemented. Do not clean either lock directory while a mutation
is active. On Termux, the configuration directory is app-prefixed and writable
while the usual FHS `/tmp` is not, so the new lock reduces reliance on
`TMPDIR`; its
[filesystem layout](https://github.com/termux/termux-packages/wiki/Termux-file-system-layout)
still requires runtime validation. A portable, mixed-version-safe global
namespace remains open under `dep-1xv`.

With two separate schemas sharing **one** state root, delivery 023's same-method
blocker refuses the removal, and schema-scoped `remove --all` stops at that
schema's ownership records (see the next section).

## Owner-schema provenance scopes destructive bulk operations

Delivery 023 and the npm probes left one shared-state hazard: `remove --all` and
an explicit removal named under one project's schema could release a record
created by another project in the same state root. `ToolState.owner_schema_path`
now records the schema file that created the record when depengine actually
installs or commits a tool. A satisfied observation never writes it, so running
`install` in an unrelated project cannot acquire a record.

Removal uses it only as **provenance**, never as physical ownership:

- `remove --all --schema X` targets only records whose canonical owner is `X`.
  Other projects' records and legacy records without an owner are preserved and
  reported; they are not failures.
- An explicit single-tool removal under `--schema X` refuses a record owned by
  another schema unless `X` declares that tool. Legacy records without an owner
  keep their previous behavior.
- Without `--schema`, removal is host-scoped as before; the operator named no
  project to scope against.
- `undo` splits additions since the snapshot by the per-tool owner: it releases
  only records owned by the snapshot's schema. The last-writer `SchemaPath` is
  not enough, because another schema can add a record and the original schema
  can write again. Foreign records are preserved with a warning and reported as
  `preserved` in JSON; a first-install snapshot without schema identity falls
  back to the current last writer rather than treating every owner as removable.
  Records without `OwnerSchemaPath` are refused and preserved, matching
  `remove`, and undo exits non-zero when any remain.

The field is backward compatible: existing state files load with an empty owner,
and old binaries ignore the new key. It does **not** establish cross-state
identity on its own (the best-effort registry above is the only cross-root
coordination), does not prove that two records with different owners describe
disjoint physical resources, and does not implement the global claim ledger
cancelled by decision 051. A schema rename or copy changes the recorded string;
those records become legacy-unassigned rather than silently adopted.

## Claim arbitration was a prototype, not persisted ownership

Decision 051 cancelled the global claim ledger. The non-persisted
`InstallationClaim`/`ClaimLedger` planning prototype was removed rather than
kept as an unused universal model: it never read the host, granted ownership,
or participated in install/remove. The persisted resource-use claims retained
by `ToolState` and the preparation WAL remain the authoritative record of
depengine-proven ownership and refcount release under ADR-002. A shared name is
not shared authority; do not infer permission to mutate the host from a
planning claim. See
[ADR-010](adr-010-global-resource-effects-and-claims.md) for the cancelled
proposal and the safeguards that remain.

## References

- [ADR-001: Universal lock projection](adr-001-universal-lock-projection.md)
- [ADR-002: Transactional preparation](adr-002-transactional-preparation.md)
- [ADR-003: Hook lifecycle](adr-003-hook-lifecycle.md)
- [ADR-005: Resolved install plan projection](adr-005-resolved-install-plan-projection.md)
- [ADR-010: Global resource effects and claims](adr-010-global-resource-effects-and-claims.md)
- [Support boundary](../support-boundary.md)
- [Schema reference](../schema-reference.md)
