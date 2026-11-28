# Comparative partial install 042: a real manager that keeps its package entry

Status: **investigation; Gate C's surviving-partial-install branch on a non-npm backend**

Date: 2026-11-27

Code baseline: working tree at delivery 041, metapac 0.10.3, Debian 12 container with apt 2.6.2 and dpkg 1.21.23

Evidence: [probe, image and raw transcripts](gatec-apt-partial-042/README.md)

Scope: one Linux container host, one locally served apt package, one logical
tool. No host mutation outside the containers.

## Why this exists

[035](2026-11-26-partial-failure-comparison-035.md) measured the mutate-then-fail
branch on npm 9, which removes its staging entry, so the surviving effect was
external to the manager. It named the next experiment explicitly: **a manager
that leaves its own package entry behind**, and a **real non-npm backend**. Both
are satisfied here by a Debian package whose maintainer `postinst` writes an
attempt line and exits 42; dpkg keeps the package as
`iF install ok half-configured`.

## Method

A local apt repository serves `depgatec 1.0.0`. Its `postinst` appends one line
to `/var/lib/depgatec/attempts` and exits 42, so every repeated configuration
run is visible in the count. Each scenario uses a fresh container; each tool
uses its own configuration and state root. The commands and full transcripts
are in `observed.json`.

| # | Scenario | What is measured |
|---|---|---|
| 1 | depengine install, retry, `forget`, install again | exit codes, dpkg state, attempt count, persisted state, `status`, `audit`, `why`, repair guidance |
| 2 | metapac sync twice, `unmanaged`, `clean` | exit codes, dpkg state, attempt count, what a second sync claims, what clean removes |
| 3 | plain apt twice | the manager-behavior control for repetition |

## Observations

| Fact | depengine | metapac 0.10.3 | plain apt |
|---|---|---|---|
| First attempt exit | 1, `install outcome unknown after invoking native` | 1, `command failed: "apt-get install --yes depgatec"` | 100 |
| dpkg state after failure | `iF install ok half-configured` | same | same |
| postinst runs | 1 | 1 | 1 |
| Durable record of the unfinished attempt | `install_attempts.depgatec` with method and start time | none | none |
| Second attempt without operator action | **refused**, exit 3, no apt invocation | `sync` exits **0**: "nothing to install as there are no missing packages" | `apt-get install` exits 100 and re-runs the postinst |
| postinst runs after that attempt | **1** (unchanged) | **1** (unchanged, but reported as complete) | **2** |
| Read-only view of the residue | `audit` reports `E_INSTALL_ATTEMPT_UNRESOLVED` and `W_TOOL_MISSING`; `why` reports `install_attempt_unresolved`; `status` says `missing` | `unmanaged` lists only `ca-certificates`, `dpkg-dev`; the declared but unfinished package is invisible | apt: "1 not fully installed or removed" |
| Explicit release / cleanup | `forget` then install: exit 1, no mutation, names the dpkg state and `dpkg --configure -a` / `apt-get install -f` | `clean` with an empty group removes `depgatec`, `ca-certificates` and `dpkg-dev`, exit 0 | none |

Two details matter:

- **metapac's second sync is a false success on a package it declared.** dpkg
  still reports the package as present and half-configured, the maintainer
  script never ran a second time in that attempt, and metapac prints "nothing
  to install". Its `clean` then removes packages the image installed and
  metapac never installed. That is metapac's documented ownership model
  ("uninstall unmanaged packages"), recorded here as the ownership consequence,
  not as misuse.
- **depengine's refusal was correct but its recovery was a dead end before this
  delivery.** After `forget`, the next install failed with
  `native: desired state unknown: package status is incomplete or unsupported`
  and gave no next step: `remove` also fails closed on `unknown`, so the
  operator could only guess that dpkg needed repair. Delivery 042 keeps the
  fail-closed behavior and replaces that message with the dpkg state
  (`iF install ok half-configured`) and the repair commands
  (`dpkg --configure -a`, `apt-get install -f`, or removing the package with
  the package manager).

## What this establishes

- **Gate C's surviving-partial-install branch is measured** on a real native
  backend: depengine neither adopts the half-configured package nor re-runs its
  maintainer script, while the closest declarative alternative reports success
  on the same state and apt itself repeats the failing configuration.
- **A real non-npm backend is covered** (apt/dpkg), extending 033/035's npm and
  pipx evidence.
- **The safety difference has a cost and a former hole.** Fail-closed behavior
  left the operator without a repair path after `forget`; delivery 042 fixes the
  diagnostic, not the policy.

## What this does not establish

- One fixture, one manager, one image, root, clean database; no version pin,
  source, `when`, batch, cross-state, Windows or Termux scenario.
- No successful manual repair is demonstrated: the postinst always fails, so
  `dpkg --configure -a` cannot end in a configured package here.
- The metapac comparison runs its documented `clean`; the destructive removal
  is a difference in ownership semantics, not proof of a defect.
- `audit` and `status` reconcile only tools with tracked state. After `forget`,
  the half-configured package is reported as `missing` with an install
  remediation, while `why` names the unresolved manager state. The operator is
  not stuck (the install error carries the repair command), but the report's
  first suggestion is a dead end; tracked as `dep-3sf`.
- Gate D (maintenance cost) remains unmeasured and is not improved by this
  probe.

## Decision input

The viability bet survives its strongest test so far: on a real native manager
that leaves its own inventory entry behind, depengine preserves the unknown
outcome and refuses to repeat the installer, while metapac treats the same
state as complete and its cleanup crosses ownership boundaries. This supports
continuing the narrow, correctness-first work under the feature freeze. It does
not lift the freeze: Gate D still counts against depengine, and
Windows/Termux/native-version coverage remain open.
