# dep-ixd.11 — `why` / `graph` performance audit

## Conclusion

No production optimization is justified by this measurement. `why` and `graph` both pass through the shared `loadProject` pipeline: host facts, whole TOML parse, layer resolution, effective-integrity checks, and global `ValidateSchema`. `why` selects/executes explanation for one requested tool only after that pipeline. For ordinary graph requests, `--only`/`--profile` filtering is already applied after whole-schema validation but before `BuildDeclaredGraph`; dependencies of selected roots are retained. Requests that need direction/depth slicing build the full typed graph because dependent traversal needs successor information. Moving selection before global validation would change the established behavior that an invalid unrelated declaration fails with exit 2. No production load/validation code changed.

The benchmark-only change adds 100-tool graph cells and isolates phase costs. Existing CLI command behavior was measured before/after on identical production code; performance differences are noise, not claimed speedups. Reported old baselines are single samples from the earlier audit; new benchmark rows are repeated one-operation samples and are shown separately rather than treating unlike measurement protocols as a controlled speedup.

## Environment and reproduction

Linux/amd64, AMD Ryzen 9 7900, Go `1.27.3-X:nodwarf5` (`go version go1.27.3-X:nodwarf5 linux/amd64`). Existing synthetic command benchmarks use `writeBenchSchema`: `why` has 100/1,000/5,000 independent tool declarations; graph has five forward `requires` edges per tool and now covers 100/1,000/5,000 in DOT and text. Both set no-manifest, temporary detector, state and cache directories, with command output discarded.

Commands:

```sh
go test ./internal/app -run '^$' -bench '^Benchmark(WhyCommand|GraphCommand)$' -benchmem -benchtime=1x -count=5
go test ./internal/app -run '^$' -bench '^BenchmarkDiagnosticPhases$' -benchmem -benchtime=1x -count=5
go test ./internal/app -run '^$' -bench '^BenchmarkWhyCommand$/^tools=5000$' -benchmem -benchtime=3x -count=5 -cpuprofile /tmp/depengine-ixd11-why5000.cpu
go test ./internal/app -run '^$' -bench '^BenchmarkGraphCommand$/^dot$/^tools=5000$' -benchmem -benchtime=3x -count=5 -cpuprofile /tmp/depengine-ixd11-graph5000.cpu
go tool pprof -top -nodecount=12 /tmp/depengine-ixd11-why5000.cpu
go tool pprof -top -nodecount=12 /tmp/depengine-ixd11-graph5000.cpu
```

For CLI timing/contract smoke, `go build -o /tmp/depengine-ixd11-{baseline,after} .` produced the baseline and after binaries from the same production source; only benchmark-test source changed between builds. Five runs per invocation used generated temporary schemas and detector, isolated `HOME`, `XDG_CONFIG_HOME`, `XDG_CACHE_HOME`, `XDG_STATE_HOME`; manifest and catalog disabled. The full-graph case tags all tools `audit`; the subset CLI fixture tags only `tool00000`, which directly requires five leaf tools (six graph nodes total). Output/stderr hashes and exit statuses were compared across binaries.

## Existing command benchmark, previous single sample vs repeated current samples

Previous single samples are the values recorded in the dep-ixd.11 Beads checkpoint (fast-contracts, `-benchtime=1x`); they are historical reference only, not a controlled before build. New values are medians of five independent `-benchtime=1x` runs after adding graph=100. Allocation columns are median-run values, approximately stable across repetitions.

| Command | Tools | Prior single ms | Current median ms | Current B/op | Current allocs/op |
|---|---:|---:|---:|---:|---:|
| why | 100 | 4.87 | 4.80 | 1,469,792 | 15,430 |
| why | 1,000 | 23.35 | 23.43 | 14,342,832 | 150,596 |
| why | 5,000 | 126.02 | 134.03 | 69,018,920 | 750,854 |
| graph DOT | 100 | — | 5.75 | 2,651,984 | 24,065 |
| graph DOT | 1,000 | 34.53 | 30.81 | 31,444,800 | 238,543 |
| graph DOT | 5,000 | 193.13 | 201.34 | 154,259,832 | 1,191,131 |
| graph text | 100 | — | 6.70 | 2,569,496 | 23,296 |
| graph text | 1,000 | 35.99 | 37.45 | 30,610,888 | 231,320 |
| graph text | 5,000 | 193.10 | 197.39 | 149,314,488 | 1,155,875 |

