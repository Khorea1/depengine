# ADR-002: Transactional candidate preparation with ownership

- Status: decided, partially implemented (2026-09)
- Origin: implementation working notes, condensed into this ADR

## Amendment (2026-12-30) — installer completion

A manager can publish a matching package and then fail in a lifecycle
script. The owner path previously converted this failure into success when
only prerequisite claims were pending. A crash could also leave identical
inventory and a committing journal. Even a matching version cannot
distinguish these outcomes.

For new state-tracked installs, including lazy prerequisites and owners,
persist an `install_attempts` entry alongside the committing preparation
journal. If a before-hook can run, save the entry before the hook and
reuse it at commit. Only successful execution and verification may clear
the entry with the tool, claims and journal completion in one save.
A failed finalization cannot publish through the end-of-run report.
Never reclassify an installer error as success through a fresh observation.

An interrupted operation now requires the same inspection and explicit
acknowledgment as an ordinary install. With a WAL present, `forget`
acknowledges only the attempt. Subsequent recovery still requires the
persisted plan and matching identity evidence. This can block after a
successful host operation if its final save was interrupted. It avoids
inventing transactional guarantees for external managers.

No format migration is required. An older journal without an attempt
cannot be distinguished from an acknowledged one. It retains the existing
reconciliation behavior. Inspect and repair any pending work before
upgrading. Replacement keeps its own installation and hook phases.

## Context

Candidate evaluation mutated the machine before the winning candidate was
known, for example by adding sources or installing prerequisites. Fallback did
not necessarily undo those mutations.

## Decision

Separate read-only probing from mutating preparation, with a durable
write-ahead journal and explicit ownership:

- `plan.PreparationPlan` enforces read-only probes vs mutating
  prepare/commit phases. Every transition validates the persisted journal as
  an exact ordered prefix of the current plan.
- Each prepare mutation is persisted as `applying` before the host mutation and
  confirmed afterward. Commit and rollback are likewise persisted as
  `committing` and `rolling_back` before host-side work. Each rollback
  compensation crosses `rollback_applying` then `rollback_applied`. Terminal
  `committed`/`rolled_back` is reached only after host mutations complete.
- Ambiguous outcomes remain blocked. `applying`/`rollback_applying` records
  close only on explicit `applied`/`not_applied` evidence. Unknown commit
  outcomes stay fail-closed unless a method-specific probe establishes the
  stronger "commit not applied" fact. A crash between host execution and
  journal confirmation is represented explicitly, never as "never started".
- The exact resolved preparation plan persists beside every journal (state
  v3), so restart recovery cannot reconstruct a different transaction;
  journal/plan keys pair 1:1.
- Capability/condition gates and source-presence probes are read-only: no
  source is added merely to answer "could this candidate work?". After
  preparing an absent declared source, the executor revalidates candidate
  availability. If the target remains unavailable, the executor compensates
  the source before fallback.
- Ownership is explicit: `ResourceIdentity`/`OwnershipKind`/
  `OwnedResourceState` with sorted unique dependents and refcounts.
  `FinalizeCommit` projects prepared sources into a canonical snapshot;
  `FinalizeRollback` persists every retained source/prerequisite (including
  zero-ref orphans) instead of silently forgetting them. Plan-aware cleanup
  removes only `RollbackSafe` resources (`RollbackRetain` stays explicit).
- State v5 adds a checksummed replacement WAL before destructive upgrades. It
  persists the tracked old state, exact desired target, and resource-use claims
  before removal. It then journals removal and installation boundaries before
  those host mutations.
- After exact-target verification, installed tool state, release of the old
  dependent claims, and the target's replacement ownership claims are committed
  atomically with the `Installed` phase. The replacement WAL remains active.
  Recovery observes old and desired identity independently and resumes only an
  evidenced step; ambiguous observations block.
- The after-upgrade hook is preceded by a persisted `PostHookRunning` boundary.
  The postinstall-completion flag and WAL removal are saved together, including
  when the hook reports failure. If a restart finds `PostHookRunning`, it blocks
  rather than replaying a hook with unknown side effects. A reported post-hook
  failure does not undo the committed installation.
- State v4 persists sticky `root_requested` intent. As of decision 051,
  removing a dependent retains its lazy prerequisites; removing a prerequisite
  requires an explicit request and the normal safety checks.
- Failed candidates use explicit-retain semantics: installed lazy
  prerequisites remain visible in report/state, never silent orphans.
- Lazy `method.requires` executions use the same candidate WAL, even when no
  package source is missing. Their install crosses the durable committing
  boundary and, after acknowledgment, is reconciled by resolved identity, so an
  interrupted prerequisite install is not blindly replayed. Finalizing a lazy
  prerequisite commit atomically records its `ToolState` and a zero-ref
  depengine-owned prerequisite identity in the same durable state save; crash
  recovery performs the same projection. The dependent candidate persists its
  exact resource-use claims into its own WAL with the committing boundary, then
  atomically saves its `ToolState`, claims those dependents, and removes its WAL
  on success or recovered commit. An owner transaction is created even when no
  package source is missing. A helper remains safely zero-ref if its owner never
  commits.
- Before any new host mutation, the executor replays recoverable source
  preparation/rollback work from the persisted plan, reconciles a committing
  candidate through a read-only identity observation, and records a confirmed
  recovered commit without replaying its hooks or installation. Ambiguous
  outcomes surface as fail-closed recovery errors.
- Hooks stay candidate-local transition events; post-hook failure reports
  against an already-committed transition and never triggers implicit
  compensating uninstall.
- Dry-run projects prepare/commit mutations into `plan_intent` without
  performing them: no state or WAL writes and no mutating runner calls.

## Open work

- Richer identity observation for automatic commit finalization.

## Verification of the 2026-12-30 amendment

On an isolated Debian 13 amd64 workspace with Go 1.27.5, Node 24.24.0
and npm 11.21.3, the loopback registry probe passed 22 checks on failure,
28 on abrupt termination and 35 with a prepared owner. Reproduce the last
case in a disposable Linux environment with a local build:

```sh
go build -o depengine .
python3 tests/platform/npm-recovery.py ./depengine --interrupt --prepared
```

The probe kills only the CLI at a postinstall barrier. While npm is still
active and again after the package becomes visible, retry must preserve
the pending attempt and WAL. After quiescence and inspection, attempt-only
acknowledgment preserves the journal, plan, tools and ownership. Recovery
then claims the prerequisite once, without repeating the postinstall effect.

The probe exercises an npm owner with an existing HTTP prerequisite.
Native batch failures and concurrent manager lock contention use controlled
doubles. These checks establish no cross-root exclusion or equivalent
behavior for other managers.

### Interrupted replacement

The isolated npm probe (`python3 tests/platform/npm-recovery.py ./depengine --replace`)
demonstrated that an unsuccessful postinstall can leave an external effect
even when npm removes the package. Ordinary recovery previously repeated
that effect on each retry. Conversely, a surviving npm child can finish
installing after the parent exits. Inventory alone cannot distinguish these
cases from safe recovery points.

Use the existing WAL phases to require explicit, single-tool recovery for
in-flight removal and installation. This also covers existing journals
without adding a second persisted marker or resetting ownership. The cost
is manual inspection even after a crash immediately before process launch.
An acknowledgment cannot establish quiescence automatically or override an
ambiguous observation. See the [state model](state-model.md).
