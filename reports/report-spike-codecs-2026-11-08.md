# dep-avu.9 — independent XZ and Zstandard reader POCs

The two codecs were tested independently under `.dev/references/research-external-boundaries-2026-11-08/{xz,zstd}`. Candidate modules are isolated; production `go.mod` and extractor remain unchanged. Host is Linux/amd64, AMD Ryzen 9 7900, Go `1.27.3-X:nodwarf5` (`go version go1.27.3-X:nodwarf5 linux/amd64`), with system `xz` and `zstd` CLIs.

## XZ — reject candidate

POC uses `github.com/ulikunitz/xz v0.5.17`. Tests create XZ data using the system CLI, verify valid payload decode, truncated input rejection, corrupt-input/checksum rejection, and candidate-reader output through the existing `extractTarStream` rooted `os.Root` tar materializer. A context-cancelled input reader is observed as `context.Canceled` by the decoder/materializer. The actual extractor package's existing race suite passed (`go test -race ./internal/httpdownload`); candidate-specific temporary integration tests also passed with isolated `-modfile`.

Two concrete compatibility/resource failures reject adoption:

- A valid `xz --x86 --lzma2=dict=1MiB` stream decodes correctly with system `xz -d -c`, but `ulikunitz/xz` returns `xz: unsupported filter count`.
- A fixture emitted with `xz --lzma2=dict=8MiB` decodes despite `ReaderConfig{DictCap: 1<<20}`. Source inspection confirms the XZ LZMA2 filter raises the configured `DictCap` to the value declared in the stream instead of rejecting a larger dictionary; this setting is not a safe dictionary ceiling.

Same-payload comparison (425,984 uncompressed bytes), `go test -bench='BenchmarkXZ(Reader|Subprocess)$' -benchmem -count=1 .`, Go 1.27.3-X:nodwarf5:

| Reader | ns/op | MB/s | B/op | allocs/op |
|---|---:|---:|---:|---:|
| Candidate Go reader | 541,902 | 786.09 | 8,447,142 | 1,695 |
| Existing `xz -d -c` subprocess | 1,142,582 | 372.83 | 42,518 | 107 |

Reader-only benchmark reduces time but allocates about 8.4 MB/op. Minimal same-purpose CGO-disabled stripped binaries (`go build -trimpath -ldflags='-s -w'`): direct candidate 2,011,296 bytes; subprocess wrapper 1,720,480 bytes (+290,816 bytes). `CGO_ENABLED=0 go test -c` test binary 5,166,646 bytes is supplementary, not the production-like binary comparison. Both isolated module graphs contain 2 modules (main plus candidate); candidate XZ has a BSD-3-Clause-style license. `govulncheck ./...`: `No vulnerabilities found`.

Decision: **reject XZ library adoption**; keep external XZ decoder. Filter incompatibility and ineffective dictionary cap are measured vetoes despite benchmark speed. These tests exercised ordinary XZ CRC/trailer validation through complete read; no claim is made for every optional XZ filter.

## Zstandard — reject adoption in this audit

POC uses `github.com/klauspost/compress/zstd v1.20.3`. System CLI generates a checksum-enabled valid frame, truncated frame, and damaged frame. Candidate reader decodes the good frame, rejects truncation/corruption, and accepts configured `WithDecoderMaxMemory(1<<20)` / `WithDecoderMaxWindow(1<<20)` limits by rejecting a `zstd --long=22 --check` fixture. A temporary integration test in `internal/httpdownload` decoded candidate frames using 8 MiB decoder memory/window options and passed them to the existing `extractTarStream`/`os.Root` materializer. It verified normal file creation and in-root symlink/hardlink creation; rejected `../` traversal and escaping symlink/hardlink without creating outside paths; and observed cancellation in the candidate-reader/rooted extractor smoke. Concatenated second frames with >16 MiB trailing expansion were rejected by the existing trailer limit; trailing garbage after a valid frame was rejected. A separate near-limit budget-writer smoke confirmed that a write crossing the 4 GiB aggregate expansion cap writes only remaining bytes and errors. These tests use the production materializer and budget implementation; the full 4 GiB expanded payload was not materialized. Existing extractor race tests passed separately; no production extractor change or dependency addition was made.

