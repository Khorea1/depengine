# 039: real apt lifecycle on a disposable Debian host

Executable evidence for
[research 2026-11-26 native Debian 039](../2026-11-26-native-debian-039.md).

## Run

```sh
docker build -t depengine-probe-039-debian docs/research/native-debian-039
python3 docs/research/native-debian-039/probe.py
```

One `docker run --rm` `debian:bookworm-slim` container; only the container is
mutated. depengine is built with `CGO_ENABLED=0` and mounted read-only.

## Checks (12/12)

Real apt install of `tree`: clan `debian`, `why` shows the native candidate,
install exits 0, `dpkg -s tree` succeeds and `tree` is on PATH, `status` is
`installed`/`native`, `audit` is clean, the second install is idempotent,
`remove` exits 0 with dpkg and state both cleared, and a nonexistent package is
skipped with exit 0 and no state or install attempt.

## Limits

- One Debian container, one small package, root inside the container.
- No version pin, source-backed, `when`, batch, cross-state or interruption
  scenario; no non-root elevation path.
