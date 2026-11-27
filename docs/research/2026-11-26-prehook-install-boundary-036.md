# Pre-hook install boundary 036: a durable entry marker for arbitrary hooks

Status: **correctness delivery with real-CLI evidence; one safety gate closed, no viability verdict**

Date: 2026-11-26

Code baseline: `4e1a107` (delivery 035)

Evidence: [real CLI probe, 11/11 checks](prehook-install-boundary-036/README.md) and
[real npm probe, 12/12 checks](prehook-real-manager-036/README.md)

## Why this exists

[021](2026-11-22-process-interruption-021.md) made the ordinary installer
entry durable so an interrupted install could not be adopted or retried
silently, and explicitly recorded that **pre-hooks, source/replacement
journals, native batch and other platforms still required their own gates**.
[035](2026-11-26-partial-failure-comparison-035.md) then showed that the
durable boundary is what prevents repeated external effects: metapac re-ran a
failing installer, depengine refused. A schema `pre_install` is arbitrary code
with the same unknown-effect problem, but it ran *before* the entry marker
existed, and the retry schedule treated a later candidate as a fallback.

## Defect reproduced

A method hook that appends to a file and exits 1 left:
`install` exit 1, no durable attempt, `status` missing, and the next `install`
re-ran the hook. When a lazy prerequisite failed after a successful before-hook,
the executor fell through to the next method candidate, which ran its own
before-hook too — more unknown effects behind a "recoverable failure".

## Change

- Ordinary state-tracked installs (no preparation journal) persist the same
  `install_attempts` boundary **before the first before-install hook that will
  actually run**, not only before the adapter. Hook `when` conditions are
  evaluated first, and dry-run never writes the boundary.
- A committed install releases the marker in the same atomic state write as
  before; an explicit `forget` remains the only other release.
- Once a before-hook has run, a later failure in that candidate — including a
  failed prerequisite — is terminal for the tool instead of a fallback. The
  existing rule already denied fallback after an adapter error.
- Before-upgrade hooks get the same marker. The replacement WAL then becomes
  the boundary for that tool: creating it deletes the marker in the same atomic
  save, so a crash after WAL creation cannot block the recovery that resolves
  it, and a failed `BeginReplacement` save leaves the marker durable. Source/
  preparation transactions keep their preparation journal; candidates with
  before-hooks are excluded from native batching.

## Verification

- Hermetic regressions in `internal/exec/prehook_attempt_test.go`: failing hook
  persists the boundary and blocks the retry before the hook runs; a successful
  install releases it in the same save; a failed prerequisite after the hook
  does not try the next method.
- Hermetic upgrade regressions in `internal/exec/upgrade_hook_attempt_test.go`:
  a failed before-upgrade hook keeps the old tracked version, persists the
  boundary and blocks the next upgrade without re-running the hook; WAL
  creation releases the marker in the same save; a failed WAL save leaves the
  marker durable.
- Real CLI probe (11/11): the failing hook leaves the attempt, `audit` reports
  `E_INSTALL_ATTEMPT_UNRESOLVED` with the corrected remediation, the retry
  exits 3 without re-running the hook, and `forget` plus a new install re-runs
  it exactly once more. npm mutating subcommands were shadowed and never
  attempted.
- Real npm probe (12/12): a **successful** hook followed by a real npm install
  whose postinstall appends an external effect and exits 42 leaves exactly one
  attempt and no tracked tool. The retry exits 3 without re-running the hook or
  npm install; `forget` then authorizes one more run of each. This is the
  interaction between the hook boundary and the adapter boundary exercised by
  a real manager.
- `go test ./...` passed before the docs were written; `go vet ./...` and
  `gofmt` are clean.

## What this does not establish

- The real-manager form is covered only by npm 9.2.0 with a locally packed
  fixture; no native manager, Arch, Termux or Windows.
- Candidates that materialize sources keep the preparation journal and do not
  get the separate hook marker. This applies to installs and upgrades; a
  before-hook on such a candidate is governed only by the journal, so a hook
  whose effects survive a clean rollback can still be re-run later.
- The upgrade-hook path is covered by hermetic tests only; no real manager
  performed an upgrade in this delivery.
- Source/preparation transactions and native batch keep their own boundaries;
  this change does not unify them.
- One Linux host. Arch/Termux/Windows hook behavior is unverified.
- `status` still reports only `missing`; the unresolved attempt is surfaced by
  `audit`, as recorded in 034.

## Decision input

This closes a correctness gap inside the frozen scope: the same unknown-effect
rule now covers arbitrary before-hooks, and a fallback can no longer repeat a
hook's effects through another method. It does not change the product
positioning or lift the feature freeze; Gate D (maintenance cost) still counts
against depengine, and the remaining evidence work named by 035 is unchanged.
