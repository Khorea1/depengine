# 038: real native lifecycle on a disposable Arch host

Executable evidence for
[research 2026-11-26 native Arch 038](../2026-11-26-native-arch-038.md).

`Dockerfile` builds `archlinux:base` and syncs the package databases.
`probe.py` builds depengine with `CGO_ENABLED=0`, mounts it read-only, and runs
one `docker run --rm` container. Only the container is mutated.

## Run

```sh
docker build -t depengine-probe-038-arch docs/research/native-arch-038
python3 docs/research/native-arch-038/probe.py
```

## Checks (12/12)

1. repository sync succeeds and clan detection reports `arch`;
2. `why` reports the native candidate as `would_install`;
3. real `pacman -S --noconfirm --needed tree` installs (`INSTALL_EXIT=0`);
4. `pacman -Q tree` reports `2.3.2-1` and `/usr/sbin/tree` exists;
5. `status` reports `installed`/`native` with verified package identity, and
   `audit` has zero findings;
6. a second install is idempotent (`already installed (pacman)`);
7. real `pacman -R --noconfirm tree` removes it (`REMOVE_EXIT=0`), `pacman -Q`
   no longer finds it, and state has no tracked tool;
8. a declared package that does not exist is **skipped**, not a tool failure:
   `install` exits 0, stderr says `skipped (native: package not found in
   repo/index)`, and no state or install attempt is written.

## Limits

- One Arch container, one small package, running as root.
- No version pin, source-backed, cross-state, `when`-gated or batch native
  scenario; no Debian/Windows/Termux comparison.
- The exit-0 skip in check 8 is the documented host-policy behavior, not a
  success claim: `status` still reports the tool as absent.
