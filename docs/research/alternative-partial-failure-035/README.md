# 035: mutate-then-fail comparison and scoped maintenance count

Executable evidence for
[research 2026-11-26 partial-failure comparison 035](../2026-11-26-partial-failure-comparison-035.md).

One disposable Debian container (npm 9.2.0, pipx, metapac 0.10.3 from crates.io)
serves a locally packed npm fixture whose `postinstall` appends a timestamped
line to `/tmp/partial-side-effect-035` and exits 42. Each scenario uses its own
npm prefix, npm cache and depengine state root.

## Run

```sh
docker build -t depengine-probe-035 docs/research/alternative-partial-failure-035
python3 docs/research/alternative-partial-failure-035/probe.py
python3 docs/research/alternative-partial-failure-035/probe.py 3
```

`probe.py` builds depengine from the working tree with `CGO_ENABLED=0` and
mounts it read-only into each container. It rewrites `observed.json` with full
transcripts. Nothing outside the containers is mutated.

## Scenarios

1. **depengine, unknown outcome then retry.** Install fails with
   `install outcome unknown after invoking npm`; the state file records the
   attempt under `install_attempts`; `audit` reports
   `E_INSTALL_ATTEMPT_UNRESOLVED`; the retry exits 3 without invoking npm, and
   the side-effect count stays at 1.
2. **depengine after `forget`.** The explicit release allows another npm run;
   the side-effect count rises to 2 and a new unresolved attempt is recorded.
   This is what `forget` authorizes.
3. **metapac, same fixture.** `sync` fails, leaves no record, and a second
   `sync` re-runs the postinstall (side-effect count 2). `unmanaged` reports
   nothing and `clean` exits 0 while the external effect remains.

## Limits

- npm 9.2.0 removes its own package entry after the failed postinstall, so the
  surviving effect is external to the manager, not a leftover package.
- One fixture, one manager, one container image.
- The scoped Gate D count in the research note is static source/config lines,
  not measured contributor effort.
