# 026 — Install-side shared declared target with real pipx

This **real-manager, isolated experiment verifies refusal and diagnosis**, not a
complete physical-ownership guarantee. It uses pipx 1.18+ with a local PEP 503
index on loopback. No public network, system package manager or machine-global
pipx home is required.

## Run

With a Go 1.27+ build of depengine, pipx and a Python 3 interpreter:

```sh
go build -o /tmp/depengine-pipx-026 .
python3 -B docs/research/pipx-shared-target-026/probe.py \
  --binary /tmp/depengine-pipx-026 \
  --out /tmp/depengine-pipx-026-run
```

The output directory **must not exist**. The probe creates its own `HOME`, XDG
roots, `PIPX_HOME`, `PIPX_BIN_DIR`, pip cache, hand-built wheels for `1.2.3` and
`2.0.0`, and a loopback index. It shadows common system package-manager commands
and installs a logging `pipx` wrapper, then asserts no native command ran and no
`pipx install|uninstall|upgrade` was attempted during the refusal.

## What the 25 checks mean

1. `primary` installs `depengine-shared-target-026==1.2.3` through depengine and
   is recorded as managed.
2. `alias` declares the same package at `2.0.0`. `why alias` reports
   `shared_declared_target`; `install --only alias` exits 1 naming `primary`.
3. The venv stays at `1.2.3`, `alias` is not tracked, `primary` keeps its record,
   and the logging wrapper shows **no pipx mutation attempt** during the refusal.
4. `forget primary` drops metadata only and keeps the venv. A following
   `install alias` is still refused, now as an untracked replacement.
5. Only after an explicit `pipx uninstall` by the operator does
   `install --only alias` succeed at `2.0.0`.

## Baseline comparison

Against a binary built from `HEAD` before the delivery 025 change, the same
probe fails exactly three checks: `why` reports `would_install` instead of
`shared_declared_target`, the refusal does not name `primary`, and the machine
class is absent. pipx state stayed unchanged in that baseline too — the pre-fix
path was fail-closed only by accident (`replacement requires tracked state`),
which is why 025 is a diagnostic and defense-in-depth change rather than a
reproduction of a destructive mutation.

## Scope and limits

Declared method kind plus package specifier only. Cross-manager aliases,
alternate package names, `PATH`/executable collisions, legacy records without
package metadata, and independent state roots remain unproven. Already-satisfied
targets still report `already installed` because they mutate nothing. Cross-state
ownership ([024](../2026-11-22-cross-state-ownership-024.md)) and the ADR-010
admission protocol are out of scope.
