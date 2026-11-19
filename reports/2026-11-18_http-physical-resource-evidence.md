# Physical resource evidence for HTTP raw-file observations

Tracking: `dep-vd0` (global claims), `dep-fv6` (HTTP identity evidence).

## Decision

Introduce optional `plan.Observation.Resources []plan.ObservedResource`, with
`(scope, kind, identity)` for an observed physical location. Presence, target
identity, and resource evidence remain separate. This is **not** an ownership
assertion, project claim, exclusivity grant, or authorization to remove/replace.
No existing `AdapterV2` methods are changed, and the executor does not consume
this field for mutations yet. Omission means **no usable physical evidence**,
not proof of disjoint resources.

The ordinary HTTP adapter emits one `host-filesystem/file-slot` resource for
an existing regular file when all of these are true:

- A raw, permitted payload URL/asset is concretely known (no archives,
  platform installers, untracked `.deb`, or ambiguous asset selectors).
- The install root and filename are explicit or derived from a supported
  scope; PATH-only checks do not suffice.
- The observed destination itself is a regular file (not a symbolic link).
- Its parent path resolves to a canonical directory. Parent-directory
  symlinks are resolved so distinct names for the same file slot converge.
- Prior observation checks have not returned `absent`, `unknown`, or `broken`;
  literal pinned raw payloads have already passed byte verification.

The identity is a canonical destination *directory entry*, not a device/inode
identity. This is intentional: copying/replacing a destination is not equivalent
to modifying an arbitrary hard-linked inode. Hardlinks, bind mounts,
case-insensitive filesystem aliases, changing mount namespaces, and concurrent
filesystem mutations still require separate consideration. Evidence is scoped
to the host-local filesystem represented by the process; it must never be used
to arbitrate across independent hosts without an explicit host identity.

## Planner integrity

`state.PlanInstallationClaim` now validates the complete existing ledger before
planning another claim, rejecting duplicate logical claims and incompatible
existing shared resources even when the proposed claim would not touch them.
Validation uses a resource index, avoiding a quadratic pairwise comparison.
This does not make claims persistent, nor does it deduce ownership from
`State.SchemaPath` or matching checksum bytes.

## Tests and limitations

- Direct raw file returns canonical slot evidence; aliases of its parent
  directory resolve to the same slot.
- Archive and platform-installer URLs never emit raw-file slot evidence.
- Symlink destination, PATH-only tool, absent file, and checksum mismatch
  do not emit usable resource evidence.
- The pure claims planner rejects an inconsistent pre-existing ledger,
  including conflicts on resources unrelated to the new proposal, and clashes
between known claims and legacy-unassigned resources.

**Still required for operational safety:** a trustworthy planned write-set for
absent targets and each adapter, a host-local claims ledger and safe migration
of legacy state, transaction locking across processes, and a re-observation
inside the same lock before any installation/removal. No current CLI
installation, upgrade, remove, or undo path is protected by this new field.

## Validation and cost (local Go 1.27.4, Linux amd64)

- `go build ./...` and `go vet ./...` passed.
- Focused tests for HTTP resource evidence and global-claims consistency passed
  under `-race`. No real package-manager mutations were attempted.
- Pure planner benchmark, `go test ./internal/state -run '^$' -bench
  BenchmarkPlanInstallationClaim -benchtime=150ms -benchmem`:

| Claims | ns/op | Bytes/op | Allocs/op |
| ---: | ---: | ---: | ---: |
| 1 | 735.7 | 1,056 | 4 |
| 10 | 6,867 | 6,632 | 26 |
| 100 | 64,974 | 59,640 | 206 |

Existing-ledger validation adds overhead compared with earlier measurements
(approximately 39 µs for 100 claims in a prior run). This is still a linear
planner and is **not** a benchmark of durable storage or multi-process
transactions. Once claims are persisted, a reusable validated resource index
will be preferable to rebuilding maps on each planned claim.
