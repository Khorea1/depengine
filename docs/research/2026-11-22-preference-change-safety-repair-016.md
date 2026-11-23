# Depengine 016 — tracked method consistency after preference changes

**Date:** 2026-11-22. **Base:** fallback repair 015 (`39ae00cf`).
**Scope:** correctness-only, preserving 014 policy-first product direction.

## Defect and user-visible outcome

The [010 controlled demonstration](2026-11-22-viability-demonstration-010.md)
installed the same logical package through Cargo and npm when `method_only`
was reordered. The final persisted method named npm, making removal leave the
prior Cargo copy behind. The defect is not a version-resolution problem:
method preference was silently interpreted as permission for a second install.

The repaired `install` flow loads a snapshot of the host's tracked method
identities after WAL recovery and before method selection. Each eligible
candidate is compared by **method kind and exact label**, including the native
batch planner and the Snap mutable-channel shortcut. A candidate with a
conflicting identity terminates with an actionable error **before** source
preparation, hooks, dependencies, install, or state rewrite. Earlier
ineligible/unavailable candidates may still yield to the recorded method.
`why` and `why --all` read the same tracked state and show the conflict;
`why --json` emits `tracked_method_conflict` and does not falsely select a
candidate that can no longer execute.

This safety change does not implement automatic migration or coexistence.
The user must remove the old tracked installation deliberately before
selecting another method; `forget` drops tracking only and **does not remove
software**. Stale entries should be inspected before being forgotten.

## Evidence and limits

Before (`39ae00cf`, unchanged 010 CLI harness): preference change caused two
installation events; both Cargo and npm inventories contained `viability-probe`.

After (016), the [normalized evidence](viability-016/observed.json) shows one
Cargo installation event, npm inventory empty, second `install` failing with
tracked method preserved. Tracked install/remove and missing-manager fallback
remain operational. Unit tests cover method kind, label, native batch, and
explanation ordering. Fake managers do not prove any real package-manager
transactional behavior or multi-process external writers' correctness.

This is a fail-closed compatibility tightening. It preserves read-only probing
and the ability to retry when no previously managed installation conflicts.
A tracked snapshot cannot serve as an exclusive cross-process lock for callers
that bypass the CLI mutation lock. For multi-schema global resource ownership,
see ADR-010; this repair does not claim to solve that separate problem.

## Validation

See the 016 delivery summary for commands and results. The comprehensive CI
matrix remains authoritative. The experiment must not be represented as a
real Arch/Termux/Windows installation test.
