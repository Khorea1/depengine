# 042: surviving partial installation on a real dpkg backend

Executable evidence for
[research 2026-11-27 Gate C apt partial 042](../2026-11-27-gatec-apt-partial-042.md).

One disposable Debian 12 container per scenario. A locally packed `depgatec`
package has a `postinst` that appends a timestamped line to
`/var/lib/depgatec/attempts` and exits 42. A local apt repository serves it.
dpkg therefore leaves its own inventory entry as
`iF install ok half-configured` — not an external side effect alone.

## Run

```sh
docker build -t depengine-probe-035 docs/research/alternative-partial-failure-035
docker build -t depengine-probe-042 docs/research/gatec-apt-partial-042
python3 docs/research/gatec-apt-partial-042/probe.py
python3 docs/research/gatec-apt-partial-042/probe.py 3
```

`probe.py` builds depengine from the working tree with `CGO_ENABLED=0` and
mounts it read-only into each container. It rewrites `observed.json` with full
stdout/stderr transcripts. Nothing outside the containers is mutated.

The image copies metapac 0.10.3 from the 035 probe image instead of rebuilding
it from crates.io; build 035 first.

## Scenarios

1. **depengine.** The install fails with an unknown outcome in dpkg's
   half-configured state; `state.json` records the attempt; `audit` reports
   `E_INSTALL_ATTEMPT_UNRESOLVED`; the retry exits 3 without invoking apt and
   the postinst count stays 1. After `forget`, the next install still refuses to
   mutate, but names the dpkg state and the repair command.
2. **metapac 0.10.3, same fixture.** The first `sync` fails like apt. The second
   `sync` reports "nothing to install as there are no missing packages" and
   exits 0 while dpkg still says `iF`. `unmanaged` does not list the package.
   `clean` with an empty group removes `depgatec` **and** the image's
   `ca-certificates` and `dpkg-dev`, exiting 0.
3. **plain apt, same fixture.** Both `apt-get install` runs exit 100 and the
   second re-runs the postinst (count 2), with the package still `iF`.

## Limits

- One package, one manager, one Debian image, root, no version pin, source,
  `when`, batch or cross-state scenario.
- metapac's `clean` is behaving as documented ("uninstall unmanaged packages").
  The probe records the ownership consequence; it is not a claim that metapac
  is misused.
- The postinst always fails, so no manual repair can end in a configured
  package; the probe measures refusal and repetition, not successful recovery.
