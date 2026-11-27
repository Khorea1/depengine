# 036: real CLI boundary for a failing before-install hook

Executable evidence for
[research 2026-11-26 pre-hook install boundary 036](../2026-11-26-prehook-install-boundary-036.md).

A real depengine binary runs against a schema whose `pre_install` argv hook
appends to a file outside depengine state and exits 1. `npm` is shadowed by a
wrapper that logs every call, delegates read-only observation to the real npm,
and refuses any mutating subcommand, so the probe proves the adapter never
mutated anything.

## Run

```sh
go build -o /tmp/depengine-036 .
python3 docs/research/prehook-install-boundary-036/probe.py /tmp/depengine-036
```

The probe refuses to reuse an existing `run/` directory and rewrites
`observed.json` with normalized paths.

## Checks (11/11)

1. first `install` exits 1 and the hook ran exactly once;
2. no npm mutation was attempted;
3. the tool was not tracked as installed, and `install_attempts.probe` exists;
4. `audit` reports `E_INSTALL_ATTEMPT_UNRESOLVED` and no longer tells the
   operator to install the blocked tool;
5. the retry exits 3 without running the hook again;
6. `forget` releases the attempt, and the next explicit install re-runs the
   hook (two recorded side effects) — that is what an explicit release
   authorizes.

## Limits

- No package was installed: the hook fails before the adapter, and npm mutation
  is shadowed. This is not a real-manager install test.
- One Linux host (Arch-like), one schema, one hook command. Upgrade hooks,
  source/preparation journals and native batching are out of scope.
