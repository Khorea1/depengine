# Delivery 021 — interrupted real npm lifecycle (fail closed)

**Baseline:** delivery 020, commit `6fccba86`.
**Date:** 2026-11-22 (America/Recife).
**Scope:** crash-recovery correctness for ordinary schema-tracked installs.

## Reproduced defect before the fix

Using an isolated loopback npm registry and disposable prefix, a real npm
`postinstall` wrote an external marker and deliberately stalled. The
harness sent `SIGKILL` to npm's independent process group, its children,
and the depengine process group; it checked for remaining npm installers. At that
cut, npm already listed the package at version `1.2.3`; depengine had **no
ToolState record** and no active preparation/replacement journal. Repeating
`depengine install` returned `already installed (npm)` and then tracked the
package, despite never seeing the `postinstall` finish. Presence of an exact
package version is not evidence of completed lifecycle scripts.

[Baseline normalized result](real-interruption-021/baseline-observed.json).

## Fix and safety contract

For ordinary installs without a separate source-preparation or replacement
journal, the executor now persists an `install_attempts` entry **before**
calling `InstallResolved`. It identifies the logical tool and method, but
does not claim an installation succeeded. The state checksum covers it.

- Successful install and verification: `writeState` persists ToolState and
  removes the entry **in one atomic state save**. A crash in between retains
  the unresolved marker; even a package visible in the manager's inventory
  cannot become `already installed` automatically.
- Unknown result, failed verification or crash: retain the entry and block
  new host mutations at executor recovery, regardless of inventory.
- Explicitly verified pre-entry `ErrInstallNotStarted` without earlier
  effects: release the entry, permitting the previously legitimate fallback.
- Human recovery: inspect the physical installation and any external side
  effects, manually clean up if needed, and run `depengine forget <tool>`
  to discard the unresolved marker. `forget` does **not** uninstall anything.

This is deliberately **not automatic repair**. An interrupted external
installer may have performed arbitrary actions that no package inventory can
fully observe. The untracked marker blocks unrelated installs on that shared
host state until explicitly acknowledged, matching conservative recovery of
existing preparation journals.

## Observed real-manager result

The [021 probe](real-interruption-021/README.md) reproduced the original cut
and then passed **20/20 assertions**: the marker existed before the cut,
a second invocation was blocked without adopting the npm package, the
`postinstall` side effect was not repeated, and explicit external cleanup,
`forget`, reinstall and remove all completed. No native package manager was
invoked. The tracked [normalized evidence](real-interruption-021/observed.json)
is from two fresh Linux/npm 10.9.2 runs with byte-identical normalized
results. As a negative control, the same corrected harness against baseline
`6fccba86` passed 16/20 checks, failing precisely the four protections
introduced in this fix. The 019 real npm failure probe and 020
real npm+pipx normal lifecycle probes were repeated after the change.

## Limitations / next gate

The entry marker only covers **ordinary installer entry** with a schema path;
state-less library use does not claim durable recovery. Source-backed and
replacement operations use separate journals whose recovery semantics need
independent interruption tests. Pre-install hooks and prerequisites may mutate
before the marker, and native batch paths do not use this entry marker. A
`why`/`status` read is not a substitute for the executor's hard restart gate.
No native-manager, pipx interruption, Termux, Arch, or Windows recovery was
exercised. Feature freeze remains in effect.
