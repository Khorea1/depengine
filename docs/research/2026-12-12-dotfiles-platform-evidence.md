# Dotfiles platform-workflow evidence (2026-12-12)

This record preserves the detailed chronology previously maintained in
[`platform-matrix.md`](../platform-matrix.md). The runs below exercise
dotfiles workflows, often with local overlays and emulated or disposable
environments; their limits remain specific to each entry and should not be
read as broad platform-support claims.


On 2026-12-06 the real `lf` dotfiles group completed a Level B lifecycle in
Arch, Debian 13, Mint 22.3 and Termux x86_64 disposable environments. The
inputs were depengine `a6f0bf9`, dotfiles `6b3cb94` with the local
`tools/just-cli.sh` file-only installation change (SHA-256 prefix
`546bb7ea55666847`), and Tuckr 0.13.1. The committed dotfiles revision alone
does not include that change.

`bootstrap.sh` installed Just; `just setup` validated the declarations.
`depengine why lf` selected the native candidate. `just install lf` ran the
real pre-hook via pacman, apt, apt and `pkg` respectively. All 11 files linked
to their intended sources on both install and repeat install. `just uninstall
lf` removed all 11 links and preserved the executable bytes. No project lock
was generated. This exercises one group's preferred method, not fallback.

- **Mint:** the `linuxmintd/mint22.3-amd64` build image initially identified
  as Ubuntu. The counted run used Mint's packaged `base-files` and
  `mint-info-cinnamon` and reported `ID=linuxmint`, `VERSION_ID=22.3`.
  It is not a desktop-session test.
- **Termux:** the selected mirror served an inconsistent index. The official
  main repository synced with verification enabled. Tuckr was built with
  `cargo install --locked --version 0.13.1`; the passing rootfs run used the
  interpreter support loaded by Termux `login` (`libtermux-exec-ld-preload.so`).
  Without it, unmodified Tuckr 0.13.1 returned zero despite the pre-hook
  failing to launch and no links or package being installed. A repeat using
  the local Tuckr `fix/hook-exit-status` patch returned nonzero for that
  failure; with the preload enabled, install, repeat and unlink passed with
  11/11 links and retained `lf` 42-1. The patch is not an upstream release.
  No Android app sandbox was exercised.
