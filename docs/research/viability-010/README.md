# Black-box viability demonstration: managed lifecycle and fallback

This is an **execution experiment with the real depengine binary and fake
Cargo/npm executables**. It is **not** an installation of real packages,
not a competitor benchmark, and not proof of universal behavior on production
hosts. Only the fake managers' isolated JSON inventories are mutated.

## Rerun

From the repository root, with the Go version pinned by `go.mod` and vendored
dependencies available:

```sh
go build -o /tmp/depengine-viability-010 .
python3 docs/research/viability-010/demo.py \
  /tmp/depengine-viability-010 /tmp/depengine-010-output
```

`/tmp/depengine-010-output` **must not exist** before execution. The script
intentionally refuses to overwrite evidence. For shorter runs, split cases:

```sh
python3 docs/research/viability-010/demo.py \
  /tmp/depengine-viability-010 /tmp/depengine-010-a \
  --cases tracked unavailable failure-before preexisting drift
python3 docs/research/viability-010/demo.py \
  /tmp/depengine-viability-010 /tmp/depengine-010-b \
  --cases failure-after preference-change
```

The program generates a `cargo` or `npm` stub on an otherwise empty subprocess
`PATH`, with the shebang pointing at the invoking Python interpreter. Each
scenario has its own `HOME`, `XDG_CONFIG_HOME`, `XDG_STATE_HOME`, schema,
lockfile, manager inventory and append-only command log. No privileges,
network requests, real manager installations or host package removals are
requested. All operations use the actual depengine CLI; each invocation runs
in a fresh process. Output includes a full `summary.json`, individual
command documents, an `events.json` manager trace per scenario, and a compact
`observed.json` with unstable host data removed.

The checked-in [`observed.json`](observed.json) was assembled from the two
shorter runs against commit `c13e61ed`, using binary SHA-256
`170af99b691e3cbd40ad571b8eff7835af72e85ade32b3d53d83d252a4708e7c`.
The baseline result records a **dangerous behavior**; reproducing it is not a
pass condition for future, corrected code. Inspect the inventories and the
actual subprocess arguments rather than interpreting a zero exit code alone.

## What each scenario establishes

| Case | Question | Required observation |
| --- | --- | --- |
| `tracked` | Can installation be observed and removed after a fresh process? | Cargo records a version; a later `status` sees it; `remove` calls Cargo and it disappears. |
| `unavailable` | Is manager unavailability a valid fallback? | With no Cargo executable, npm is selected. |
| `failure-before` | Does ordinary install error trigger fallback? | Stub fails without mutation; npm is tried. Runtime has no proof there was no mutation. |
| `failure-after` | Is fallback safe after an install with partial effects? | Stub persists Cargo inventory, exits nonzero; depengine then installs with npm; later `remove` leaves Cargo behind. **Safety failure.** |
| `preference-change` | Does reordering methods implicitly migrate? | An existing Cargo install remains; changing priority to npm results in another installation. **Unannounced coexistence.** |
| `preexisting` | Does observing external presence grant ownership? | `why` sees Cargo; `status` says missing with empty depengine state; `remove --dry-run` refuses. |
| `drift` | Is a changed concrete version detected? | `status` reports drift and `remove --dry-run` refuses. |

### Caveats

- A failing fake manager is **not** a real interrupted Cargo/npm process. It
  proves a property of depengine's fallback classification for an adapter
  returning a generic error while independent observable state changed.
- A zero return code for `remove --dry-run --json` may report `failed=[probe]`
  while the log says `would remove`; the output field is not a successful
  removal list. This diagnostic inconsistency was not changed here.
- The scenario demonstrates method-specific version `1.2.3` on both methods;
  it does **not** test cross-manager version equivalence, WSL/Termux, or
  update/upgrade against a real package manager.
- The harness is not an authorization for automatically removing a package
  that belongs to another manager or user. All real destructive experiments
  must use disposable containers/VMs and explicit verification of the target.

Analysis and viability implications: [investigation 010](../2026-11-22-viability-demonstration-010.md).
