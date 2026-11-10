# dep-avu.8 — OCI digest resolver candidate evaluation

## Experiment boundary and observed protocol behavior

The POC module is `.dev/references/research-external-boundaries-2026-11-08/oci` (`github.com/google/go-containerregistry v0.22.1`); production `go.mod` and `internal/containerregistry` are unchanged. Local HTTP Distribution fixtures exercised HEAD and GET against the same manifest/digest. Both candidate APIs returned the same digest. Request log: `GET /v2/`, `HEAD /v2/.../manifests/stable`, `GET /v2/`, `GET /v2/.../manifests/stable`; the extra `/v2/` ping occurs per operation. HEAD fixture supplies `Content-Length`, which is required by candidate behavior in the recorded case.

Bearer was verified with a corrected Distribution-style server: challenge on `/v2/`, Basic-authenticated token endpoint, then Bearer token acceptance at `/v2/` and manifest. No general Bearer incompatibility is claimed; initial manifest-only fixture failure was a fixture/configuration issue. Existing production resolver test continues to cover its manifest-only challenge behavior.

Additional passing local candidate checks: cancellation propagates; cross-host redirect strips Basic Authorization; and context/HTTP fixture exchanges reach the indicated target. The private registry test uses default `name.NewTag` with no `name.Insecure` option and observes `10.23.45.67:5000` resolved as HTTP; upstream `pkg/name/registry.go` explicitly selects HTTP for RFC1918 addresses. Therefore this is default behavior, not an explicitly opted-in-only observation. The same-host test observes `https://registry.example` redirecting to and following `http://registry.example`.

A local `remote.Get` accepted a 16 MiB + 1 byte response. Production resolver uses a 16 MiB `io.LimitReader` cap; upstream `fetcher.go` declares a 100 MiB manifest limit. This is a concrete resource-bound mismatch.

## Before/after measurements

Linux/amd64, AMD Ryzen 9 7900, same loopback HTTP registry and HEAD digest workload. A temporary benchmark in `internal/containerregistry` was run using an isolated module file and removed afterwards; both variants execute their actual resolver paths. `-benchmem`, one benchmark run:

| Implementation | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| Current `ResolveTagDigest` | 28,302 | 7,530 | 81 |
| Candidate `remote.Head` | 286,729 | 53,366 | 361 |

This workload-specific HEAD result favors current code; it is not a broad production workload model.

Same-purpose minimal static Linux/amd64 commands, built with `CGO_ENABLED=0 go build -trimpath -ldflags='-s -w'`:

| Command | Binary bytes |
|---|---:|
| Current resolver wrapper | 6,959,264 |
| `remote.Head` candidate wrapper | 7,213,216 |

Candidate adds 253,952 bytes (+3.65%) for these minimal commands. This is not a full `depengine` binary delta. Earlier `CGO_ENABLED=0 go test -c` candidate test binary was 12,583,500 bytes and is not used as a production comparison.

Baseline code: `internal/containerregistry/resolver.go` 339 lines and `internal/containerref/ref.go` 138 lines (477 total), with 85 `if`, 1 `switch`, and 7 `for` tokens by source scan. The files include source/ref validation, safe loopback/HTTP policy, HEAD/GET fallback and digest checks, manifest and token reply bounds, Bearer parsing/token exchange, credential scoping, and transport redirects. Candidate linked upstream Go source: 242 Go files / 59,624 lines; these are library source totals, not LOC removable by a cutover. Candidate has 9 linked third-party modules; full `go list -m all` graph has 48 modules. Baseline minimal wrapper links no third-party modules beyond the repository module. `go list -deps` linked-candidate modules: `go-containerregistry`, Docker CLI, Docker credential helpers, klauspost/compress, OCI digest/image-spec, logrus, x/sync, x/sys.

Observed license files for the nine linked third-party modules: Apache-style for go-containerregistry, docker/cli, klauspost/compress, opencontainers/go-digest, opencontainers/image-spec; MIT-style for docker-credential-helpers and logrus; BSD-style for x/sync and x/sys. This classification was read from linked modules' license files. `govulncheck ./...` on the POC reported `No vulnerabilities found`. This is not a legal opinion or a claim about modules not linked into the candidate executable.

## Decision: reject adoption

Vetoes are measured against the required transport and resource policy: default private RFC1918 endpoints use HTTP; same-host HTTPS→HTTP redirects are followed; candidate accepts manifests above the production 16 MiB ceiling. Candidate's cross-host Authorization redaction, cancellation, and Bearer token exchange passed. No assertion of Bearer incapability or private-network bug based on explicit `name.Insecure` remains; the default-scheme test establishes the actual default separately.

A minimally correct wrapper would still need to keep explicit ref validation, require allowed HTTP only for loopback, prevent HTTPS downgrade and unsafe redirect destinations, preserve credential/token scoping, and enforce the 16 MiB manifest bound across HEAD/GET fallbacks. These wrapper requirements are **[INFERENCE]** from the production contract and observed API differences, not an implemented cutover. The comparative code totals are not claimed as removable LOC. Candidate also loses on the measured HEAD benchmark and minimal binary size. The existing resolver remains preferable for the measured contract; reject go-containerregistry for adoption in this POC. No cutover task is proposed because adoption is rejected.

## OS/runtime evidence and remaining limits

Repository CI workflow lists Ubuntu, macOS, FreeBSD, OpenBSD, NetBSD, Windows, and Android jobs. No candidate runtime was exercised on those target systems in this audit, and no CI jobs were run/triggered. This report makes no cross-compile or runtime claim about those systems. Required `go test -race ./internal/containerregistry ./internal/containerref` was previously observed passing; POC race tests and `govulncheck` also passed. The earlier POC static test-binary number is retained only as supplemental evidence. Full `depengine` production binary comparison and any cross-platform runtime validation remain unmeasured; the minimal static command comparison is the executed binary-size comparison for this rejection decision.
