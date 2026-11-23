# Delivery 026 — Second real manager for the shared install target

**Base:** delivery 025, worktree on `813388f`. **Date:** 2026-11-23 (America/Recife).
**Scope:** independent real-manager validation plus an honest baseline comparison; no production change.

## What was validated

[Delivery 025](2026-11-23-shared-target-install-025.md) added the install-side
refusal for a package another tracked tool records under the same declared kind
and `pkg`, with `shared_declared_target` in `why`. Delivery 025 proved it with
real npm. This delivery repeats the scenario with **real pipx 1.18.4** against a
local PEP 503 index serving two hand-built wheels.

[pipx probe](pipx-shared-target-026/README.md) and
[normalized result](pipx-shared-target-026/observed.json) record **25/25
assertions in two independent isolated runs**:

- `primary` installs `1.2.3` and is managed.
- `alias` declares `2.0.0`; `why` reports `shared_declared_target`; install exits
  1 naming `primary`.
- The venv stays at `1.2.3`, `alias` is untracked, `primary` keeps its record.
- A logging `pipx` wrapper shows **no `install`, `uninstall` or `upgrade`
  invocation** during the refusal.
- `forget primary` keeps the venv and still refuses the following install as an
  untracked replacement.
- Only an explicit operator `pipx uninstall` allows `alias` to install `2.0.0`.

## Baseline comparison (honesty correction)

The same probe was run against a binary built from `HEAD` without the 025 change.
It fails exactly three checks: `why` reports `would_install`, the refusal does
not name the tracked tool, and no machine class is emitted. **pipx state stayed
unchanged in the baseline as well**, because the pre-fix replacement path exits
with `replacement requires tracked state for "alias"`.

So 025's value is not a demonstrated destructive mutation. It is:

1. a correct machine class (`shared_declared_target`) instead of an opaque
   replacement error, so automation and `why` agree with install;
2. a refusal that names the conflicting tracked tool before the replacement
   machinery is entered;
3. defense-in-depth for any future path where the second logical tool does carry
   tracked state, plus batch/serial parity.

The 025 delivery text already described the pre-fix outcome as entering the
replacement path and failing with a misleading diagnostic; it did not claim a
completed mutation. This delivery records the baseline explicitly so no later
reader infers one.

## Regression verification of earlier deliveries

The 025/026 binaries were re-run against the earlier real-npm probes:

| Probe | Result | Meaning |
|---|---|---|
| [022 external ownership](../observed-ownership-022/probe.py) | 30/30 | external observations are still not adopted as managed installs |
| [023 shared alias removal](../physical-alias-023/probe.py) | 21/21 | remove/dry-run still refuse a declared shared package |
| [024 cross-state](../cross-state-024/probe.py) | 30/30, `cross_state_ownership_safe: false` | the documented hazard is still reproduced, and the one-state control still blocks |

The 022–024 harnesses needed one compatibility fix to run on npm 11+: `npm
pack --json` now returns a name-keyed object instead of a one-element array, so
each probe resolves the tarball entry from either shape. Only the harness
changed; the recorded `observed.json` artifacts and their conclusions are
untouched.

This does not extend any guarantee. It confirms the new install gate did not
change the previously proven ownership, alias-removal or cross-state behavior.

## Bounded guarantees and open risks

Unchanged from 025: declared kind plus package specifier only. Cross-manager
aliases, alternate package names, `PATH`/executable collisions, legacy records
without package metadata, and independent `XDG_STATE_HOME` roots remain
unproven. The cross-state gap from [024](2026-11-22-cross-state-ownership-024.md)
and the ADR-010 admission protocol remain open. New-feature freeze and the
native/host release gates remain in effect.

## Next

Return to the ADR-010 Phase 2 design questions (canonical host/scope/resource
keys and cross-kind overlap) with the maintainers; both are policy decisions, so
no runtime enforcement should be implemented before they are settled.
