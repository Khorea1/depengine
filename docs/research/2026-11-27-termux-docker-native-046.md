# Termux native lifecycle in the published Termux Docker rootfs

Status: **test evidence, not a support-boundary change**

Date: 2026-11-27

Image: `termux/termux-docker:latest`, digest
`sha256:73aa93afdabb14868f3f4b6e76c8124309af261c41743d5dc103bdc450be678e`
(amd64, 47 MB). depengine at `6b27ad4`, built with `CGO_ENABLED=0`.

## What was run

The same `tests/platform/native-lifecycle.sh` harness used by Fedora and Alpine:
validate the fixture, assert the package is absent, install through depengine,
verify with a live dpkg-backed check and `status`, reinstall idempotently,
remove, and verify absence. Fixture: the existing `tests/platform/fixtures/termux-native.toml`
declares `figlet` with `method_only = ["native"]`, so the Docker and Android
Termux layers use the same lifecycle contract.

```sh
docker compose -f tests/integration/docker-compose.yml build termux-native
docker compose -f tests/integration/docker-compose.yml run --rm termux-native
```

The image has no `/tmp`; its entrypoint runs as root and switches to uid 1000
with a clean environment. The compose service copies the fixture to `$TMPDIR`
and exports `DEPENGINE_BIN`/`DEPENGINE_NOSUDO` inside the command
(`tests/integration/Dockerfile.termux` builds the static binary).

## Observed

Host detection inside the container:

```
target        termux (termux) · x86_64
detection     termux (high)
container     yes
android       yes
Managers
  default       pkg (available)
  available     apt, apt-get, pkg
Elevation     root no, required no
```

Lifecycle:

```
✓ schema is valid
✗ desired state absent: package is absent from the healthy dpkg status database
syncing package index...
✓ depengine-termux-smoke: installed via pkg
✓ satisfies desired state (via native)
✓ already installed (pkg)                 # idempotent reinstall
INFO removed tool=depengine-termux-smoke method=native
✗ desired state absent: package is absent from the healthy dpkg status database
Native lifecycle smoke test passed for depengine-termux-smoke.
```

The first install took about 33 s including the 606 kB `pkg update` index
fetch; the idempotent reinstall took 1.66 s. `pkg` is apt-backed, and observation used the
shared dpkg protocol.

## Limits

- x86_64 Termux rootfs, not an Android app sandbox, emulator, or real device.
  SELinux/app-data exec rules and Android lifecycle behaviour are not covered.
- The interactive `android` APK handoff and `termux-open` remain covered only by
  the Android job's closer approximation.
- One package, one manager, rootfs-level uid 1000, clean container, no
  pin/source/`when`/batch/cross-state scenario.
- The cross-state `TMPDIR`/config-namespace lock question in `dep-1xv` is not
  answered: the container has a normal writable prefix and no second namespace.
- Package availability and index contents are whatever the Termux mirror
  serves at run time; the CI job therefore needs network like the other
  integration services.

## Consequence

Termux detection and the real `pkg` install/observe/idempotency/remove
lifecycle now run in CI without an emulator. That reduces the Termux row of the
native matrix from "unverified" to "container-verified"; it does not make
Termux cross-state ownership or Android app-sandbox behaviour verified.
