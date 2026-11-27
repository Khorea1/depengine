# Native Fedora and Alpine verification 040: real dnf and apk lifecycles

Status: **platform verification; third and fourth native managers; no viability verdict**

Date: 2026-11-27

Code baseline: `06e80ee` (delivery 039) plus the harness and coverage changes in
this delivery

Evidence: integration services
[`fedora-native` and `alpine-native`](../../tests/integration/docker-compose.yml)
using the shared [native lifecycle harness](../../tests/platform/native-lifecycle.sh)
and the [Fedora](../../tests/platform/fixtures/fedora-native.toml) and
[Alpine](../../tests/platform/fixtures/alpine-native.toml) fixtures.

## Why this exists

[038](2026-11-26-native-arch-038.md) and
[039](2026-11-26-native-debian-039.md) established the basic native lifecycle
against real pacman and apt. The release gate still listed Fedora and Alpine as
unverified. Both are now exercised on every integration run rather than through
a one-off research probe.

## Method

One disposable container per distribution. Each service copies its fixture to
`/tmp/schema.toml` because install writes `depengine.lock` beside the schema and
the repository mount is read-only, then runs the shared harness:

1. validate the fixture;
2. prove the package is initially absent through live observation;
3. install it through depengine;
4. verify it with `--live` and read `status`;
5. install it again to exercise idempotency;
6. remove it and prove live observation no longer reports it.

Run:

```sh
docker compose -f tests/integration/docker-compose.yml run --rm fedora-native
docker compose -f tests/integration/docker-compose.yml run --rm alpine-native
```

## Observations

| Step | Fedora | Alpine |
|---|---|---|
| target | `fedora (fedora) · x86_64`, dnf5 5.4.3.0 | `alpine (alpine) · x86_64`, apk-tools 3.0.6-r0 |
| fixture validation | passed | passed |
| precondition | `tree` absent from the healthy RPM database | `tree` absent from the apk database |
| install | exit 0, `installed via dnf` | exit 0, `syncing package index...`, `installed via apk` |
| live check | satisfies desired state via native | satisfies desired state via native |
| status | `installed`, method `native` | `installed`, method `native` |
| second install | `already installed (dnf)` | `already installed (apk)` |
| remove | exit 0, manager and state cleared | exit 0, manager and state cleared |
| post-remove live check | absent | absent |

Both Compose services exited 0.

## What this establishes

- The native install/check/status/idempotency/remove path works against dnf5
  and apk, including dnf metadata resolution and the Alpine index sync.
- The same lifecycle harness used by macOS, FreeBSD, NetBSD, OpenBSD, Windows,
  and Termux also passes on Fedora and Alpine, so the coverage is durable rather
  than a one-off transcript.
- Alpine's absent observation now names the package instead of rendering an
  empty reason in `check` output.

## What this does not establish

- One package, one manager per container, root, and a clean package database.
- No version pin, source-backed install, `when`/`requires`, batch, cross-state,
  hook, interruption, or drift scenario.
- No non-root elevation path and no Windows, Termux, or WSL run.
- Passing four native lifecycles does not make a support matrix; unprobed hosts
  remain unknown. The feature freeze and ADR-010 gate remain in force.
