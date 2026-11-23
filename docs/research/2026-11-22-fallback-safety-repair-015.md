# Depengine 015 — unsafe fallback boundary repair

**Date:** 2026-11-22. **Base:** decision 014 (`bf4315c4`).
**Scope:** correctness-only; no new adapters, recipes, or CLI features.

## Verified defect and change

The [010 controlled demonstration](2026-11-22-viability-demonstration-010.md)
showed that one installer can change its inventory, fail, and cause depengine
to install the same logical tool with another manager. The tracked method's
later removal then leaves the first manager's partial installation behind.
The [011 spike](2026-11-22-fallback-contract-spike-011.md) established that
blindly making every failure terminal loses legitimate pre-mutation fallback.

This change explicitly separates error phases:

| Failure phase | Current decision |
| --- | --- |
| `when` or adapter unavailable; `CheckAvailable` negative; read-only resolution failure (except terminal integrity/invalid selectors) | Next eligible method |
| `InstallResolved` error with explicit `ErrInstallNotStarted`, no earlier pre-hook/prerequisite/configured-source effects and no cancellation | Next eligible method after successful preparation rollback |
| `InstallResolved` generic error, cancellation, timeout or ambiguous evidence after invocation | Stop; report unknown effects and manager to inspect |
| Native batch invocation failed, even if one member appears absent | Stop for all batch members; do not retry individually |
| Native batch exited zero but an individual member cannot be verified satisfied | Stop that member; other verified members may commit |
| Replacement or source transaction after ambiguous mutation | Existing WAL/recovery terminal path; no ordinary fallback |

`ErrInstallNotStarted` is an explicit adapter contract, **not** a heuristic.
No production adapter currently wraps it; adoption requires proof at the
adapter's actual subprocess/mutation boundary. Read-only fallbacks remain
available independently of that marker. The executor must not infer safety
from a nonzero exit status or from a single absent observation.

Some historical tests asserted unsafe behavior (fallback following an untyped
failed installer, successful pre-hook, prerequisite installation, source
rollback or failed native batch). They were reviewed and replaced with
fail-closed expectations, rather than silently removed. One read-only
resolution regression and an explicit pre-entry marker test preserve the
legitimate policy-selection behavior.

## Evidence and limits

- Controlled regression tests use real executor logic with fake adapters and
  in-memory native inventories. They cover failure after partial mutation,
  untyped failures, pre-entry and read-only fallback, hooks, prerequisites,
  failed batches and batch member verification.
- The correction **does not** prove that existing real package managers are
  transactional. It does not clean partial effects, adopt unmanaged tools,
  migrate installations after preference changes, or make method-local version
  constraints global.
- Native batch failures now require inspection instead of automatic per-tool
  retry. This is an intentional compatibility change; it may block a safe
  retry until a manager-specific no-effects proof exists.
- Real Debian/Arch/Termux/Windows installation tests remain pending and the
  development freeze on new features remains in effect.

Validation results are tracked in the 015 delivery report and must be
confirmed per revision; unit tests alone do not validate real host safety.

## Black-box comparison against the 010 harness

Reused `docs/research/viability-010/demo.py` unchanged, with a newly compiled
real depengine binary and isolated fake Cargo/npm inventories. The normalized
[015 observations](viability-015/observed.json) are reproducible as described
in [the 010 harness README](viability-010/README.md), using `--cases tracked
unavailable failure-before failure-after` and a new output directory.

| Scenario | Observed result in 015 |
| --- | --- |
| `tracked` | Cargo install, subsequent status and remove across independent CLI processes; final inventory empty |
| `unavailable` | Cargo adapter absent, npm installed the requested tool |
| `failure-before` | Cargo installer invoked and exited before altering its fake inventory; **no npm retry**, because the error alone cannot prove absence of effects |
| `failure-after` | Cargo fake inventory contains tool after failure; **no npm retry**, unlike the unsafe 010 baseline |

This demonstrates executor behavior, **not a guarantee that Cargo, npm or any
real package manager behaves like the stubs**. It deliberately does not test
the still-unresolved implicit-coexistence behavior under preference changes.

## Validation for the 015 source tree

Executed using Go 1.27.4 with the project-pack vendored modules:

- `go build ./...` — passed.
- `go vet ./...` — passed.
- `go test ./internal/exec -count=1` — passed.
- `go test ./internal/exec ./internal/app -count=1` — passed.
- `go test -race ./internal/exec -count=1` — passed.
- Focused `-race` safety and batch tests — passed.
- Real CLI against isolated fake Cargo/npm inventories (four cases) — passed
  assertions recorded in [`viability-015/observed.json`](viability-015/observed.json).
- `go test ./... -count=1` — **inconclusive**: process exceeded the
  environment's 300-second limit after numerous packages had passed, with no
  reported executor failure. A broader `-race` run including `internal/app`
  exceeded a separate 180-second limit; the executor portion had passed.
- No actual package manager installation or removal was executed on the host.
  Disposable-host cross-platform integration and authoritative CI remain
  required before broader claims.
