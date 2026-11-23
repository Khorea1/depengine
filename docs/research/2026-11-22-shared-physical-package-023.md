# Delivery 023 — Shared physical package across logical tool identities

**Base:** delivery 022, `e4819af5`. **Date:** 2026-11-22 (America/Recife).
**Scope:** safety correction and reproducible evidence, not new features.

## Why this precedes a generic regression-suite consolidation

Delivery 022 distinguished an externally observed package from a managed one.
However, the global state keys tools by *logical name*, not a physical package
identity. Two distinct logical names can identify the exact same npm package.
Checking only `ObservedOnly` on the requested removal fails to consider that
another tracked tool may rely on the same physical installation.

## Reproduction and repair

The [real npm probe](physical-alias-023/README.md) uses one npm package named
`depengine-alias-023` under `primary` and `alias`. `primary` installs it through
depengine; `alias` sees it and records `observed_only`. With the original 022
binary, `remove primary` exits 0 and uninstalls npm's physical package, leaving
`alias` tracked. The 023 fix prevents this case by blocking operations when
another tracked tool declares the same adapter method kind and exact `pkg`.

The guard is used in `remove` (including `--dry-run` and automatic prerequisite
cleanup), `undo` and `upgrade` discovery. It runs before target resolution or
external mutation; it retains the current state unchanged on refusal.
`forget alias` can clear redundant metadata after operator inspection and
must not uninstall the npm package. The existing direct ownership guard for
`observed_only` remains independently enforced.

The isolated CLI probe passes **21/21 assertions** (see
[normalized output](physical-alias-023/observed.json)). Unit tests additionally
cover deterministic blocker ordering, method-kind distinctions, different
package names, no fabricated match for missing metadata, blocked removal,
dry-run, undo and upgrade.

## Bounded guarantees and open risks

This is **not** global physical ownership enforcement. Matching kind and
persisted package string is a conservative signal of possible overlap, not
verified ownership or a claim of disjointness otherwise. Cross-manager overlap,
package aliases, shared executables, machine-wide inventories, legacy records
without package config, multiple independent state files, and mutations from
other processes remain beyond this proof. The user must not infer that an
arbitrary install is safe just because it passes this narrow guard. A general
cross-schema resource/ownership protocol requires explicit design and broader
adapter evidence; this delivery does not invent one.

**Priority after 023:** consolidate the now-proven scenarios into a small
repeatable acceptance matrix and identify the exact capabilities not covered,
before considering new functionality or native/host release readiness.
