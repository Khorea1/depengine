# Native environments: OpenWrt 24.10/25.12, Void, BusyBox, openSUSE

Status: **test evidence and correctness fixes; the feature freeze is unchanged**

Date: 2026-11-27

Baseline: depengine at `ed58201` plus this change. Images pulled on 2026-11-27:

| Image | Manager | libc | Result |
| --- | --- | --- | --- |
| `ghcr.io/openwrt/rootfs:x86-64-openwrt-24.10` | opkg | musl | lifecycle passed |
| `ghcr.io/openwrt/rootfs:x86-64-openwrt-25.12` | apk | musl | lifecycle passed after the split |
| `ghcr.io/void-linux/void-musl-busybox` | xbps | musl | lifecycle passed after the sync fix |
| `busybox:musl` | none | musl | no-manager smoke passed after the availability fix |
| `opensuse/tumbleweed` | zypper | glibc | lifecycle passed |
| `termux/termux-docker` | pkg | bionic | lifecycle already covered by 046 |

Each lifecycle uses `tests/platform/native-lifecycle.sh`: validate, assert
absence, install, live check and `status`, idempotent reinstall, remove, assert
absence. Containers are disposable and network-backed; packages are `tree` and
`figlet` (Termux).

## Bugs found and fixed

1. **OpenWrt 25.12 was still resolved as opkg.** `ID=openwrt` mapped
   unconditionally to the `opkg` clan, so 25.12 ran `opkg` and failed with
   `exec: "opkg": executable file not found`. `ResolveFamily` now splits on the
   OpenWrt version: 24.10 and older stay `opkg`; 25.12, later versions, and
   `snapshot` resolve to the new `openwrt` clan, whose manager is apk.
   `distro_family` keeps `opkg` and `openwrt` as aliases so pre-split schemas
   still match the same lineage.
2. **`opkg status` exits 0 for an absent package.** The exit-code check made
   24.10 report every package as installed, so the harness refused to run and
   an install would be skipped. opkg installed state now uses
   `opkg status -- <pkg>` and requires exactly one stanza with the requested
   `Package` and `Status: ... installed`; empty output is absence and anything
   else is unknown. The observer is used by `check`, `observe`, dry-run
   resolution, and post-install verification, including the explicit
   `opkg = ...` method adapter.
3. **Void's first install skipped the package.** `xbps-query -R` needs a synced
   repository index, but `void` had `NeedsSync=false`; on a fresh rootfs the
   availability probe returned not-found before `xbps-install -Sy` could run.
   `void` now syncs with `xbps-install -S` before candidate checks.
4. **Void's manager name is not its executable.** `Manager.Name` was `xbps`,
   but Void exposes `xbps-install`/`xbps-query`/`xbps-remove`; the new
   availability probe rejected the manager. `Manager.Executable` plus
   `Manager.Binary()` now separate the logical name from the probe binary.
5. **A host with no package manager looked installable.** With clan `unknown`,
   `NativeAdapter.Available` returned true, so `why` said "ready to install"
   and dry-run claimed "would install" on BusyBox. Availability now requires a
   known manager whose binary is on PATH, cached once per adapter. The
   no-manager host reports `unavailable` and skips without a fabricated step.

## Evidence

Representative results:

```
OpenWrt 24.10: target openwrt (opkg), install via opkg, absent: "package is absent from the opkg status database"
OpenWrt 25.12: target openwrt (openwrt), install via apk, absent: "package \"tree\" is not installed"
Void musl:    syncing package index..., install via xbps, absent: "package \"tree\" is not installed"
openSUSE:     target opensuse-tumbleweed (suse), install via zypper, absent: healthy RPM database
BusyBox:      default (none for this host), native unavailable, 1 skipped, no "would install"
```

Compose services: `openwrt-opkg-native`, `openwrt-apk-native`, `void-native`,
`busybox-no-manager`, `opensuse-native`. The first four use the shared
`Dockerfile.static` with `BASE_IMAGE`; the Go build layer is reused across them.
The busybox service runs `tests/platform/no-manager-smoke.sh`, which also
asserts that no "would install" appears.

## Limits

- amd64 only, root containers, one package per manager, clean rootfs, network
  required. OpenWrt 25.12 was tested as a fresh install, not as an in-place
  upgrade from opkg; package-manager output changes are covered only by the
  structured observers.
- Minimal rootfs images are not routers: no procd, no overlayfs, no real
  `/var` tmpfs lifecycle. OpenWrt's `/var/lock` is created by the service
  because the rootfs image does not mount it.
- `void-musl-busybox` is one Void variant; the xbps code path is the same on
  glibc variants, but that is not separately exercised here.
- `opensuse/tumbleweed` is a rolling tag; results are tied to the image date.
- Gentoo/Portage and `scratch` were not added: emerge compiles a package and is
  heavy, and a scratch image cannot execute the binary without libc.

## Consequence

The native matrix now has real lifecycle coverage for opkg, apk outside Alpine
(OpenWrt 25.12), xbps, zypper, pkg, and a host with no manager. The OpenWrt
split and the opkg false-positive were correctness bugs, not new features, so
the freeze and ADR-010 gate remain in force.
