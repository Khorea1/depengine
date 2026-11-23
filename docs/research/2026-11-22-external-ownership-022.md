# Delivery 022 — external observations are not installation ownership

**Baseline:** delivery 021, commit `8ffb019a`.
**Date:** 2026-11-22 (America/Recife).
**Scope:** status, removal/undo, upgrade and install/repair safety when a package
was present before depengine first inspected it.

## Reproduced cause

`StatusAlready` was a valid reconciled package-presence result, but
`exec.writeState` persisted it indistinguishably from `StatusInstalled` when
there was no prior `ToolState`. `remove` and `undo` both used persisted state as
a starting point for a physical remover. This collapsed **observed presence**
into **authorization to manage**. Earlier viability probe 009 had already
identified the preexisting/native mismatch; this review inspected the current
code and found the same ownership boundary in npm and other adapters.

## Policy and implementation

- A previously untracked, satisfied target produces `observed_only: true` in
  the persisted `ToolState`. Its method, version observation and schema metadata
  may be retained for visibility, but no `OwnedResources` claim is created.
- An already managed target keeps its existing managed status; repeated
  observation of an external target never silently promotes it.
- `status` renders `observed` on satisfied external observations; JSON keeps
  `observed_only` even when the host later becomes absent or drifted. `audit`
  emits `W_TOOL_EXTERNAL_OBSERVED` with operator guidance.
- `remove`, `remove --dry-run`, `undo` and `upgrade` reject externally observed
  tools. Install and native batch planning cannot silently repair, switch or
  replace an externally observed tool after drift or disappearance; `why`
  explains the blocked plan.
- `forget` deletes depengine's observation only. Operator cleanup of the
  physical installation must happen separately. A subsequent `install` while
  the package remains present only re-observes it.

The `observed_only` JSON field is additive and optional; the current state
format version and checksum remain in use. **Legacy state without the bit is
ambiguous.** Retrospective ownership cannot be inferred from a state timestamp,
package inventory, matching method name, or schema path. This delivery does
not silently convert or remove legacy state entries.

## Validation

The [real npm probe](observed-ownership-022/README.md) installed
`depengine-external-022@1.2.3` outside depengine in an isolated prefix and
then ran real depengine CLI commands. Two independent executions each passed
**30/30 assertions** with identical normalized results; see
[observed.json](observed-ownership-022/observed.json). No native package-manager
command was invoked by the fixture. Unit tests verify state round-trip and
ownership invariants, continued management of previously managed tools,
blocked repair/undo/removal/upgrade, `why` diagnostics, and exclusion from
native batch selection.

## What this does not prove

No real APT, Pacman, Termux, WinGet, Scoop or Cargo installation was performed.
The npm package was isolated from other schema owners; this is not a test of
cross-schema resource collisions. The probe did not interrupt installer
processes. Global state shared by several schemas, migrations of existing
unmarked records, and explicit adoption/coexistence remain separate decisions.
The feature freeze on unrelated additions remains.
