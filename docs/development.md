# Development

## Build and test

```sh
go build -o depengine .
go test -race ./...              # focused: go test -race ./internal/<pkg>/
go vet ./...
golangci-lint run
go test ./tests/integration      # CLI against real schema files (builds a temporary binary)
./tests/integration/run.sh       # container matrix: Docker or Podman, network access
scripts/setup-hooks.sh           # once per worktree
```

The commit hook builds and vets the staged tree. The push hook builds, vets,
race-tests and lints each commit tip being pushed, and needs `golangci-lint`.
CI is authoritative for pinned tool versions and the full matrix. Fuzzing,
property tests and platform suites: [testing](testing.md).

## Contribution rules

- Keep parse, order and execute in their packages
  ([architecture](architecture.md)). CLI code never calls a package manager;
  adapters go through `internal/run.Runner`.
- Add tests for behavior changes. Update the [schema reference](schema-reference.md)
  when a field or method changes, and the [adapter checklist](adapter-authoring.md)
  when adding an adapter.
- After changing a command or flag, regenerate the CLI reference:
  `UPDATE_CLI_DOCS=1 go test ./internal/app -run TestCLIDocsGolden`.

## Where things belong

| Content | Location |
|---|---|
| User guides and reference | `docs/`, `README.md` |
| Architecture and engineering constraints | `docs/architecture.md` |
| Accepted design decisions | `docs/design/adr-*.md` |
| Active behavioral and compatibility contracts | `docs/specs/` |
| Research behind a lasting decision | `docs/research/` |
| Unfinished project work | `docs/roadmap.md` |
| Shared agent instructions | `AGENTS.md` |
| Local operator instructions (ignored) | `AGENTS.local.md` |
| Task plans, scratch notes, generated reports | `.dev/` (ignored) |

Commit a note when a future change needs it to be reviewed together with the
code. Otherwise keep it in `.dev/`. When a local note becomes a rule, move it
to `docs/`, an ADR, a spec or `AGENTS.md`, so there is one canonical copy.

Use an **ADR** to preserve a decision and its reasoning; ADRs stay after they
are superseded. Use a **spec** for a contract the code or validation must
follow; update it when the contract changes. Benchmark output and logs belong
in CI artifacts or `.dev/`. Commit a baseline only as an acceptance criterion,
with enough environment data to interpret it.

## Instruction files

`AGENTS.md` holds the shared project contract. `AGENTS.local.md`, beside it
and not version controlled, holds local preferences (tools, paths, shortcuts)
and may refine execution details but not override `AGENTS.md`. Load order:
`AGENTS.md`, then `AGENTS.local.md`. `.dev/` is scratch space, not an
instruction location.