Same-payload comparison (425,984 uncompressed bytes), `go test -bench='BenchmarkZstd(Reader|Subprocess)$' -benchmem -count=1 .`, Go 1.27.3-X:nodwarf5:

| Reader | ns/op | MB/s | B/op | allocs/op |
|---|---:|---:|---:|---:|
| Candidate Go reader | 430,351 | 989.85 | 2,931,207 | 47 |
| Existing `zstd -q -d -c` subprocess | 1,132,124 | 376.27 | 42,395 | 107 |

Minimal same-purpose CGO-disabled stripped binaries: direct candidate 2,203,808 bytes; subprocess wrapper 1,720,480 bytes (+483,328 bytes). Test binary: 5,344,819 bytes. Candidate module graph has 2 modules (main plus klauspost/compress); its license is BSD-3-Clause-style. `govulncheck ./...`: `No vulnerabilities found`.

Decision: **reject Zstandard library adoption for this audit; retain the external decoder**. The POC reader is faster and uses fewer allocations on the measured payload, but allocates more bytes per operation (2.9 MB/op versus 42 KB/op), adds 483,328 bytes to the minimal stripped binary, and sampled about 4.7 MiB more RSS on the compressible fixture. The rooted extractor handled valid files and safe links, rejected traversal/escaping links, enforced its trailing-data ceiling over concatenated frames, and rejected trailing garbage; the existing budget writer was also exercised at the cap without generating a multi-gigabyte artifact. These results establish the materializer/budget contract but do not establish a production-wide resource/performance win that justifies replacing the current subprocess boundary in this audit. No production migration or dependency addition is warranted by these measurements.

## Sampled process RSS

A separate 27,262,976-byte highly compressible input was decoded using the minimal direct-reader and subprocess binaries. Peak sampled `VmRSS` via `/proc/<pid>/status` at 1 ms polling intervals (not OS high-water RSS): XZ Go reader 25,420 KiB / `xz -d -c` 5,988 KiB; Zstandard Go reader 10,652 KiB / `zstd -d -c` 5,976 KiB. Each process exited 0. Sampling can miss brief peaks; this is observational, fixture-specific RSS, not a worst-case bound. It supports rejecting XZ's substantially higher reader memory on this payload; Zstandard's ~4.7 MiB sampled overhead is lower but still above the subprocess baseline. The Zstandard decoder was separately exercised with explicit 8 MiB max memory/window settings through the rooted materializer; no RSS claim for that bounded setting was measured.

## Build/OS evidence and limits

Both codec POC test packages cross-compiled with `CGO_ENABLED=0` for Linux/amd64 (runtime tests and benchmarks above), macOS/arm64, FreeBSD/amd64, OpenBSD/amd64, NetBSD/amd64, and Windows/amd64. Android/amd64 cross-compilation failed with Go's `android/amd64 requires external (cgo) linking, but cgo is not enabled`; this is a build constraint, not decoder runtime evidence. CI config includes Ubuntu, macOS, FreeBSD, OpenBSD, NetBSD, Windows, and Android jobs; only Linux was run natively here. No claim of target-native execution is made for cross-compiled platforms.

Reproduction: from each codec module, run `go test -v -bench='<codec-specific reader and subprocess benchmarks>' -benchmem -count=1 .`, `govulncheck ./...`, `CGO_ENABLED=0 go test -c`, and static direct/subprocess builds with `CGO_ENABLED=0 go build -trimpath -ldflags='-s -w'`. The final measured benchmarks ran with `go1.27.3-X:nodwarf5`; stripped binary sizes were rebuilt with the same toolchain. Candidate-specific rooted/cancellation/link/trailer integration ran once using temporary test source `internal/httpdownload/codec_candidate_spike_test.go` with `.dev/references/.../root.mod`; it was removed after the successful smoke. The separately exercised budget writer started at `archiveExpansionLimit-3`, wrote five bytes, wrote only three, and returned the cap error; a full 4 GiB expanded archive was not generated. `root.mod`/`root.sum` are isolated from production `go.mod`.
