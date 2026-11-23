# Delivery 025 — Install could replace a package another tool tracks

**Base:** delivery 024, `813388f`. **Date:** 2026-11-23 (America/Recife).
**Scope:** one controlled correctness fix plus reproducible real-manager evidence; no new feature.

## Why the install path was still open

Delivery 023 blocked declared same-kind/same-`pkg` collisions in `remove`,
`--dry-run`, automatic prerequisite cleanup, `undo` and `upgrade` discovery.
`install` was not covered. With `primary` tracked as `npm pkg=X@1.2.3` and a
second logical tool declaring `pkg=X@2.0.0`, install skipped the method-identity
guard (keyed by logical name), observed a drifted physical package, and entered
the replacement path. Hermetic reproduction with a fake adapter showed the
misleading terminal error `replacement requires tracked state for "alias"`,
which names neither the other tool nor the real conflict. The same collision in
the native batch path could reach a real install when the package was absent.

## Repair

`internal/exec` now refuses the **mutating** transition:

- `sharedPackageConflictMessage` compares declared method kind plus package
  (resolved package when available) against every tracked tool, skipping the
  candidate's own record and externally observed records.
- `refuseSharedPackageMutation` is applied where a transition is required
  (`gateAlreadyInstalled`, replacement/upgrade preflight), not before it. A
  satisfied target still reports `already installed`, because it mutates
  nothing and blocking it would break legitimate duplicate declarations.
- A native batch candidate with the same collision is removed from the batch and
  reported by the serial path.
- `why` mirrors the decision through `ExplainToolWithTrackedTools` with the new
  machine-readable class `shared_declared_target`, so a prediction cannot mark a
  blocked install as runnable.

## Evidence

[Real npm probe](shared-target-install-025/README.md) and
[normalized result](shared-target-install-025/observed.json) record **25/25
assertions** in two independent isolated runs: refusal of the `2.0.0` install
with the managed `1.2.3` preserved, `why` reporting `shared_declared_target`,
state untouched, then `forget` dropping metadata without authorizing an
untracked replacement, and success only after an explicit operator
`npm uninstall -g`.

## Bounded guarantees and open risks

Matching declared kind and persisted package string is a **collision hint, not
ownership or disjointness**. Cross-manager aliases, alternate package names,
`PATH`/executable collisions, legacy records without package metadata, and
independent `XDG_STATE_HOME` roots remain unproven. The cross-state gap from
[delivery 024](2026-11-22-cross-state-ownership-024.md) is unchanged: this guard
cannot see another state root's claims, and ADR-010 enforcement is still gated.
New-feature freeze and the native/host release gates remain in effect.

## Next

Done: the guard was re-validated with real pipx in
[delivery 026](2026-11-23-shared-target-install-026.md), which also records that
the pre-fix path was fail-closed by accident rather than destructive. Next:
return to the ADR-010 Phase 2 items (canonical host/scope keys, cross-kind
overlap) before any admission protocol is attempted.
