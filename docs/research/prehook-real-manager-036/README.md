# 036: real npm behind a successful before-hook

Executable evidence for
[research 2026-11-26 pre-hook install boundary 036](../2026-11-26-prehook-install-boundary-036.md).

A disposable `node:18-bookworm` container serves a locally packed fixture from
a loopback registry. The fixture's `postinstall` appends to `/tmp` and exits 42.
The schema declares a tool-level `pre_install` that appends to a different file
and succeeds. So the hook mutates, the real npm installer mutates and reports
failure, and npm removes its own package entry. Every npm invocation is logged
by a thin wrapper that delegates to the real npm.

## Run

```sh
python3 docs/research/prehook-real-manager-036/probe.py
```

The script builds depengine with `CGO_ENABLED=0`, builds the image if missing,
and runs one `docker run --rm` container. It rewrites `observed.json`.

## Checks (12/12)

1. install exits 1; the hook ran once and npm install ran once;
2. npm's postinstall effect exists once;
3. durable state has no tracked tool but has `install_attempts.hooked`;
4. the retry exits 3 and neither the hook nor npm install runs again;
5. no additional npm effect appears;
6. `forget` releases the attempt, and the next explicit install runs the hook
   and npm exactly once more (two effects each) — the documented cost of an
   explicit release.

## Limits

- npm 9.2.0 removes its own package entry after the failed postinstall, so the
  surviving effect is external to the manager.
- One fixture, one manager, one container image; no native manager, Arch,
  Termux or Windows.
