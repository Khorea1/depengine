# Delivery 031 — Real-manager evidence for cross-state install refusal

**Date:** 2026-11-23 (America/Recife).
**Scope:** real npm validation of the install/upgrade side of delivery 030's
guard. No production change in this delivery.

## Why

Delivery 030 refused removals while another live state root tracked the same
declared package, and extended the executor to refuse an install/upgrade that
would replace a package another root tracks at a **different concrete version**.
That install-side guard had only hermetic executor evidence. This delivery
reproduces it with real npm, a loopback registry and two packed versions.

## Result

[Probe 031](cross-state-install-031/README.md): **23/23 checks**.

- Root B installs `1.2.3` and owns it.
- Root A, pinned to `2.0.0`, is refused in both dry-run and real install; npm
  stays at `1.2.3` and A writes no record.
- A pinned to the same `1.2.3` is accepted as an `observed_only` observation:
  equal versions share the package instead of blocking.
- B's removal is refused while A still tracks it, and succeeds only after A's
  explicit `forget`.
- No system package-manager shim is invoked; all traffic is loopback.

## What this proves, and what it does not

Proven: with two live state roots on one npm prefix, depengine no longer
replaces a version another root owns, keeps the installed package untouched,
records nothing on refusal, and still allows compatible equal-version sharing.

Not proven: the guard only compares declared kind, package and concrete version.
Unknown versions keep the previous behavior (no refusal), cross-kind overlap
stays `unknown`, and HTTP/archive artifacts without versions are outside it.
The registry is temp-backed and per OS user, so after a reboot or temp cleanup
roots that have not run since are invisible and a replacement may proceed — a
documented blind spot, never a claim of disjointness. Native managers,
authenticated registries and concurrent depengine processes are not exercised.
