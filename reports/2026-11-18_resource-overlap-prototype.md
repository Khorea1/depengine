# ADR-010 / dep-vd0: conservative resource-overlap prototype

Date: 2026-11-18. Scope: read-only comparison in `internal/plan`.

## Behavior

- `CompareProspectiveTargets` returns `same` only for identical, complete target keys (scope/kind/identity); every other case is `unknown`.
- `CompareProspectiveEffectEnvelopes` finds one known shared target across the steps of two candidate envelopes without interpreting unknown write phases as exhaustive. No shared target means `unknown`, **not** `disjoint`.
- `disjoint` is an explicit reserved result requiring independent proof of exhaustive write-sets and no aliasing. Current adapters do not provide that proof. Even different canonical path strings can denote overlapping physical storage.
- The comparison is side-effect-free, does not read or mutate the host, and is **not** an admission gate. A shared target does not confer ownership or imply all write effects are equal.

## Verification

- `go test -race ./internal/plan -run TestCompareProspective -count=1` passed.
- Microbenchmark (`go test ./internal/plan -run '^$' -bench BenchmarkCompareProspective -benchtime=120ms`), on this environment: 1 target ~94 ns / 0 B, 10 targets ~1.1 µs / 1,064 B, 100 targets ~15 µs / 15,496 B. These are illustrative and **not** end-to-end throughput measurements.

## Next design requirement

A trustworthy namespace/alias proof is required before the comparator may ever emit `disjoint`. The prospective-effect classifications remain `unknown` for concrete adapters and the global claim ledger remains disconnected from the executor.
