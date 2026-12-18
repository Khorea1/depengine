# Native platform smoke tests

The target-platform CI jobs also run `tests/crossplatform/validation-adversarial.sh`
against a binary built for that OS. This validation-only replay reuses the canonical
fixtures and checks CLI diagnostics and exit behavior; it does not invoke a package
manager. The existing Linux Docker matrix continues to run the same script through
`tests/crossplatform/test.sh`.

`native-lifecycle.sh` is a POSIX `sh` harness that exercises the same minimal
lifecycle contract against a real package manager on an ephemeral native
runner:

1. validate the fixture;
2. assert the package is initially absent;
3. install it through depengine;
4. verify it with a live adapter check and read status;
5. install it again to exercise idempotency;
6. remove it and verify it is absent again.

Each platform fixture should use a small package that is not part of the runner
image. The harness refuses to continue when the package is already installed so
it never removes software it did not install itself.

The harness isolates depengine config and state through temporary
`XDG_CONFIG_HOME` and `XDG_STATE_HOME` directories. Package-manager mutations
still happen on the runner or VM itself, so this suite is intended for
disposable environments.

The integration Docker Compose suite runs the same harness against real Fedora
dnf5 and Alpine apk through its `fedora-native` and `alpine-native` services.
Those services copy the fixture to `/tmp/schema.toml` first because update and non-dry-run install use a transaction sidecar beside the
selected lockfile, and the mounted repository is read-only.

The `termux-native` service runs the same lifecycle against real Termux `pkg`
in the published `termux/termux-docker` rootfs. The Termux image has no `/tmp`,
its entrypoint switches to uid 1000 with a stripped environment, and its prefix
is `/data/data/com.termux/files/usr`; the service therefore copies the fixture
to `$TMPDIR` and sets `DEPENGINE_BIN`/`DEPENGINE_NOSUDO` inside its command.
The binary is built statically (`CGO_ENABLED=0`) because the prefix does not
provide glibc. This validates Termux detection, the `pkg` manager, dpkg-backed
observation, idempotency and removal in an x86_64 container. It is **not** the
Android app sandbox or an emulator, does not exercise SELinux/app-data exec
rules, and does not cover the interactive `android` APK handoff; the APK layer
in the Android job remains the closer approximation for those.

The `openwrt-opkg-native` and `openwrt-apk-native` services run the lifecycle
against OpenWrt 24.10 and 25.12. OpenWrt 25.12 replaced opkg with apk, so
depengine resolves it to the separate `openwrt` clan (24.10 stays `opkg`); the
service creates `/var/lock` because the rootfs image has no writable tmpfs
there. The `void-native` service uses `void-musl-busybox` and covers xbps after
`xbps-install -S`; the `opensuse-native` service covers zypper on Tumbleweed.
`busybox-no-manager` has no package manager at all and runs
`no-manager-smoke.sh`, which asserts that native is reported unavailable and
that no step claims "would install". All five use the shared
`Dockerfile.static` with a `BASE_IMAGE` argument so the Go build is reused.

`native-failure.sh` complements the success lifecycle with a package name
reserved for the test suite. It attempts installation through the real native selection path, then proves
that live observation remains absent and no removable tracked state was
committed. Candidate exhaustion and manager errors are both valid outcomes.

Current native lifecycle coverage uses `native-hello.toml` on the
GitHub-hosted macOS runner (Homebrew) and the real FreeBSD VM (`pkg`).
OpenBSD uses `openbsd-pkgadd.toml` against `pkg_add`, NetBSD uses
`netbsd-pkgin.toml` against `pkgin`, and Windows uses
`windows-choco.toml` against Chocolatey. The BSD jobs also run the Go test
suite inside their VMs, so support is validated beyond cross-compilation.

Android has two real-emulator layers in the same job. The first cross-builds
the CLI with the Android NDK, executes it through ADB, and asserts that
depengine's own OS detection resolves the device as Android. The second installs
a pinned official Termux GitHub-debug APK and reuses the native lifecycle
harnesses inside the app sandbox to exercise the real Termux `pkg`
install/check/idempotency/remove contract plus failed-install state handling.
The Android APK adapter's interactive package-installer handoff remains outside
this automated lifecycle coverage.


`native-rpm-smoke.sh` is a disposable-container conformance probe for RPM-backed
observation. It probes installed and absent packages, an unavailable database
whose target and sentinel both report absence, a malformed query that emits a
diagnostic while the sentinel succeeds, and a damaged database through
depengine status/remove. The final check requires unknown/broken state and
retained tracking. Build the CLI from the repository root, then run one fresh
container per image (the script damages its database):

```sh
go build -o /tmp/depengine-rpm .
docker run --rm -e DEPENGINE_BIN=/depengine -v /tmp/depengine-rpm:/depengine:ro -v "$PWD/tests/platform/native-rpm-smoke.sh:/probe.sh:ro" --entrypoint /bin/sh fedora:latest /probe.sh dnf bash
docker run --rm -e DEPENGINE_BIN=/depengine -v /tmp/depengine-rpm:/depengine:ro -v "$PWD/tests/platform/native-rpm-smoke.sh:/probe.sh:ro" --entrypoint /bin/sh opensuse/leap:15.6 /probe.sh zypper bash
```

The probe records RPM/backend versions and verifies a target and sentinel query
through the same production adapter used by default native and explicit dnf /
zypper methods. Container results currently establish Fedora RPM 6.0.2 with
SQLite and openSUSE Leap 15.6 RPM 4.14.3 with NDB; they do not imply conformance
for unprobed RPM releases or other distributions.