The variance between the older single sample and repeated cells, especially at 5,000, precludes attributing small differences to code. Earlier round-two report similarly recorded approximately 132 ms for `why` and 559 ms for `graph` 5,000 in a different measurement setup; those are not combined with this synthetic fixture table.

## Per-phase measurements

`BenchmarkDiagnosticPhases` performs five independent `-benchtime=1x` samples for each stage; values below are medians, rounded to ms. It invokes the production parser, layer resolver, integrity/global validation, method explanation/selection, graph builder/projector, report builder, and renderer/JSON encoder against the same generated data shape. This decomposition is phase-isolated (not additive end-to-end timing).

### `why` (one queried tool)

| Tools | TOML parse | Layer resolution | Effective + schema validation | Explain/select one | Why report projection | JSON encode/output |
|---:|---:|---:|---:|---:|---:|---:|
| 100 | 0.83 | 0.11 | 1.00 | 0.04 | 0.01 | 0.09 |
| 1,000 | 7.58 | 0.73 | 8.34 | 0.03 | 0.00 | 0.06 |
| 5,000 | 81.46 | 3.68 | 45.51 | 0.05 | 0.01 | 0.10 |

### `graph` phase isolation

| Tools | TOML parse | Layer resolution | Effective + schema validation | Build full declared graph | Select one candidate | Profile-filter + build subset | Project declared view | DOT render/output |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 100 | 1.00 | 0.12 | 1.15 | 0.12 | 0.067 | 0.009 | 0.03 | 0.135 |
| 1,000 | 8.71 | 0.63 | 11.46 | 1.27 | 0.056 | 0.030 | 0.20 | 0.895 |
| 5,000 | 85.02 | 5.65 | 65.18 | 8.85 | 0.064 | 0.171 | 1.54 | 6.137 |

The phase benchmark's `profile-filter-build-one-tool` case is specifically a one-node isolated case: it tags the final unreferenced tool, which has no `requires`. It measures whole-map profile filtering plus graph construction of that single node, not a dependency closure. Separately, the CLI subset smoke uses a root with five direct leaf dependencies (six graph nodes total), as described below. Both paths still validate every declaration first. The projection column measures only `graph.DeclaredView`; it does not measure a resolved all-candidate projection. `output-dot` operates on a prebuilt, non-empty projection initialized outside the subbenchmark, so selecting that row independently renders the intended declared graph. These are isolated microbenchmarks, not additive CLI timings.

Filtering before parse or global validation could save work, but violates the existing global-error contract. The ordinary filtered graph path already avoids constructing graph data for unrelated tools after validation; no further safe production optimization was demonstrated. Dependent/depth slices intentionally construct the complete typed graph to preserve successor traversal. Phase samples show where time is spent but should not be summed to estimate CLI time because each subbenchmark resets its own harness and GC/cache effects differ.

## Repeated CPU profiles

Both profiles contain 5 repetitions of 3 benchmark operations at 5,000 tools; `go test` selected and printed the named benchmark rows (not an empty benchmark regex). CPU profile top:

- `why`: 3,340 ms sampled total; `memeqbody` 21.26% flat; TOML `SeenTracker.find` 28.44% cumulative; GC span scan 3.59% flat. Remaining samples are split across TOML tracker/map work, runtime and other validation.
- graph DOT: 5,490 ms sampled total; `memeqbody` 10.38% flat; TOML `SeenTracker.find` 12.75% cumulative; `runtime.tryDeferToSpanScan` 6.38% flat; `runtime.memmove` 4.19% flat; `Graph.Canonicalize` appeared at 2.19% flat. No one avoidable app-level routine dominates enough to justify a semantic shortcut; the CPU sample also includes allocation/GC pressure.

