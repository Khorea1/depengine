# 025 — Install-side shared declared target with real npm

This **real-manager, isolated experiment verifies a refusal**, not a complete
physical-ownership guarantee. It was executed against npm with a local loopback
registry. No public network, system package manager or machine-global npm
prefix is required.

## Run

With a Go 1.27+ build of depengine and npm available:

```sh
go build -o /tmp/depengine-shared-target-025 .
python3 -B docs/research/shared-target-install-025/probe.py \
  --binary /tmp/depengine-shared-target-025 \
  --out /tmp/depengine-shared-target-025-run
```

The output directory **must not exist**. The probe creates its own `HOME`,
`XDG_CONFIG_HOME`, `XDG_STATE_HOME`, npm prefix, npm cache, two disposable
package versions, and a local loopback registry. It shadows common system
package-manager commands, records calls to the shadows, and asserts none was
called. Run only after reviewing the script or inside a disposable environment.

## What the 25 checks mean

1. `primary` installs `depengine-shared-target-025@1.2.3` through depengine and
   is recorded as managed.
2. `alias` declares the same npm package at `2.0.0`. `why alias` reports
   `shared_declared_target`; `install --only alias` exits 1 with the same
   conflict, naming `primary`.
3. The installed package **stays at 1.2.3**. `alias` is not tracked, `primary`
   keeps its record, and no second install appears.
4. `forget primary` drops metadata only and keeps the package. The following
   `install alias` is still refused, now as an untracked replacement — a
   missing tracking record is not authorization.
5. Only after an explicit `npm uninstall -g` by the operator does
   `install --only alias` succeed at `2.0.0`.

## Scope and limits

The guard compares **declared method kind and package specifier** against
tracked records. It is a conservative collision signal, not proof of physical
identity or disjointness. Cross-manager aliases, alternate package names,
`PATH`/executable collisions, legacy records without package metadata, and
independent state roots remain unproven. An already-satisfied target still
reports `already installed`, because it mutates nothing.

This experiment does not exercise cross-state ownership (see
[delivery 024](../2026-11-22-cross-state-ownership-024.md)), the ADR-010
admission protocol, or native-manager mutations.
