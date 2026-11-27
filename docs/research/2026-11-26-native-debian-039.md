# Native Debian verification 039: real apt lifecycle in a disposable host

Status: **platform verification; second native manager; no viability verdict**

Date: 2026-11-26

Code baseline: `73e35f8` (delivery 037)

Evidence: [probe and transcript, 12/12](native-debian-039/README.md)

## Why this exists

[038](2026-11-26-native-arch-038.md) closed the real-pacman question for the
basic lifecycle and named the Debian-like host as the next platform evidence.
This probe repeats the same lifecycle against **real apt/dpkg** in a disposable
`debian:bookworm-slim` container.

## Method

The schema declares `tree` through the explicit `native` method. One container
runs: `why`, `install`, dpkg inventory, `status`, `audit`, an idempotent
re-install, `remove`, then an install of a package that does not exist. Only the
container is mutated.

## Observations

| Step | Result |
|---|---|
| clan detection | `target debian (debian) · x86_64` |
| `why tree` | native candidate ready |
| `install` | exit 0, `syncing package index`, `✓ tree: installed via apt` |
| inventory | `dpkg -s tree` succeeds; `tree` on PATH |
| `status` | `installed`, `method: native`, verification satisfied |
| `audit` | zero findings, exit 0 |
| second install | `already installed (apt)`, exit 0 |
| `remove` | exit 0, `dpkg -s` fails, `"tools": {}` in state |
| nonexistent package | exit 0, `skipped (native: package not found in repo/index)`, no state or attempt |

All 12 checks passed on the recorded run.

## What this establishes

- The native install/verify/remove path works against a second real manager and
  distribution family, not only pacman, including index synchronization before
  a package decision.
- `status` and `audit` track the real host after install and release it after
  removal, with no fabricated success for an ineligible package.
- The same skip semantics observed on Arch hold on Debian: a declared package
  absent from the repository is a documented skip (exit 0, no track), and
  `status`/`check` remain the presence check. This is recorded as behavior, not
  claimed as success.

## What this does not establish

- One package, one manager, root, clean package database.
- No version pin, source, `when`/`requires`, batch, cross-state, hook,
  interruption or drift scenario.
- No Fedora/Alpine, Windows, Termux or WSL run; no non-root elevation path.
- Two probes do not make a support matrix: unknown hosts remain unknown.

## Decision input

With 038 and 039, the basic native lifecycle is no longer only a
controlled-adapter claim on the two largest Linux families. The viability
position is unchanged: the safety behavior has broader evidence, the maintenance
cost (Gate D) still favors metapac, and the feature freeze, ADR-010 gate and
unverified-host caveats stay in force. Next evidence: non-root elevation, a
version-pinned native install, and one `when`-gated candidate on a real manager.
