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

| Level | Meaning |
|---|---|
| **A — real host or VM** | The Go suite and a native package lifecycle ran on the target OS in CI. |
| **B — container lifecycle** | A real package manager ran in a disposable container image. Real manager behavior, amd64 rootfs, one package, no desktop session. |
| **C — planning only** | `install --dry-run`, `why` and adversarial validation only; no package mutation. |
| **D — unvalidated** | Shipped/compiled but not exercised end to end. Do not treat as supported behavior. |

`install` here always means the full lifecycle harness
(`tests/platform/native-lifecycle.sh`): validate, install, live `check`,
`status`, idempotent reinstall, `remove`, and confirmed absence. Policy means
the fixture in `tests/crossplatform/policy.toml`: selective roots, transitive
`requires`, `method_prefer` and fallback, and `method_only`.

## Priority targets

| Target | Priority | Current evidence (2026-12-01) | Limits |
|---|---|---|---|
| **Arch Linux** | 1 | Level B: `archlinux:latest` cross-platform suite — real pacman install/remove of `zsh`, adversarial validation, and the policy/fallback fixture. | Rolling image; one package; no AUR/paru lifecycle in this run. |
| **Debian** | 1 | Level B: `debian:latest` cross-platform suite — real apt install/remove, adversarial validation, policy/fallback fixture. | Rolling image; one package; no desktop/systemd services. |
| **Linux Mint** | 1 | Level A (Mint 22.3, unprivileged vendor namespace, 2026-11-30): a real HTTP/tar.xz install, frozen replay, mode preservation, idempotent reinstall and removal of `wt` matched its upstream SHA-256. Native apt lifecycle is covered by Debian. | The Mint run used a disposable namespace, not a full desktop session, and did not install a native package through Mint's own apt. Treat Mint as covered by Debian evidence plus one artifact-lifecycle pilot. |
| **Termux** | 1 | Level A/B (x86_64 rootfs): real `pkg` lifecycle of `figlet`, and policy/fallback after `pkg update`. Android emulator CI also checks runtime detection. | The rootfs is not the Android app sandbox: SELinux, real-device exec rules and the interactive APK handoff are unverified. A fresh rootfs has no synced index, so policy checks must run `pkg update` first. `install --dry-run` and `update` name the unsynced index instead of claiming the package is absent upstream; `update` never syncs the index, so it needs `pkg update` (or a prior `install`) first. |
| **Windows** | 1 | Level A in CI (`windows-latest`): unit/race suite, adversarial validation and a real Chocolatey lifecycle of `winfetch`. | `winget`, Scoop, MSI, MSIX/AppX and portable `.exe` payloads are **not** in that lifecycle. Windows evidence was not reproduced in the 2026-12-01 local session. |

## Secondary and community targets

| Target | Evidence | Limits |
|---|---|---|
| macOS | Level A in CI (`macos-latest`): unit/race suite, adversarial validation, real Homebrew lifecycle and a missing-package failure probe. | Homebrew only; MacPorts (`port`), PKG and DMG lifecycles are not in that job. |
| Fedora, Alpine | Level B: cross-platform suite plus real native lifecycles; the same suite as Arch/Debian covers policy/fallback. | One package per container. |
| openSUSE Tumbleweed | Level B: real zypper lifecycle. | Rolling tag; results tied to image date. |
| Void (musl) | Level B: real xbps lifecycle after index sync. | One Void variant; glibc xbps is not separately exercised. |
| OpenWrt 24.10 / 25.12 | Level B: real opkg and apk lifecycles on rootfs images. | amd64 roots, no procd/overlayfs, no in-place opkg→apk upgrade. |
| BusyBox, no manager | Level B: native reports unavailable and install skips without a fabricated mutation. | Smoke scope only. |
| FreeBSD / OpenBSD / NetBSD | Level A in CI VMs: Go suite, adversarial validation, and pkg/pkg_add/pkgin lifecycle plus a missing-package probe. | VM images, amd64, one package; no ports build. |
| Android runtime | Level A in CI emulator: the CLI runs and detects Android. Separate from Termux's package manager. | Detection smoke; no package manager lifecycle. |

## Dotfiles workflows

The dotfiles repositories (Tuckr, Just, `depends.toml`) are external to this
repository and were not present in the 2026-12-01 workspace. Their real
groups, hooks and bootstrap flows are therefore **not** re-exercised here.
Earlier evidence is recorded in
[decision 050](research/2026-11-29-product-scope-050.md) and
[decision 051](research/2026-11-30-product-convergence-051.md); an interrupted
Mint follow-up did not reach installation and is not counted as passed. This
remains an open gap for the stabilization task, not a claim of coverage.

## Maintenance effort

The only measured baseline is investigation 045 (2026-11-27, depengine
`698ffab`): 12.4x metapac's production lines, ~2,170x its test lines, ~1.6x its
per-manager backend lines, and roughly 67x its backend production-line churn
over the same window. That measurement compares initial construction with a
mature alternative, so it bounds current cost, not a steady state. See
[Gate D](research/2026-11-27-gate-d-maintenance-045.md).

The post-convergence usage window that would measure real maintenance was not
started: the owner declined it on 2026-11-29 and the four-hour weekly budget
remains a reference ceiling, not an approved measurement plan. No minute-per-
task or defect-per-release data exists yet. This page must be updated from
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
