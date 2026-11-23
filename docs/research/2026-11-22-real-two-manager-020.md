# Delivery 020 — Real npm and pipx: two-way method identity and lifecycle

**Baseline:** delivery 019, commit `c1c49b8b`.
**Date:** 2026-11-22 (America/Recife).
**Scope:** evidence-only release-gate acceptance; no production changes,
recipes, new methods or compatibility expansions.

## Question

The real npm integrations in deliveries 018–019 exercised pipx only as an
ineligible or guarded fallback. Is the 016 protection against an implicit
cross-manager preference switch still effective when **both candidate
managers actually install, report inventories and remove packages**?

## Execution and evidence

The [020 probe](real-two-manager-020/README.md) builds a disposable npm tarball
and an offline wheel for pipx, uses loopback indexes and separate npm/pipx
installation directories, and runs the real depengine CLI. One logical schema
tool, `probe`, is configured with both candidates; each method installs a
**different physical distribution name** in its own ecosystem. Each method
requests its exact version `1.2.3`.

Executed on Debian 13 with npm 10.9.2 and pipx 1.7.1. Two independent fresh
runs each passed **41/41 assertions**, with byte-identical
[normalized evidence](real-two-manager-020/observed.json).

Observed sequences:

| Sequence | Observed result |
| --- | --- |
| npm install → status | Real npm inventory and executable show 1.2.3; state tracks npm; status satisfied |
| npm → pipx preference change | `why` reports `tracked_method_conflict`; install exits 1; both inventories and npm ownership unchanged |
| npm remove | Real npm removes distribution; depengine state clears |
| pipx install → status | Real pipx inventory and executable show 1.2.3; state tracks pipx; status satisfied |
| pipx → npm preference change | `why` reports `tracked_method_conflict`; install exits 1; both inventories and pipx ownership unchanged |
| pipx remove | Real pipx removes distribution; depengine state clears |
| Isolation and bootstrap | No native package-manager guard invoked; pipx's shared pip wheel fetched only from loopback |

An initial prototype couldn't install via pipx because pipx upgraded its
shared `pip >= 23.1` library from the isolated index, which lacked a pip wheel.
The accepted fixture includes the existing host wheel served via loopback.
**Do not count that fixture issue as a depengine regression.**

## What this proves, and what it does not

This is positive evidence for **bidirectional tracked-method protection**
between real npm and real pipx, their normal state lifecycle, and exact
method-local version checks on this one Linux host. It does not test
physical collision between two managers, simultaneous installs, migrations,
external preinstalled-package adoption, abrupt process termination,
partial mutation by pipx, or native package management. It does not remove
the need for isolated OS images and other-host release gates. Method ordering
alone does not establish global ownership.

**Next proposed gate (021):** bounded process-interruption and recovery
probes with these same disposable ecosystems. Record the exact termination
point, observed physical inventory, persisted state and what a second
invocation is allowed to do; do not guess what survived an interrupted
external command. New-feature freeze remains in effect.
