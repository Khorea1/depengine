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
