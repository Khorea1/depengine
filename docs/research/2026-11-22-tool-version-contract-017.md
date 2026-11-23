# Delivery 017 — explicit tool-wide exact-version contract

Status: controlled correctness repair; production release not verified against
real Arch, Termux, Windows, npm, pnpm, Cargo, or native-manager installations.

## Why this exists

Delivery 009 showed that pinning a Cargo candidate did not constrain a native
fallback. This was correct under the historic schema contract: method-local
`version` is scoped to that method. It becomes unsafe only when the caller
assumes the fallback is required to honor the same version. Changing the
meaning of existing method-local versions would be a compatibility break.

## Contract

A new optional `tools.<name>.version = "1.2.3"` declares an exact **tool-wide**
version. For every candidate selected by method policy:

1. Validate that a registry method can represent an exact version, including
   known source restrictions. A native method cannot currently replay a
   specified version, so it is ineligible; a `cargo` Git source is likewise
   ineligible; HTTP requires the supported `go-json` resolver and a full
   `major.minor.patch` selector.
2. Project the tool version into an execution-local candidate without editing
   the schema. Reject any conflicting method-local `version` instead of
   silently overriding it.
3. Skip incapable methods with the typed `unsupported_capability` diagnostic;
   report them as `skip_capability` in `why`. Refuse schema validation when no
   selected candidate is capable. Static `validate` checks projected plans.
4. Preserve candidate identity for explanations, legacy pins, status and
   upgrades despite the execution-local copy. Include an explicit tool-wide
   version in state hashes; old hashes remain unchanged when the field is absent.
5. Keep legacy method-local version semantics unchanged without the new field.
   Do not use this mechanism as an implicit manager migration, guarantee that
   a version exists in a remote registry, or promise native version pinning.

Example:

```toml
schema_version = 1

[tools.demo]
version = "1.2.3"
method_only = ["native", "npm"]
native = "demo"
npm = "demo"
```

`native` is skipped; npm is asked for `demo@1.2.3`. No second method may
install an unversioned `demo` if npm fails. If npm is unavailable, there is
no valid fallback, so the requested version cannot silently weaken.

## Evidence and limits

Controlled tests exercise parsing, layer precedence, conflict rejection,
immutable projection, method-local compatibility, selected-method ordering,
`why` planning and installation via a mock npm adapter, direct planner gates,
state hash changes, and the tracked-method lookup in status/upgrade. Build,
vet, focused race tests, and the full unit suite are required delivery gates;
refer to the final delivery report for their actual results.

Remaining work before release claims: real-manager/version probes; ambiguous
versions and ecosystem-specific aliases; lock v1/v2 interactions under real
registry data; platform-specific version syntax and unavailable versions.
This is an **opt-in** version obligation, not a generic global version resolver.