- **Windows:** [CI at the same revision](https://github.com/Khorea1/depengine/actions/runs/47705324084/job/146258446851)
  passed the Chocolatey `winfetch` lifecycle, not the external `lf` group.
  A Windows/amd64 binary at `a6f0bf9` running under Wine 11.23 rejected
  dotfiles `6b3cb94` during `validate` (exit 2) because Unix `managed_paths`
  were treated as Windows paths. With the local validation fix, the same
  Wine probe validates the declarations with 10 checksum warnings. `why lf`
  and `install --dry-run --only lf` selected the Windows GitHub candidate;
  on Wine's C: drive, install, live check, repeat install and removal passed.
  Removal passed both with `--schema` and `--manifest` and without a schema;
  the `lf.exe` files were absent afterward. A live desired-state check after
  removal returned broken because Wine lacked `winget`, not a proven-absent
  result. On Wine's Z: drive, Go's `filepath.EvalSymlinks` failed with `Path not
  found` for a directory that `os.Stat` could read. No unsafe fallback was
  added to transaction locking. Native Windows dotfiles bootstrap, hooks,
  links and unlink remain unverified.
  Dotfiles `97395636987e` additionally declares `nsxiv` as a requirement of
  `lf`; in Wine, the unavailable native adapter prevented installation before
  the `lf` candidate was reached. The successful lifecycle above used
  `6b3cb94`, not this newer revision.

For dotfiles `97395636987e`, separate disposable Arch and Debian 13
containers installed both `nsxiv` and `lf` through depengine and passed live
checks. Debian also passed a repeat install. Removing `lf` removed its native
package and retained `nsxiv` as a prerequisite in both environments. These
checks did not run Tuckr hooks or link the group.

In the Termux x86_64 rootfs, the current `lf` dry run failed because its
required `nsxiv` package was not found. After enabling and refreshing the
Termux X11 repository in a separate disposable rootfs, `apt-cache policy`
still reported no `nsxiv` candidate. This does not establish availability on
every Termux device or repository configuration.

With the local dotfiles schema changed to gate the `lf` → `nsxiv` edge to
non-Android Unix (`depends.toml` SHA-256 prefix `616b14af343eb4a1`),
Termux x86_64 installed `lf` via `pkg`, passed a live check, and removed it;
the package and executable were absent afterward. Wine installed and
live-checked the Windows GitHub asset, then removed it and its executable.
Both runs skipped `nsxiv`. A Debian 13 dry run still planned `nsxiv` before
`lf`. These probes exercised depengine, not Tuckr hooks or a native Windows
host or Android app sandbox; the `lf` image-viewer command still requires an
available `nsxiv` installation.

With dotfiles `edc063726028`, the local schema above, and
`tools/just-cli.sh` SHA-256 prefix `9b34967d354c1eb9`, disposable Arch,
Debian 13 and Mint 22.3 containers ran `just install lf` twice and
`just uninstall lf` with the local Tuckr 0.13.1 binary (SHA-256 prefix
`3541a17ee27f24b1`). All 22 files linked to their sources and were unlinked
afterward; `lf` and `nsxiv` remained installed. The Mint image used Mint's
`base-files` and `mint-info-cinnamon` and identified itself as Linux Mint 22.3.
These runs did not exercise a desktop session.

The same 22-file workflow passed in the Termux x86_64 rootfs using Tuckr
built from local source revision `07920af0f89c` and Termux's interpreter
preload. It used the official package repository after a selected mirror
returned HTTP 429. `lf` remained installed after unlinking. The rootfs is
not an Android app sandbox.

With dotfiles `66d9959c00a8` and the same local schema and Just wrapper
overlays, an Alpine container installed the `lf` group twice and unlinked it
using Alpine's Just and Tuckr 0.13.1 packages. All 24 files linked to their
sources and were unlinked; `lf` and `nsxiv` remained installed. This was not
a desktop test.

The same workflow did not reach linking in Fedora or openSUSE Tumbleweed
containers. Fedora reported `nsxiv` absent from its configured native
repository/index; openSUSE's `zypper install nsxiv` returned exit 104, no
provider, and depengine conservatively stopped with an unknown install
outcome. These results do not establish package availability across other
repository configurations.

With the local dotfiles schema (SHA-256 prefix `d1c3f84ccffb6490`),
manifest (`7a0dac7d03627278`) and Just wrapper (`9b34967d354c1eb9`),
Fedora 44 and openSUSE Tumbleweed `20261126` containers completed the same
24-file install, repeat and unlink workflow. Both built nsxiv 34 from pinned
upstream Git revision `d4be2ca202b70f739aa28643b718b330a27c1530`,
with inotify, status bar, EXIF and multiframe features enabled; build
prerequisites were installed through the native manager. Fedora installed
`lf` in the user's local bin directory; openSUSE used its native package.
Both executables remained after unlinking. The modified schema and manifest
are local changes, not included in dotfiles `66d9959c00a8`; neither run
exercised an X11 desktop session.

With dotfiles `66d9959c00a8`, the local schema and manifest above, local
`Configs/lf` modifications, and Just wrapper SHA-256 prefix
`72693b67a25a48c1`, the `lf` workflow passed in a Void musl container.
Using Void's Just and Alpine's Tuckr 0.13.1 package, both installs linked
all 24 files and unlink removed them; Void packages `lf-r42_2` and
`nsxiv-34_1` remained installed. This did not exercise a desktop.

The same inputs did not complete on OpenWrt x86-64 rootfs images. On 24.10,
`opkg install nsxiv` returned 255, saying it could not install the package;
on 25.12, `apk` reported no `nsxiv` package. In both cases depengine stopped
with an unknown install outcome. `just install lf`, using Alpine-packaged
Tuckr 0.13.1, returned success despite the failed hook; an independent link
check detected that the first link was not created. The complete link set and
subsequent lifecycle were not exercised. These containers do not represent
router hardware.

With a locally built depengine containing `distro_family_not`, dotfiles
schema SHA-256 prefix `6d0a6ba6e501c90c`, and the manifest and wrapper
above, both OpenWrt rootfs images installed `lf`, repeated the install, and
unlinked all 24 files. `lf` remained installed. The schema marks `nsxiv` as
dependency-only and excludes its `lf` edge on OpenWrt; Debian 13 dry-run
still planned `nsxiv` before `lf`. A deliberately failing dependency hook
returned nonzero and created no first link on both images.

These passing runs used a musl Tuckr 0.13.1 built from local revision
`07920af0f89c` plus the uncommitted hook-exit-status patch (binary SHA-256
prefix `9314e530aebe01e5`), not the unpatched Alpine package. The patch is
not an upstream release. The OpenWrt runs did not install an image viewer or
exercise router hardware or a graphical session.

With dotfiles `66d9959c00a8`, local schema SHA-256 prefix
`6d0a6ba6e501c90c`, manifest `7a0dac7d03627278`, wrapper
`72693b67a25a48c1`, local `Configs/lf` changes and the locally patched
Tuckr binary (`3541a17ee27f24b1`), an Ubuntu 24.04.4 container installed
the group twice and unlinked it. All 24 links were independently checked
against their intended sources and were absent after unlinking; `lf` and
`nsxiv` 32 remained available. This was not a desktop test.

An openSUSE Leap 15.6 container with the same inputs stopped in the pre-hook:
zypper could not find `pkgconf-pkg-config` or `nsxiv`, and depengine refused
to continue after the failed install attempts. Linking and unlinking were not
exercised. The host-built Just and Tuckr binaries also emitted
`GLIBC_2.39` weak-version warnings; this run does not establish compatibility
with Leap's native binaries or other repository configurations.

With local schema SHA-256 prefix `c3b8f5cf033b59d6` and manifest
`44d299f652ff81e3`, Leap 15.6 and Tumbleweed both completed install,
repeat install and unlink, with all 24 links checked. Leap used the native
`pkg-config` package and built nsxiv 28 from pinned revision
`7a94a5ecc65b4e2a80795853ac344f4ee735d359`: its Imlib2 1.4.10 is too old
for nsxiv 34, which requires at least 1.11. Tumbleweed built nsxiv 34 as
before. Both retained `lf` and `nsxiv` after unlinking. The runs used the
same patched Tuckr and local dotfiles overlays as above; they did not test
an X11 session or native Leap builds of Just and Tuckr.

With dotfiles `66d9959c00a8`, local schema SHA-256 prefix
`eaca026c984b4dd9`, manifest `44d299f652ff81e3`, wrapper
`72693b67a25a48c1`, local `Configs/lf` changes and patched Tuckr
`3541a17ee27f24b1`, Debian 12 and Void glibc containers completed install,
repeat install and unlink. All 24 links were independently checked; `lf`
and `nsxiv` remained available afterward (nsxiv 31 on Debian, 34 on Void).
The Void image was bootstrapped with bash, coreutils and libgcc, and its
xbps index was synchronized. These were not desktop or target-host tests;
the Tuckr patch is not an upstream release.

With the same inputs, Fedora 44 completed install, repeat and unlink with
all 24 links checked; `lf` and nsxiv 34 remained available. Ubuntu 22.04
synced its apt index but did not find `nsxiv` in its configured
repositories. Its pre-hook failed before linking, so repeat install and
unlink were not exercised. Host-built Just and Tuckr emitted `GLIBC_2.39`
weak-version warnings but started; this does not test native Ubuntu builds.

With local schema SHA-256 prefix `8ee47fe00bf7808d` and manifest
`c9e3f689b15aa5e3`, Ubuntu 22.04.5 and 24.04 containers completed install,
repeat and unlink with all 24 links checked. Ubuntu 22.04 built nsxiv 28
from pinned revision `7a94a5ecc65b4e2a80795853ac344f4ee735d359` using its
native build prerequisites; its Imlib2 1.7.4 is too old for nsxiv 34.
Ubuntu 24.04 retained its native nsxiv 32. Both retained `lf` and `nsxiv`
after unlinking. The runs used the patched Tuckr and local overlays above,
not an X11 session or target host.

With the same schema and manifest, a Windows/amd64 depengine binary under
Wine validated the declarations, selected the Windows GitHub candidate for
`lf` without planning `nsxiv`, installed the release asset, passed a live
check and repeat install, and removed it. `lf.exe` was present after install
and absent after removal. The isolated Wine C: drive is not a native Windows
host; this did not exercise dotfiles bootstrap, Tuckr hooks or links.

With the same schema and manifest, a disposable Termux x86_64 rootfs
validated and planned `lf` without `nsxiv`, installed `lf` r42 via `pkg`,
passed a live check and repeat install, and removed it; its executable was
absent afterward. The run used an unprivileged container user, the official
package repository and Termux's interpreter preload. It did not exercise
Tuckr hooks, links or an Android app sandbox.

With the same schema and manifest, local `Configs/lf` and wrapper
`72693b67a25a48c1`, Arch rolling `20260920` and Mint 22.3 containers
completed install, repeat and unlink with all 24 links checked. `lf` and
`nsxiv` remained installed (nsxiv 34 on Arch, 32 on Mint); the runs used
patched Tuckr `3541a17ee27f24b1`. The initial Arch run stopped before
linking with an unsynchronized package index; a fresh run after `pacman -Sy`
passed. The Mint build image initially identified as Ubuntu; the counted
run installed Mint's `base-files` version `13ubuntu10mint22.3.0` and
`mint-info-cinnamon` and verified `ID=linuxmint`. Neither run tested a
desktop session.

A fresh `archlinux:latest` container with the local index-detection change
reported the missing index in `install --dry-run`, `why`, and `update
--dry-run`, without synchronizing it. After `pacman -Sy` in a separate
disposable container, dry-run and `why` selected native `nsxiv`. The sync
was for isolated testing only; on an installed Arch system use a full
`pacman -Syu` upgrade rather than a partial upgrade.

With dotfiles `66d9959c00a8`, local schema `8ee47fe00bf7808d`, manifest
`c9e3f689b15aa5e3`, wrapper `72693b67a25a48c1`, local `Configs/lf` changes,
and patched Tuckr `3541a17ee27f24b1`, Ubuntu 26.04.1 in a disposable
container validated the schema and completed `just install lf` twice and
`just uninstall lf`. All 24 file links were checked against their sources
after each install and absent after uninstall; native `lf` and nsxiv 33
remained available. Validation reported 10 checksum warnings. This was not
a desktop or target-host test.

With those same local dotfiles inputs, Alpine 3.24.1 completed the `lf`
install, repeat install and uninstall in a disposable container using its
packaged Just 1.48.1 and Tuckr 0.13.1. All 24 links were independently
verified after each install and absent after uninstall; native `lf` r41 and
nsxiv 34 remained available. Validation reported 10 checksum warnings. The
packaged Tuckr was not the patched binary: this successful-hook run does not
establish that it propagates hook failures. No desktop was exercised.

With those same local dotfiles inputs and patched Tuckr
`3541a17ee27f24b1`, openSUSE Leap 16.0 completed install, repeat install
and uninstall in a disposable container. All 24 links were independently
verified after each install and absent after uninstall. Native `lf` 32 and
nsxiv 34, built from pinned Git revision
`d4be2ca202b70f739aa28643b718b330a27c1530`, remained available; `nsxiv`
was installed under `~/.local/bin`, which must be on PATH. The run did not
exercise a desktop or target host.

With the same inputs and patched Tuckr, Rocky Linux 10.3 validated the
schema but failed the `lf` pre-hook in a disposable container. Depengine
detected the Fedora clan and installed Git and GCC via dnf, then reported
`nsxiv-build-imlib2` absent from the configured repository/index; `nsxiv`
and `lf` consequently failed and Tuckr returned nonzero before linking.
Repeat install and uninstall were not exercised. This does not establish
package availability with other Rocky repository configurations.

After installing Rocky's `epel-release` package and enabling CRB explicitly,
the same Rocky 10.3 workflow completed install, repeat install and uninstall
with all 24 links independently verified and removed. The `imlib2-devel`
package came from EPEL and `libexif-devel` from CRB; nsxiv 34 was built from
the pinned Git revision and `lf` r42 came from GitHub. Both executables
remained under `~/.local/bin` after unlinking. The hook does not enable
repositories; adding EPEL changes system-wide package trust. This was a
container test, not a desktop or target-host test.

With the same local dotfiles inputs and patched Tuckr, the Mint 21.3 build
image was given Mint's `base-files` and `mint-info-cinnamon` and verified as
`ID=linuxmint`, `VERSION_ID=21.3`. Schema validation passed with 10 checksum
warnings, but the `lf` pre-hook stopped because the configured native
repositories/index had no `nsxiv`; no links, repeat install or uninstall
were exercised. Host-built Just and Tuckr emitted `GLIBC_2.39` weak-version
warnings but started. This does not test a desktop or native Mint builds of
those tools, or establish availability in other repository configurations.

With local schema `bf01f76b2ef8c5eb` and manifest `1f9e7a6ef9fa5597`,
the Mint 21.3 container completed install, repeat install and uninstall:
all 24 links were independently checked and removed. `nsxiv` 28 was built
from pinned revision `7a94a5ecc65b4e2a80795853ac344f4ee735d359`, compatible
with Mint's Imlib2 1.7.4; `lf` r42 came from GitHub. Both remained under
`~/.local/bin`. The run used the patched Tuckr and host-built Just described
above; it did not exercise native Mint builds of those tools or a desktop.

With the same local schema and manifest and patched Tuckr
`3541a17ee27f24b1`, a Kali Linux rolling 2026.4 container completed the
`lf` install, repeat install and uninstall. All 24 links were independently
verified after each install and absent after uninstall. Native `lf` 42 and
nsxiv 34 remained available; validation reported 10 checksum warnings.
The rolling container is not a desktop or target-host test.

With the same local schema and manifest and patched Tuckr, a Debian 13
container ran the `lf` workflow as UID 1000 with passwordless `sudo`.
Install, repeat install and uninstall passed; all 24 links were independently
verified and removed, and native `lf` 34 and nsxiv 33 remained available.
Validation reported 10 checksum warnings. This did not test interactive
sudo authentication or a desktop session.

Separately, Debian 13 amd64's native `nsxiv` 33 was launched with a 2×2 PPM
image on an Xvfb display. A visible X11 window appeared and the process
exited successfully after an X11 `q` key event. This probe did not inspect
rendered pixels, use the dotfiles workflow, or exercise a desktop session.
In a separate Xvfb run, `nsxiv` displayed two 100×100 PNGs in sequence:
captured window pixels included 10,000 red pixels before a `Space` key event
and 10,000 blue pixels afterward. The process exited after `q`. This tested
rendering and navigation, not the `lf` integration or a desktop session.
An attempt to launch `nsxiv` from the local `lf` configuration in a Debian 13
container did not open a viewer after sending either Enter or the configured
`l` key to `lf` through an Expect PTY. The packaged `lf` reported unknown
`preload`, `rulerfile` and `borderstyle` options, and `ctpv` was absent.
The test sent input without continuously consuming terminal output; the
`lf` log also showed its directory still loading. In a subsequent run the
Expect harness consumed output and waited seven seconds before sending `l`.
The local configuration then opened `nsxiv`: captured pixels showed the
selected red PNG and, after `Space`, the sibling blue PNG. This used copied
configuration files, Debian's `lf` and `nsxiv`, and an `fd` symlink to
`fdfind`; it did not test Tuckr deployment or a real desktop. In a separate
run, marking the second image and quitting `nsxiv` returned its path to `lf`:
a live shell command reported it in `lf`'s selection. No dotfiles or
depengine code was changed.

In another Debian 13 amd64 container, `just install lf` used the locally
patched Tuckr and depengine installed `lf` and `nsxiv` through apt. With the
linked `lfrc`, an Xvfb/PTY probe opened the selected red image, navigated to
the blue sibling and returned its marked path to `lf`'s selection. After
`just uninstall lf`, the `lfrc` link was absent and both executables
remained. This run checked that link, not every group link, and did not
exercise a real desktop. It used an `fd` symlink to Debian's `fdfind`.

An Arch Linux amd64 container with a full `pacman -Syu` attempt installed
`lf` and `nsxiv` through depengine and linked the group via patched Tuckr.
Pacman reported a command failure during the upgrade. In an Xvfb/PTY probe,
`lf` invoked its `open` shell command but no `nsxiv` window appeared; `ctpv`
and `ctpvclear` were absent. The viewer failure's cause was not isolated.
Navigation, selection return and unlink were not exercised in this run.

A diagnostic run captured `nsxiv: Error loading font 'monospace-8'` from
the otherwise suppressed viewer stderr. In a fresh Arch container with
`ttf-dejavu` installed, the deployed `lf` configuration opened `nsxiv`;
captured pixels confirmed navigation from the red image to the blue sibling,
and marking the blue image returned its path to `lf`'s selection. Unlinking
removed the checked `lfrc` link and retained both executables. The upgrade
again reported a command failure, so this does not establish a clean system
upgrade. This was an Xvfb test, not a desktop session; no dotfiles or
depengine code was changed.

An Alpine 3.24 amd64 container completed the deployed `lf` image workflow
under Xvfb using packaged Just and Tuckr. Depengine installed `lf` and
`nsxiv` through apk; the linked configuration opened the red PNG, navigated
to the blue sibling and returned its marked path to `lf`'s selection. After
unlinking, the checked `lfrc` link was absent and both executables remained.
The container had a font installed; this was not a real desktop test. The
packaged Tuckr is unpatched, so this successful-hook run does not establish
that hook failures propagate.

An Ubuntu 24.04 amd64 container completed the deployed `lf` image workflow
under Xvfb using the locally patched Tuckr. Depengine installed `lf` and
`nsxiv` through apt; the linked configuration opened a red PNG, navigated
to a blue sibling and returned its marked path to `lf`'s selection. After
unlinking, the checked `lfrc` link was absent and both executables remained.
The container had a font installed and used an `fd` symlink to `fdfind`;
this checked one link, not the entire group, and was not a real desktop test.

A Fedora 44 amd64 container completed the deployed `lf` image workflow under
Xvfb using the locally patched Tuckr. Depengine installed `lf` from GitHub and
built `nsxiv` from Git with native build prerequisites. The linked
configuration opened a red PNG, navigated to a blue sibling and returned its
marked path to `lf`'s selection. After unlinking, the checked `lfrc` link was
absent and both executables remained. The container had a font installed;
this checked one link, not the entire group, and was not a real desktop test.

A Mint 22.3 amd64 build-image container completed the deployed `lf` image
workflow under Xvfb using the locally patched Tuckr. The image initially
identified as Ubuntu; installing Mint's `base-files` version
`13ubuntu10mint22.3.0` and `mint-info-cinnamon` made it identify as Mint 22.3.
Depengine installed `lf` and `nsxiv` through apt. The linked configuration
opened a red PNG, navigated to a blue sibling and returned its marked path to
`lf`'s selection. After unlinking, the checked `lfrc` link was absent and both
executables remained. The container had a font installed and an `fd` symlink
to `fdfind`; this checked one link, not the entire group, and was not a real
Mint desktop test.

An Ubuntu 22.04 amd64 container completed the deployed `lf` image workflow
under Xvfb. Depengine installed `lf` from GitHub and built `nsxiv` from Git
with native build prerequisites. The linked configuration opened a red PNG,
navigated to a blue sibling and returned its marked path to `lf`'s selection.
After unlinking, the checked `lfrc` link was absent and both executables
remained. The container had a font installed and an `fd` symlink to `fdfind`.
Host-built Just and locally patched Tuckr emitted `GLIBC_2.39` weak-version
warnings but ran; this did not test native Ubuntu builds, the entire link
set or a real desktop.

A Debian 12 amd64 container completed the deployed `lf` image workflow under
Xvfb. Depengine installed `lf` and `nsxiv` through apt. The linked
configuration opened a red PNG, navigated to a blue sibling and returned its
marked path to `lf`'s selection. After unlinking, the checked `lfrc` link was
absent and both executables remained. The container had a font installed and
an `fd` symlink to `fdfind`. Host-built Just and locally patched Tuckr emitted
`GLIBC_2.39` weak-version warnings but ran; this did not test native Debian
builds of those tools, the entire link set or a real desktop.

An openSUSE Tumbleweed amd64 container installed `lf` via zypper and built
`nsxiv` from Git through depengine, then linked the group using locally
patched Tuckr. In an Xvfb/PTY probe, sending `l` to the deployed `lf`
configuration did not produce a visible `nsxiv` window. The `lf` log
reported unknown `preload`, `rulerfile` and `borderstyle` options and failed
preview commands; the cause of the viewer failure was not isolated. A font
was installed in the container. Navigation, selection return and unlink were
not exercised in this run; it was not a real desktop test.

A diagnostic run captured `nsxiv` reporting "No loader for file format" for
both PNGs. Tumbleweed packages its Imlib2 image loaders separately as
`imlib2-loaders`. With local dotfiles schema SHA-256 prefix
`c8a86b416435cd1f` and manifest `a43dabafea7bceba`, depengine installed
that package, built `nsxiv`, and installed `lf` in a fresh Tumbleweed amd64
container. Install and repeat install succeeded; the group links were checked
against their sources. Under Xvfb, the deployed configuration displayed the
red PNG, navigated to the blue PNG and returned its marked path to `lf`.
Unlink removed the checked group links and retained both executables. A Debian
13 dry run selected native `nsxiv` without the Tumbleweed-only loader
dependency. These runs used locally patched Tuckr and did not test a real
desktop.

An openSUSE Leap 15.6 amd64 container installed `lf` via zypper and built
`nsxiv` from Git through depengine. Install and repeat install succeeded and
the group links were checked against their sources. In an Xvfb/PTY probe,
sending `l` to the deployed configuration produced no visible `nsxiv`
window. The `lf` log reported unrecognized options and failed preview
commands; the viewer failure's cause was not isolated. Navigation, selection
return and unlink were not exercised. Host-built Just and locally patched
Tuckr emitted `GLIBC_2.39` weak-version warnings but ran. This was not a real
desktop test.

A diagnostic run captured `nsxiv` failing to open both PNGs; Leap 15.6 also
ships its PNG and JPEG loaders in the separate `imlib2-loaders` package.
With local dotfiles schema SHA-256 prefix `190a4670f91d7e52`, a fresh Leap
15.6 container installed that package through depengine, built `nsxiv` and
installed `lf`. Install and repeat passed; the group links were checked.
Under Xvfb, the linked configuration displayed the red PNG, navigated to the
blue PNG and returned its marked path to `lf`. Unlink removed the checked
links and retained both executables. A Debian 13 dry run did not plan the
openSUSE-specific loader package. Leap 16.0's repository also lists the
package, but this run did not exercise its graphical workflow. The Leap 15.6
run used the host-built Just and locally patched Tuckr and did not test a
real desktop.

A Leap 16.0 amd64 container also completed the deployed `lf` image workflow
under Xvfb with the same local schema and locally patched Tuckr. Depengine
installed `imlib2-loaders` and `lf` via zypper and built `nsxiv` from Git.
Install and repeat succeeded; the group links were checked against their
sources. The linked configuration displayed the red PNG, navigated to the
blue PNG and returned its marked path to `lf`. Unlink removed the checked
links and retained both executables. A font was installed in the container;
this was not a real desktop test.

An Ubuntu 26.04 amd64 container completed the deployed `lf` image workflow
under Xvfb using locally patched Tuckr. Depengine installed `lf` and `nsxiv`
through apt. The linked configuration opened a red PNG, navigated to a blue
sibling and returned its marked path to `lf`'s selection. After unlinking,
the checked `lfrc` link was absent and both executables remained. The
container had a font installed and an `fd` symlink to `fdfind`; this checked
one link, not the entire group, and was not a real desktop test.

A Mint 21.3 amd64 build-image container completed the deployed `lf` image
workflow under Xvfb. The container used Mint's `base-files` and
`mint-info-cinnamon` and identified itself as Mint 21.3. Depengine installed
`lf` from GitHub and built `nsxiv` from Git. The linked configuration displayed
the red PNG, navigated to the blue PNG and returned its marked path to `lf`.
Unlink removed the checked `lfrc` link and retained both executables. The
container had a font installed and an `fd` symlink to `fdfind`. Host-built
Just and locally patched Tuckr emitted `GLIBC_2.39` weak-version warnings but
ran; this did not test native Mint builds, the entire link set or a real
desktop.

A Kali rolling amd64 container completed the deployed `lf` image workflow
under Xvfb using locally patched Tuckr. Depengine installed `lf` and `nsxiv`
through apt. The linked configuration displayed the red PNG, navigated to
the blue PNG and returned its marked path to `lf`. Unlink removed the checked
`lfrc` link and retained both executables. The container had a font installed
and an `fd` symlink to `fdfind`; this checked one link, not the entire group,
and was not a real desktop test.

In a Rocky Linux 10.3 amd64 container with EPEL and CRB enabled, setup for
the graphical probe stopped before running the dotfiles workflow: dnf found
neither `xorg-x11-server-Xvfb` nor `xdotool` in the configured repositories.
This is a test-environment limitation, not evidence that `lf` or `nsxiv`
fails on Rocky.

A subsequent Rocky 10.3 amd64 run used a separate Debian container for Xvfb
and X11 input, sharing a disposable X socket. The `lf` and `nsxiv` processes
ran in Rocky; depengine installed `lf` from GitHub and built `nsxiv` from Git
after EPEL and CRB were enabled. The deployed configuration displayed the
red PNG, navigated to the blue PNG and returned its marked path to `lf`.
Unlink removed the checked `lfrc` link and retained both executables. The run
used locally patched Tuckr; it checked one link, not the entire group, and
did not test a real desktop. Enabling EPEL changes system-wide package trust.

A Void glibc amd64 container installed `lf` and `nsxiv` via xbps and linked
the group using locally patched Tuckr. In an Xvfb/PTY probe, sending `l` to
the deployed configuration produced no visible `nsxiv` window. The `lf` log
recorded missing `ctpv` preview commands; the cause of the viewer failure was
not isolated. A font was installed in the container. Navigation, selection
return and unlink were not exercised; this was not a real desktop test.

In a diagnostic run, the viewer executable was not invoked. The container
lacked `setsid`, which the `lf` image command uses; Void provides it in
`util-linux`. With local schema SHA-256 prefix `226343114eb598f4`, a fresh
Void glibc container installed `util-linux`, `lf` and `nsxiv` through
depengine. Under Xvfb, the linked configuration displayed the red PNG,
navigated to the blue PNG and returned its marked path to `lf`. Unlink
removed the checked `lfrc` link and retained both executables. A Debian 13
dry run did not plan the Void-specific dependency. The run used locally
patched Tuckr, checked one link rather than the whole group, and did not test
a real desktop.

A Void musl amd64 container completed the deployed `lf` image workflow under
Xvfb with the same local schema. Depengine installed `util-linux`, `lf` and
`nsxiv` via xbps. The linked configuration displayed a red PNG, navigated
to a blue PNG and returned its marked path to `lf`. Unlink removed the
checked `lfrc` link and retained both executables. The run used Void's Just
and Alpine's unpatched Tuckr 0.13.1; a successful hook does not establish
that hook failures propagate. It checked one link, not the entire group, and
did not test a real desktop.

A Debian 13 amd64 container also completed the graphical workflow as an
unprivileged user with passwordless sudo for package installation. Under Xvfb,
the linked configuration displayed the red PNG, navigated to the blue PNG and
returned its marked path to `lf`. Unlink removed the checked `lfrc` link and
retained both executables. This checked one link, not the entire group, and
did not test a real desktop or interactive sudo authentication.

A fresh Debian 13 amd64 container tested interactive sudo as an unprivileged
user. Both initial and repeated `lf` group installs completed in separate
pseudo-terminals after a password prompt. Unlink removed the checked `lfrc`
link and retained `lf` and `nsxiv`. A repeat attempted without a terminal
failed because sudo could not prompt; no askpass helper was configured. This
did not check every link or exercise the graphical workflow.

On a Mint 22.3 amd64 host, the dotfiles checkout at `f5b04ba70dfe` had
schema SHA-256 prefix `c745b22338c4967c` and manifest prefix
`9eaed27bf768cc19`. Validation with that manifest failed: eight package
entries were parsed as unsupported fields under `packages.memy.cargo`.
Planning `lf` with the manifest was not reached. A schema-only dry run
classified `lf` as a dependency group and planned no installation, so it
does not establish the manifest-backed workflow. No host packages or
dotfiles were changed.

Moving the `memy` method tables after the other package entries restored their
intended TOML scope. Adding `deb` before `cargo` in that checkout's default
preference resolved the subsequent ordering validation. With both files
corrected, validation passed with ten automatic-checksum warnings; a dry run
planned `lf` through apt, and `why memy` selected the amd64 deb candidate
before cargo. These were read-only checks, not an install or desktop test.

An attempt to run the native lifecycle in an isolated user namespace on that
host did not reach installation. A kernel overlay over the host's Btrfs root
failed to mount; a FUSE overlay mounted, but binding `/dev` into it failed.
The cause of the bind failure was not established. Neither attempt mutated
the host package database; this does not establish a package lifecycle result.

A subsequent isolated host run used a FUSE overlay with root ownership
remapping, Bubblewrap-provided `/dev` and `/proc`, and private copies of the
dpkg database and apt caches. Within that environment, depengine installed
`figlet`, checked it, reinstalled it, removed it and confirmed absence.
The host's dpkg database also reported `figlet` absent afterward. APT's
sandbox user was disabled inside the disposable environment; this is not a
native host package mutation or an APT sandbox test.

An ARM64 Alpine 3.25 rootfs under PRoot and QEMU user-mode validated the
same schema and detected `aarch64`, but did not complete the `lf` workflow:
the shell could run `apk`, while depengine's package-index subprocess
reported `apk` missing from PATH. Packaged Tuckr 0.13.1 returned success
despite the failed pre-hook; the independent link check failed. This is an
emulated-harness result, not evidence that native Alpine ARM64 has the same
failure; install, repeat and uninstall remain unverified there.

An ARM64 Go probe under that PRoot/QEMU harness could stat and directly
execute `/sbin/apk`, but its executable-access syscall returned `ENOENT`.
In a subsequent disposable run, a process-local seccomp filter returned
`ENOSYS` for host `faccessat2`, allowing Go's fallback to find `apk`; no
host-wide binfmt configuration changed. With this harness workaround, ARM64
Alpine 3.25 installed `lf` r42 and nsxiv 34 via apk, repeated the install,
and unlinked all 24 independently checked links. Both executables remained.

The passing run used an ARM64 musl Tuckr 0.13.1 built from local revision
`07920af0f89c` plus the uncommitted hook-exit-status patch (binary SHA-256
prefix `dbcf8c35815a874f`). A deliberately failing hook returned nonzero and
created no link. This patch is not an upstream release; Alpine's packaged
Tuckr remains affected by the false-success result above. Emulation is not
a native ARM64 device or desktop test.

A Debian 13 ARM64 rootfs run using the same PRoot/QEMU workaround and a
freshly built patched ARM64 Tuckr timed out after six minutes before the
workflow printed its OS and tool information. The run did not reach
schema validation or establish an install result. The test container was
stopped; native Debian ARM64 coverage remains unverified.

The timeout was isolated to `apt-get update` under PRoot with APT's default
`_apt` sandbox user; APT and dpkg version queries completed. Setting
`APT::Sandbox::User "root"` only inside the disposable rootfs allowed the
update to complete, while leaving package signature verification enabled.
With that setting and the process-local `faccessat2` workaround above, Debian
13 ARM64 completed the `lf` install, repeat install and uninstall under
PRoot/QEMU. All 24 links were independently verified and removed; native
`lf` 34 and nsxiv 33 remained available. The run used packaged Just 1.40.0
and the locally patched ARM64 Tuckr described above. It does not validate
APT sandboxing, a desktop, or native ARM64 hardware.

With the same dotfiles inputs and patched ARM64 Tuckr, Debian 12 ARM64 under
PRoot/QEMU completed install, repeat install and uninstall. All 24 links
were independently checked and removed; native `lf` 28 and `nsxiv` 31
remained installed. The configured apt repositories did not provide Just,
so the run used the upstream Just 1.48.1 ARM64 musl archive after checking
its published SHA-256. The harness disabled APT's sandbox user and returned
`ENOSYS` for host `faccessat2` and `statx`; it did not test APT sandboxing,
a desktop, or native ARM64 hardware.

Ubuntu 22.04.5 ARM64 under the same PRoot/QEMU setup completed the `lf`
install, repeat install and uninstall. All 24 links were independently
checked and removed. Depengine installed the build prerequisites through apt,
built `nsxiv` 28 from Git, and installed `lf` r42 from GitHub; both remained
under `~/.local/bin`. The run used the verified upstream Just 1.48.1 archive
and locally patched ARM64 Tuckr described above. It did not test APT
sandboxing, a desktop or native ARM64 hardware.

Ubuntu 26.04.1 ARM64 under the same PRoot/QEMU setup completed the `lf`
workflow. Depengine installed native `lf` 38 and `nsxiv` 33 via apt.
Install and repeat each linked all 24 independently checked files; uninstall
removed the links and retained both executables. The run used the verified
upstream Just 1.48.1 archive and locally patched ARM64 Tuckr described above.
It did not test APT sandboxing, a desktop or native ARM64 hardware.

Fedora 44 ARM64 under PRoot/QEMU completed the same workflow: install and
repeat each linked all 24 independently checked files, and uninstall removed
them. Depengine installed build prerequisites via dnf, built `nsxiv` 34
from Git, and installed `lf` r42 from GitHub; both remained under
`~/.local/bin`. The run used the verified upstream Just 1.48.1 archive,
locally patched ARM64 Tuckr and process-local syscall workaround above. It
did not test a desktop or native ARM64 hardware.

Rocky Linux 10.3 ARM64 under the same PRoot/QEMU workaround completed the
workflow after installing `epel-release` and enabling CRB in the disposable
rootfs. Depengine installed build prerequisites via dnf, built `nsxiv` 34
from Git, and installed `lf` r42 from GitHub. Install and repeat each linked
all 24 independently checked files; uninstall removed the links and retained
both executables. The run used the verified upstream Just 1.48.1 archive and
locally patched ARM64 Tuckr described above. EPEL changes package trust;
neither a desktop nor native ARM64 hardware was tested.

openSUSE Tumbleweed `20261203` ARM64 under the same PRoot/QEMU workaround
completed the `lf` workflow from a cold rootfs. Depengine installed build
prerequisites via zypper, built `nsxiv` 34 from Git, and installed `lf` 34
via zypper. Install and repeat each linked all 24 independently checked
files; uninstall removed the links and retained both executables. The run
used the verified upstream Just 1.48.1 archive and locally patched ARM64
Tuckr described above. It did not test a desktop or native ARM64 hardware.

openSUSE Leap 16.0 ARM64 under the same PRoot/QEMU workaround completed the
workflow from a cold rootfs. Depengine installed build prerequisites via
zypper, built `nsxiv` 34 from Git, and installed `lf` 32 via zypper.
Install and repeat each linked all 24 independently checked files; uninstall
removed the links and retained both executables. The run used the verified
upstream Just 1.48.1 archive and locally patched ARM64 Tuckr described above.
It did not test a desktop or native ARM64 hardware.

An Arch Linux ARM `2026.08` AArch64 rootfs was downloaded from an HTTPS
mirror. Its detached signature verified against the Arch Linux ARM build key
whose fingerprint is published by the project, and its SHA-256 matched the
independent pinned catalogue. In PRoot/QEMU, `pacman-key --init` failed
because `gpg-agent` could not start and no local signing key was generated.
Package synchronization and the `lf` workflow were not reached; signature
checking was not disabled. This does not establish behavior on native ARM64.
Initializing and populating a disposable pacman keyring outside PRoot let
the emulated rootfs proceed. Pacman's download sandbox and sandbox user were
disabled only in that rootfs; package signature verification remained enabled.
After `pacman -Syu`, depengine installed native `lf` 42 and `nsxiv` 34.
Install and repeat each linked all 24 independently checked files; uninstall
removed the links and retained both executables.

The upgrade emitted permission warnings and failed systemd, keyring and
initramfs hooks under PRoot despite pacman returning success. Therefore this
is evidence for the dotfiles workflow in that modified environment, not a
clean full-system upgrade or validation of pacman's sandbox, native ARM64,
or a desktop. The run used verified Just 1.48.1 and the locally patched ARM64
Tuckr described above; no depengine code was changed.


An openSUSE Leap 15.6 ARM64 PRoot/QEMU run validated the same declarations,
but its `lf` pre-hook stopped when `zypper --non-interactive install git`
exceeded depengine's two-minute method timeout. Depengine reported an unknown
install outcome and patched Tuckr returned nonzero; link verification,
repeat install and unlink were not reached. The timeout's cause was not
established. This does not establish behavior on native ARM64 hardware.

The direct Git install on a fresh rootfs completed in 303 seconds, including
repository refresh and mirror retries. On that warmed rootfs, depengine's
GCC dependency then hit the same two-minute limit during post-install
verification, leaving an unresolved transaction. After preinstalling the
build prerequisites directly with zypper and using a separate disposable
home, the workflow installed `nsxiv` 28 from Git and `lf` 31 via zypper;
install and repeat each linked all 24 independently checked files, and
uninstall removed them while retaining both executables. This bypasses the
cold dependency-install path; it does not fix or validate that path.

Zypper warned that repository metadata had expired and that some repository
metadata was signed by an expired openSUSE key, but continued in the
non-interactive run. Signature checks were not disabled. This is limited
emulated evidence, not a recommendation to use those stale repositories
or evidence of native ARM64 or desktop behavior.

An ARM64 Termux rootfs under PRoot/QEMU, using the same process-local
`faccessat2` workaround, validated the local dotfiles schema
(`bf01f76b2ef8c5eb`) and manifest (`1f9e7a6ef9fa5597`). Depengine planned
`lf` without `nsxiv`, installed it through `pkg`, passed a live check and
repeat install, and removed it; the executable was absent afterward.
Validation reported 10 checksum warnings. The unprivileged run used Termux's
interpreter preload and an automatically selected mirror. It did not exercise
Tuckr hooks, links, `status`, an Android app sandbox or native ARM64 hardware.

A subsequent Termux ARM64 PRoot/QEMU run attempted the full `lf` dotfiles
workflow with the same local schema and manifest, wrapper
`72693b67a25a48c1`, local `Configs/lf` changes, Termux Just 1.59.0 and
the locally patched ARM64 musl Tuckr (`dbcf8c35815a874f`). Schema validation
passed, but Tuckr reported `No such file or directory` when launching the
pre-hook and returned nonzero. The run did not reach link verification,
repeat install or unlink. It used the Termux interpreter preload and a
PRoot binding of Termux's bin directory at `/bin`; the cause was not
established and this result does not establish behavior in Android's app
sandbox or on native ARM64 hardware.

The hook specifies `#!/usr/bin/env bash`; the static musl Tuckr cannot use
Termux's dynamic-library preload to rewrite that interpreter path. In a
fresh rootfs with `/usr/bin/env` linked to Termux's `env`, the same workflow
installed `lf` r42, repeated the install, and unlinked all 24 independently
checked files. `lf` remained installed. The link and `/bin` binding were
confined to the emulated rootfs; they do not demonstrate interpreter
handling in the Android app sandbox or on native ARM64 hardware.

An Ubuntu 24.04.5 ARM64 rootfs under the same PRoot/QEMU workaround
validated the local schema and manifest above, but did not complete the
`lf` workflow. During the pre-hook, `apt-get install -y nsxiv` exited 100
after dpkg returned error 1; depengine reported an unknown install outcome
and stopped, and patched Tuckr returned nonzero. The dpkg cause was not
captured, so this does not establish whether it is a product or emulation
failure. Repeat install and unlink were not exercised. The run used Just
1.21.0, the patched ARM64 Tuckr described above, and the disposable APT
sandbox setting used for Debian; it did not test native ARM64 hardware.

In a diagnostic run, `libpaper1`'s post-install script failed when `stat`
could not find `/etc/papersize.dpkg-inst`, leaving `nsxiv` and several
dependencies unconfigured. In a fresh rootfs, extending the process-local
seccomp workaround to return `ENOSYS` for host `statx` as well as
`faccessat2` allowed the complete workflow to pass. Install and repeat each
linked all 24 independently checked files; uninstall removed the links and
left native `lf` 31 and `nsxiv` 32 available. This is a PRoot/QEMU harness
workaround, not a fix applied to Ubuntu or depengine. The run did not test
APT sandboxing, a desktop or native ARM64 hardware.

