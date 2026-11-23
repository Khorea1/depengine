# 016 preference-change regression evidence

The normalized `observed.json` comes from the **real depengine CLI** executing
against the unchanged 010 simulated Cargo/npm scripts. It is a test of the
executor's decisions, not evidence about real Cargo or npm host behavior.
All HOME/XDG/PATH variables are isolated; the scripts only modify temporary
JSON inventories. The baseline run uses the 015 binary (commit `39ae00cf`)
and reproduces two installs on a preference change.

From this checkout, with the project-pinned Go toolchain and vendored deps:

```sh
go build -o /tmp/depengine-016 .
python3 docs/research/viability-010/demo.py \
  /tmp/depengine-016 /tmp/depengine-016-evidence \
  --cases preference-change tracked unavailable
```

The evidence directory must not exist before the run. Compare its
`observed.json` to this fixture. Stable expectations:

- `preference-change`: after Cargo installs, npm becomes preferred, but `why`
  reports `tracked_method_conflict` and `blocked_by_terminal_error`; the
  second `install` exits nonzero. The Cargo inventory is preserved and npm
  remains empty. No npm install event occurs.
- `tracked`: normal Cargo install/status/remove across independent CLI
  processes still works.
- `unavailable`: when Cargo is absent before any mutation, fallback to npm
  still installs the requested tool.

Additional deterministic unit tests cover labels within a method kind and
native batch preflight. The guard does not auto-adopt unmanaged installations,
remove stale external records, repair partial effects, or provide user-selectable
migration/coexistence. Those require separate, explicit policy contracts.
