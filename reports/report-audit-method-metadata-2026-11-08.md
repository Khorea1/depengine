# dep-avu.10 — method metadata source-to-consumer inventory

## Source → consumer map

| Source | Materialization / consumer | Evidence | Assessment |
|---|---|---|---|
| `internal/methodkind/fieldSemantics` | `finalizeContracts` materializes `Field.Semantic` into each `Contract.Fields` entry; runtime consumers use the finalized contract | `internal/methodkind/field_semantics.go:24-99`, `methodkind.go:448-457` | `Field.Semantic` is derived, not a second manually authored declaration. `internal/exec/verification_identity.go` maps package/source semantic fields into resolved identity; `internal/planner/identity.go` uses source identity to project `url`; `internal/validate/semantic.go` recognizes URL source semantics during validation. Keep the materialized field: consumers receive a contract with all metadata in one place. |
| `methodkind.Contracts` / `Lookup` | Runtime config validation and generated JSON Schema | `internal/config/jsonschema.go:15-31`, `cmd/schema-gen/main.go:11-20` | Contracts are the source for both runtime and generated schema. `schema/depengine.schema.json` is deterministic output, not a second generator/source. |
| `Field.Effects` | Test-only coverage evidence maps plus differential probes | `internal/contracttest/coverage.go`, `runtime_coverage.go`, `execution_coverage.go`, `verification_coverage.go`, `coverage_test.go` | Static entries link exact `kind.field` effects to consumers/rationale. Probe outcomes remain hand-authored; no expected behavior is generated from the production implementation. |
| Method field documentation | Human-authored schema reference/examples | `docs/schema-reference.md`, especially the `Method reference` tables and field-specific sections | Documentation explains meaning and authoring; it is not consumed by runtime/schema generation. Replacing prose with generated material would add a generator/template source without demonstrated reduction or consistency failure. |
| Semantic classification tests | Contract/registry consistency | `internal/methodkind/field_semantics_test.go:5-32` | `TestEveryContractFieldHasExplicitSemanticClassification` checks non-unknown finalized semantics, equality with the registry, and stale registry names. `TestSemanticRegistryCoversEveryPublicFieldName` overlaps the non-unknown coverage check; this is test-level overlap, not duplicate production metadata. No code change was needed to fulfill this audit. |

## Decision

**Non-adopt / no code change.** There is one authored semantic map and a derived field on finalized contracts; no parallel authored metadata source or second schema generator was found. Keep human documentation independent and keep behavioral probe expectations independent of implementation metadata. No additional generator, schema source, or source-text test is justified by the evidence.

## Verification

- `go test -race ./internal/methodkind ./internal/config ./internal/contracttest` passed.
- `go run ./cmd/schema-gen -output /tmp/depengine.schema.generated.json` generated the schema; `cmp` with `schema/depengine.schema.json` was identical; `python -m json.tool` accepted the generated JSON.
- No production/docs/schema changes were required. Third criterion is conditional on a code change and is not applicable because this audit concluded non-adopt.