Profile artifacts are local `/tmp/depengine-ixd11-{why5000,graph5000}.cpu`; regenerate using the commands above.

## Real CLI before/after contract smoke

Five invocations per binary per case (baseline and after built at unchanged production code); outputs were byte-identical, including stderr and exit status. Times are medians of five process runs; no timing delta is claimed as a speedup.

Full graph outputs (all tools tagged `audit`), for sizes 100 / 1,000 / 5,000:

| CLI case | 100 before/after | 1,000 before/after | 5,000 before/after | Result |
|---|---:|---:|---:|---|
| `why tool00000` text | 6.54 / 6.44 ms | 35.17 / 34.31 ms | 189.19 / 195.95 ms | exit 0; same stdout/stderr hashes |
| `why tool00000 --json` | 6.99 / 6.84 ms | 38.91 / 38.74 ms | 201.11 / 204.60 ms | exit 0; same stdout/stderr hashes |
| `graph --format dot --profile audit --view declared` | 7.18 / 6.87 ms | 42.81 / 41.33 ms | 220.51 / 227.24 ms | exit 0; identical output hashes |
| same, `--view effective` | 7.09 / 6.76 ms | 43.51 / 42.22 ms | 223.71 / 227.46 ms | exit 0; identical output hashes |
| same, `--view resolved` | 7.06 / 7.22 ms | 42.70 / 42.07 ms | 226.80 / 228.68 ms | exit 0; identical output hashes |

The filtered CLI graph fixture tags only `tool00000` and gives it five direct leaf dependencies (`tool00001` through `tool00005`), with no further edges; therefore its graph output contains six nodes joined by five edges. That is distinct from the phase benchmark's one-node profile case. Outputs matched in declared/effective/resolved views. For every size and view: stdout 172 bytes, SHA-256 `0629f1dd84cb156cc63be9cdbb8119c5a800c31f72a563754aca26ba277048dd`; stderr empty, SHA-256 `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855`; exit 0. Median before/after timings were:

| Tools | Declared ms | Effective ms | Resolved ms |
|---:|---:|---:|---:|
| 100 | 4.86 / 5.07 | 5.35 / 5.27 | 4.81 / 4.50 |
| 1,000 | 24.78 / 23.94 | 25.08 / 24.44 | 24.33 / 24.76 |
| 5,000 | 136.59 / 131.89 | 137.01 / 143.74 | 144.09 / 139.26 |

A separate invalid-schema case put a bad `method_only` value on an unrelated tool: both binaries returned exit 2, stdout empty, with identical validation diagnostics. This confirms that profile/why selection does not bypass whole-schema validation. Differences are observational timing variation, not measured optimization: the baseline and after builds contain identical production code and only benchmark sources differ. Timings vary run to run and should not be interpreted as controlled before/after performance changes.

## Code paths, decision, and scope

`internal/app/helpers.go:122-184` is the canonical full project loader: parse, `ResolveLayers`, effective integrity and `ValidateSchema`. `internal/app/graph_why.go:109-113,123-148` loads and validates the whole schema, then applies ordinary filters before graph construction; dependent/depth slices use the full typed graph because successors are needed. `runWhy` calls the same loader at lines 352-380 and explains one selected tool afterward. `internal/app/graph_view.go:47-61` constructs the full declared graph before slicing for direction/depth.

Changed benchmark-only source: `internal/app/bench_diagnostic_phases_test.go:19-195` and graph size list in `internal/app/bench_update_why_graph_test.go:155-182`. No production files, corpus, authoring data, schemas or user-facing behavior changed. Conclusion: do not introduce lazy/partial project loading or weaken global validation. The existing graph filter-before-build path already avoids constructing unrelated graph nodes after global validation; no additional safe change is justified. No performance speedup is claimed.
