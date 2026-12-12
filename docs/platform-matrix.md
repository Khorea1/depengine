# Platform support matrix

This page records **which flows were exercised, where, and with what
limitations**. It separates investment priority from evidence: a target can be
a priority and still be partly unvalidated.

Decision 051 orders investment as Arch, Debian/Mint, Termux, Windows; WSL
follows its Linux environment. macOS and other Linux distributions are
secondary; BSD and specialized environments are community priorities. That
order is not a support promise and does not authorize withdrawing untested
support. See [decision 051](research/2026-11-30-product-convergence-051.md).

## Evidence levels

A row gets the level of the lifecycle it actually exercised. A priority target
can carry lower-level evidence, and a detection-only or dry-run-only check is
never Level A.

| Level | Meaning |
|---|---|
| **A — target host or VM** | The Go suite and a native package lifecycle ran on the target OS on a real host or CI VM. |
| **B — isolated real lifecycle** | A disposable container, rootfs, or user namespace ran a real install and removal (package manager or artifact), but not a full target-host lifecycle. |
| **C — planning, detection or refusal** | `install --dry-run`, `why`, adversarial validation, runtime detection, or a no-mutation refusal only; no install or removal. |
| **D — unvalidated** | Shipped/compiled but not exercised end to end. Do not treat as supported behavior. |

A native `install` here means the full lifecycle harness
(`tests/platform/native-lifecycle.sh`): validate, install, live `check`,
`status`, idempotent reinstall, `remove`, and confirmed absence. A Level B
artifact lifecycle (for example the Mint HTTP/tar.xz pilot) is real mutation
without a native package manager. Policy means the fixture in
`tests/crossplatform/policy.toml`: selective roots, transitive `requires`,
`method_prefer` and fallback, and `method_only`.

## Priority targets

| Target | Priority | Current evidence (2026-12-12) | Limits |
|---|---|---|---|
| **Arch Linux** | 1 | Level B: `archlinux:latest` cross-platform suite — real pacman install/remove of `zsh`, adversarial validation, and the policy/fallback fixture. Separate containers ran full AUR lifecycles with `paru` for `yay-bin` and `yay` for `paru-bin`, as an unprivileged user with passwordless sudo. | Rolling image; one package per lifecycle; AUR execution depends on third-party recipes. An incomplete pacman index stops native resolution; run `sudo pacman -Syu` before retrying. |
| **Debian** | 1 | Level B: `debian:latest` cross-platform suite — real apt install/remove, adversarial validation, policy/fallback fixture. | Rolling image; one package; no desktop/systemd services. |
| **Linux Mint** | 1 | Level B: Mint 21.3 and 22.3 build-image containers ran the native apt lifecycle for `figlet` and passed the policy/fallback planning fixture. The same planning fixture also passed on a Mint 22.3 amd64 host with isolated configuration and state. A separate unprivileged namespace exercised HTTP/tar.xz installation, frozen replay and removal of `wt`. | The build images initially identified as Ubuntu; the container runs installed Mint's `base-files` and `mint-info-cinnamon` before testing. The host run was planning only, not a package lifecycle or desktop test; each container lifecycle covered one package. |
| **Termux** | 1 | Level B (x86_64 rootfs): real `pkg` lifecycle of `figlet`, and policy/fallback after `pkg update`. Android emulator CI separately checks runtime detection at Level C. | The rootfs is not the Android app sandbox: SELinux, real-device exec rules and the interactive APK handoff are unverified. A fresh rootfs has no synced index, so policy checks must run `pkg update` first. `install --dry-run` and `update` name the unsynced index instead of claiming the package is absent upstream; `update` never syncs the index, so it needs `pkg update` (or a prior `install`) first. |
| **Windows** | 1 | Level A in CI (`windows-latest`): unit/race suite, adversarial validation and a real Chocolatey lifecycle of `winfetch`. | `winget`, Scoop, MSI, MSIX/AppX and portable `.exe` payloads are **not** in that lifecycle. Windows evidence was not reproduced in the 2026-12-01 local session. |

## Secondary and community targets

