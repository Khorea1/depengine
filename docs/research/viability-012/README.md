# Viability 012 — policy expressibility and maintenance inventory

This directory accompanies `../2026-11-22-viability-decision-012.md`.

- `examples/depengine-arch-priority.toml`: the *real depengine* schema, tried with read-only `why` on Debian.
- `examples/metapac-config.toml` and `metapac-*-group.toml`: **illustrative** source-backed TOML formats for hostname-specific package lists, not an executed metapac evaluation or a demonstration of ordered per-tool fallback.
- `measure.py`: counts tracked Go code/test and curated recipe TOML files/lines. No claim of comparative quality.
- `probe.py`: parses the fixtures with Python's standard `tomllib`, executes only depengine `why` under isolated XDG paths and records diagnostics and maintenance inventory.
- `observed.json`: an observed run. Results differ by host, system packages and binary revision.

Run from the repository root with an existing built binary:

```sh
python3 -B docs/research/viability-012/probe.py /absolute/path/to/depengine \
  --repo . --out /tmp/depengine-012-observed.json
```

The probe does not install, update or remove software and does not validate competitor semantics. It is **not a comparative benchmark**.
