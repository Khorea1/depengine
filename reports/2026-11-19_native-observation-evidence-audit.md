# ADR-010: native-manager observation evidence checkpoint

Date: 2026-11-19. Scope: native adapter observation and its fail-closed
output-completeness rule; no claim enforcement or namespace certification.

## Evidence matrix (verified against adapter dispatch)

| Adapter path | Observation basis | Valid absence proof | Unresolved boundary |
| --- | --- | --- | --- |
| `native` / explicit `apt` on dpkg clans | Structured `dpkg-query` record plus healthy `dpkg` sentinel | Target absent with complete query and healthy sentinel | No physical file write-set or ownership proof |
| `native` / explicit RPM-family manager | Structured `rpm -q` output plus healthy `filesystem` sentinel | Recognized absence diagnostic and healthy sentinel | Does not enumerate packages' installation scripts or modified paths |
| Explicit `port` | Parsed MacPorts installed inventory | Recognized output indicates not installed | No proof of all physical installation effects |
| Explicit `winget` | Parsed `winget list --id --exact` output | No matching entry according to existing parser | Exit/partial output can be ambiguous; no global resource confinement proof |
| Other native/external manager probes | Manager-specific exit status | Existing implementation generally treats nonzero as absent | Manager failure may be conflated with package absence; **not certified** |

The protocols above can support limited *package presence* statements under
those managers. They do not prove that package resources are independent,
owned by depengine, confined to a database path, or safe to remove. A
`manager-state-root` filesystem alias is only positive object-equality evidence.

## Concrete regression fixed

The explicit-manager path (`NativeByManagerAdapter`) previously ignored
`run.Result.WaitErr` except for MacPorts. For `brew` and `winget` a truncated
stdout capture could be classified as `present` or `absent`, and the boolean
`Check` could incorrectly return true. `WaitErr` explicitly means output
capture may be incomplete even after the manager process exited.

`Observe` now returns `PresenceUnknown` without identity fields when output is
incomplete; `Check` fails closed for all explicit native managers. The tests
reproduce exit codes 0 and 1 for brew/winget/port, plus Check on completed
exit with incomplete capture. Structured dpkg/rpm probes already reject
incomplete output and use a healthy database sentinel.

## Remaining certification gates

- Distinguish operational failure from definitive absence for each
  exit-status-only manager. No general absence guarantee can be issued yet.
- Verify MacPorts/winget output parsing under malformed and localized output.
- Bind real manager-instance inventory evidence to a *trusted* namespace
  identity; do not infer a stable manager root from a method name or config.
- Represent package files, scripts, triggers, hooks and cross-provider effects
  before asserting `bounded` or `disjoint`.
- Retain host-transaction revalidation before any enforcement; no state v5,
  `AdapterV2`, or CLI admission change in this checkpoint.

## Validation

Hermetic regression was observed failing before the change for brew and winget
and passing after the change. All tests use `run.FakeRunner`; no package
manager commands were executed on the host.