| Target | Evidence | Limits |
|---|---|---|
| macOS | Level A in CI (`macos-latest`): unit/race suite, adversarial validation, real Homebrew lifecycle and a missing-package failure probe. | Homebrew only; MacPorts (`port`), PKG and DMG lifecycles are not in that job. |
| Fedora, Alpine | Level B: cross-platform suite plus real native lifecycles; the same suite as Arch/Debian covers policy/fallback. | One package per container. |
| Rocky Linux 9.9 / 10.3 | Level B: DNF lifecycle of `tree` and policy/fallback planning in amd64 containers after metadata refresh. | One package per container; no full host or desktop. |
| openSUSE Tumbleweed / Leap 15.6 / Leap 16.0 | Level B: real zypper lifecycles; both Leap containers installed, checked, reinstalled and removed `tree`. Tumbleweed and Leap 16.0 also passed policy/fallback planning after repository refresh; `gawk` was installed for that fixture. | Tumbleweed is rolling; one package per lifecycle, no full host or desktop. |
| Void (musl and glibc) | Level B: real xbps lifecycles and policy/fallback planning after index sync, using the musl/BusyBox and glibc container images respectively. The glibc lifecycle installed, checked, reinstalled and removed `tree`. | One package per container; no full host or desktop. |
| OpenWrt 24.10 / 25.12 | Level B: real opkg and apk lifecycles and policy/fallback planning on rootfs images after index sync. The planning run created `/var/lock` for opkg in the disposable 24.10 rootfs. | amd64 roots, no procd/overlayfs, no in-place opkg→apk upgrade. |
| BusyBox, no manager | Level C: native reports unavailable and install skips without a fabricated mutation. | Smoke scope only; no install or removal. |
| FreeBSD / OpenBSD / NetBSD | Level A in CI VMs: Go suite, adversarial validation, and pkg/pkg_add/pkgin lifecycle plus a missing-package probe. | VM images, amd64, one package; no ports build. |
| Android runtime | Level C in CI emulator: the CLI runs and detects Android. Separate from Termux's package manager. | Detection smoke; no package manager lifecycle. |

## Dotfiles workflows

From 2026-12-06 onward, disposable and emulated environments exercised the
`lf` dotfiles workflow across Linux distributions, Termux, and Wine. Results
include successful installs, repeat installs, live checks and unlinking, as
well as blocked or incomplete runs. Many depended on local schema, manifest,
wrapper, configuration, or Tuckr changes; some used PRoot/QEMU workarounds.
These probes are evidence about those exact inputs and environments, not
general support claims or released-dependency guarantees. The full chronology,
including revisions, hashes, outcomes and limitations, is in the
[dotfiles platform-workflow evidence record](research/2026-12-12-dotfiles-platform-evidence.md).

## Maintenance effort

The only measured baseline is investigation 045 (2026-11-27, depengine
`698ffab`): 12.4x metapac's production lines, ~2,170x its test lines, ~1.6x its
per-manager backend lines, and roughly 67x its backend production-line churn
over the same window. That measurement compares initial construction with a
mature alternative, so it bounds current cost, not a steady state. See
[Gate D](research/2026-11-27-gate-d-maintenance-045.md).

The post-convergence maintenance measurement window runs from 2026-12-12 through
2027-01-11. No measurements were recorded at the start. Record real tasks,
active time, problems and mitigations during the window. Four hours per week
remains a reference, not a budget or a measured result. Update this page from
actual usage, not estimated effort.

## Reproducing this evidence

```sh
# Arch, Debian, Fedora, Alpine: real native install plus planning policy.
docker compose -f tests/crossplatform/docker-compose.yml run --build --rm debian
docker compose -f tests/crossplatform/docker-compose.yml run --build --rm arch

# Termux: real pkg lifecycle and the planning policy on the same rootfs.
docker compose -f tests/integration/docker-compose.yml run --build --rm termux-native
docker compose -f tests/integration/docker-compose.yml run --build --rm termux-policy
```

Docker is required. The suites fail instead of reporting a false green when it
is unavailable. CI is authoritative for Windows, macOS, BSD, Android and the
full Linux matrix.

## What this page does not establish

- It does not prove cross-platform parity for a recipe or adapter.
- Passing one package does not cover every output format of a manager.
- A container is not a desktop, a router, a phone or a Windows host.
- Policy planning is not installation success on the same host.