## Real npm recovery without a project lock

`npm-recovery.py` exercises the policy/reproducibility separation from
[decision 050](../../docs/research/2026-11-29-product-scope-050.md) with real
npm and a dependency-free fixture served by a loopback registry. Run on a
disposable Linux host with Python 3.11+, Node.js and npm on PATH:

```sh
go build -o /tmp/depengine-recovery .
python3 tests/platform/npm-recovery.py /tmp/depengine-recovery
```

Add `--compare-lua` to any of the three npm scenarios to repeat it with the
[external adapter](../../docs/design/lua/npm.md) and compare the npm lock entry
and script effects. The first two scenarios also replay the unchanged frozen
lock in both directions and check removal across implementations.

The probe creates a temporary HOME, XDG roots, npm prefix and cache; it does
not use an external registry or sudo. It checks both candidates are eligible,
then makes the npm postinstall verify the durable attempt, write an external
marker and exit 42. The next install must refuse without re-running the hook,
changing state or reaching the HTTP fallback. An independently installed HTTP
tool must survive blocked `remove`, `remove --all --force` and `undo`; dry-run
removal and snapshot listing remain available. After checking npm inventory,
repairing the fixture effect and explicitly forgetting the attempt, the probe
installs, repeats, generates a v2 lock through `update`, replays frozen and
removes. It then undoes the independent HTTP installation. It checks the exact
lock identity and unchanged lock bytes.

Run the separate abrupt-termination scenario (also requires procps `ps`):

```sh
python3 tests/platform/npm-recovery.py /tmp/depengine-recovery --interrupt
```

The fixture pauses inside the real npm postinstall after writing its marker.
The harness sends SIGKILL only to depengine and confirms the hook is still
running. A fresh install must refuse while the manager is active. After the
harness releases the hook and the isolated process session has no live members,
real npm inventory must show the package present; another install must still
refuse without adoption or fallback. The harness manually removes the package
and repairs the marker before `forget`, then repeats the successful lifecycle.
It kills remaining fixture processes on failure. The two modes cover real npm
on Linux, not power loss, native-manager recovery or other platforms.

Run the replacement crash-recovery scenario:

```sh
python3 tests/platform/npm-recovery.py /tmp/depengine-recovery --replace
```

The fixture builds three versions of the same package. Each postinstall inspects
`state.json` and exits 91 unless the boundary it expects is present: an ordinary
`install_attempts` entry for the baseline install, a
`replacement_transactions` entry without an attempt for upgrade installs. The
probe installs and pins one version, retargets the v2 lock to the next, then
pauses the replacement postinstall and SIGKILLs only depengine. The WAL must
record the `installing` phase, the old tracked version must already be gone, the
lock must be unchanged, and each hook must have run exactly once. While the
hook survives, `why --json` reports `replacement_recovery_pending`, and
`remove`, `remove --all --force` and `forget` must all refuse with exit 3;
`undo --list` stays available. After the orphaned hook completes, the next
install records the externally completed install without replaying it. The
probe then retargets the lock again, makes the replacement hook fail with exit
42, and confirms that the failed upgrade keeps the WAL and leaves no installed
identity. Recovery retries the install, re-runs the failed hook, and still
refuses with exit 3 while the recorded failure remains; once the fixture is
repaired the retry commits the exact pinned target, preserves the lock, and
removal releases the package and tracking. No fallback source is ever used.

npm 12 blocks install-time lifecycle scripts by default and still exits 0, so a
silently incomplete install would be possible. depengine therefore passes
`--allow-scripts=<requested dependency>` on global installs. The flag is
accepted by npm 10 and 11 and only authorizes the requested package's scripts;
`--ignore-scripts` and a user's stricter `allowScripts` policy still take
precedence. The harness requires a current npm and fails if the fixture hook
does not run.

## Real dnf-copr preparation crash recovery

`preparation-recovery.sh` covers the other durable WAL: a source-preparation
journal left in the `applying` phase by an abrupt exit. It runs one disposable
Fedora container against a real Copr project, so it needs Docker or Podman and
network access:

```sh
go build -o /tmp/depengine .
DEPENGINE_BIN=/tmp/depengine tests/platform/preparation-recovery.sh
```

The script builds a static binary unless `DEPENGINE_BIN` is set; `IMAGE`, `COPR`
(default `seaweed/starship`) and `PACKAGE` (default `starship`) may be
overridden. Inside the container a pass-through `dnf` wrapper performs the real
`dnf copr enable`, records it, and pauses, so depengine is killed after the host
mutation but before the journal is confirmed. The harness asserts that the real
manager process survives, that state records `applying` for `source-0` with no
installed tool, that `why` reports `preparation_recovery_pending` and `audit`
reports `E_PREPARATION_RECOVERY_PENDING`, and that `remove` refuses with exit 3.
Recovery then rolls back the unclaimed source and the resumed install prepares
it again (the observed mutation sequence is enable, remove, enable), installs
the package, claims the source, and reports `already installed` on a repeat.
Removal releases both the package and the depengine-owned Copr repository.

This exercises Fedora's dnf5 copr plugin, which rejects `dnf copr list --enabled`;
the source manager probes with `dnf copr list` and accepts only repositories that
are not reported as disabled. The harness covers one manager on one image, not
power loss, apt/dnf-copr/brew/scoop preparation recovery on other hosts, or other
platforms.
