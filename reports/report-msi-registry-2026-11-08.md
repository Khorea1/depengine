# dep-avu.4 — Windows Registry MSI lookup

## Outcome

Commit `6514198` on `fix/external-boundary-audit` (base `f8038d6`) validates `REG_SZ`/`REG_EXPAND_SZ`, returns an empty string for a valid zero-byte string without dereferencing `buf[0]`, rejects unexpected/odd-sized values, and propagates non-absence errors from subkey/value access. HKCU/HKLM order, both WOW64 views, ProductCode fallback, display-name/publisher checks, and key-close operations remain in `findInRegistry`. Added a real HKCU temporary-registry fixture; no administrator privileges are needed.

## Reproduction and verification

- Before: built the original decoder as a Windows/amd64 test binary and ran `WINEDEBUG=-all wine ... -test.run '^TestRegistryStringHandlesEmptyAndUnexpectedTypes$' -test.v`. A real zero-length `REG_SZ` fixture reproduced `panic: runtime error: index out of range [0] with length 0` at the old `&buf[0]` (exit 2).
- After: `GOOS=windows GOARCH=amd64 go test -c -o /tmp/depengine-msi.test.exe ./internal/msi` succeeded; `WINEDEBUG=-all wine /tmp/depengine-msi.test.exe -test.v` passed, including empty `REG_SZ` and `REG_DWORD` rejection.
- `go test -race ./internal/msi` passed on Linux. The commit hook passed gofmt, `go build` and `go vet`.
- Host is Linux/amd64. Wine 11.21, Docker, Podman and QEMU x86_64 exist; no Windows guest or live remote Windows runner was available. CI workflow has a native Windows job, but none was triggered. Wine is emulation, not native validation: native Windows `go test -race` and temporary-registry smoke remain acceptance gaps.

## x/sys comparison / decision

`go list -m all` showed `golang.org/x/sys` is not currently in the production module graph. Inspected candidate `golang.org/x/sys v0.49.0` (Go 1.26, BSD-style license). Its `registry.Key.GetStringValue` checks string types and zero-length data, but still uses unsafe internally; `ReadSubKeyNames` locks an OS thread and materializes every subkey name in a slice, while the current code enumerates one name at a time. Adopting it would add one direct module and replace only a small low-level section; it does not remove the existing host/view/name/publisher identity logic. Kept the localized syscall fix rather than changing enumeration strategy or adding an otherwise absent dependency. A direct candidate-vs-current production binary-size comparison was not run; the before/after Windows test executables were 13,570,560 and 13,566,976 bytes respectively, but these are not an x/sys comparison. The native Windows acceptance gate is pending.
