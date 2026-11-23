# 024 — Independent state roots and one physical npm package

This **real-manager, isolated experiment reproduces an UNSAFE behavior**, not a successful ownership guarantee. It was executed with the delivery 023 binary and a local npm registry. No public network, system package manager or machine-global npm prefix is required.

## Run

With a Go 1.27+ build of depengine and npm available:

```sh
go build -o /tmp/depengine-cross-state-024 .
python3 -B docs/research/cross-state-024/probe.py \
  --binary /tmp/depengine-cross-state-024 \
  --out /tmp/depengine-cross-state-024-unique-run
```

The output directory **must not exist**. The probe creates its own `HOME`, `XDG_CONFIG_HOME`, two independent `XDG_STATE_HOME` roots, npm prefix, npm cache, package tarball, and local loopback registry. It shadows common system package-manager commands, records calls to the shadows, and asserts none was called. It does not intercept absolute paths or independently validate every possible manager. Run only after reviewing the script or inside a disposable environment.

## What the 30 checks mean

The experiment first executes two **independent** depengine states against the **same physical npm prefix**:

- State A installs `depengine-cross-state-024@1.2.3` for logical tool `primary`.
- State B sees the same package for logical tool `alias`, recording `observed_only` in **state B**.
- State A's `remove --dry-run` offers removal and its actual `remove primary` succeeds. The npm package disappears while B still tracks `alias`.
- State B explicitly forgets its now-stranded observation (metadata only).

This is a **confirmed safety gap**, not a passing contract. The `cross_state_ownership_safe: false` field in `observed.json` is deliberate. The tool reports the vulnerability as reproduced, not repaired.

As a control, the probe then uses **two separate schema files but one common state root**. Both `primary` and `alias` are visible to the delivery 023 same-kind/same-`pkg` guard. Preview and removal are refused; after explicit `forget alias`, removal succeeds. This control proves that the gap is between independent *state roots*, not simply between different *schema files*.

## Scope and operational mitigation

Until cross-state arbitration exists, use **one canonical depengine state root** when separate schemas share a physical package-manager namespace. Do not assume that `XDG_STATE_HOME` isolation creates ownership isolation when npm prefixes, system package managers, or executable directories are shared. Do not use forced state resets or `forget` as a substitute for physical inventory verification. These are operator practices, not program-enforced guarantees.

The coarse per-user host mutation lock serializes cooperating CLI writes across state roots. **It does not discover or compare claims held in those roots.** `internal/state.ClaimLedger` is an in-memory planning primitive; state v5 does not persist a global claim registry. Neither of these can prevent the demonstrated removal. See ADR-010 and `docs/design/state-model.md`.

The test does **not** establish safety or an exhaustive collision model for native managers, cross-manager aliases, multiple OS users, legacy state, out-of-band external changes, absolute executable paths, or library callers that bypass CLI locking.
