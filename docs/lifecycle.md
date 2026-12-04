# Removal, ownership and shared state

depengine removes only what it can show it installed. This page covers what
`remove`, `forget` and `undo` do and when they refuse.

## Ownership

| Recorded as | Meaning | `remove` / `undo` / `upgrade` |
|---|---|---|
| installed | depengine installed it from a schema | Allowed, after identity checks |
| `observed_only` (`observed` in `status`) | Already present when `install` ran | Refused |
| no schema path (legacy records) | Provenance unknown | Refused, even if the target is gone |

In the human `status` table, Status describes reconciliation, while Provenance
shows `recorded`, `external`, `unknown`, or `not tracked`. A recorded schema
path does not establish exclusive ownership or authorize removal by itself.

To let depengine manage an observed tool: remove the external install yourself,
run `depengine forget <tool>`, then `depengine install`. A new `install` while
the external package remains observes it again.

A recorded schema path is not proof of exclusive ownership: shared-target and
identity checks still apply. Removing a tool leaves its prerequisites and
package sources in place; remove them with the responsible manager.

## Commands

| Command | Effect |
|---|---|
| `remove <tool>` | Uninstall and delete the record |
| `forget <tool>` | Delete the record or acknowledge an unresolved attempt after you inspected the host. Never uninstalls. |
| `undo` (deprecated) | Remove tools added since a snapshot. Applies the same ownership gate as `remove`; unowned additions are kept and the command exits non-zero. Cannot restore earlier versions. |
| `upgrade` (deprecated) | Replace outdated tracked tools from the lock |

Instead of `upgrade` and `undo`, inspect with `status`, `why` and `audit`, and
use the package manager's own upgrade and rollback. Deprecation window:
[compatibility](compatibility.md#command-deprecations).

## Blocked operations

| Block | Cause | Resolve |
|---|---|---|
| `unresolved install attempt` | An installer may have changed the host and not finished | Stop it and its children, inspect and repair the host, then `forget <tool>` |
| unresolved preparation or replacement transaction | A write-ahead log needs recovery | Stop installers, inspect the host, then run `install` with the original schema and lock. `--force` does not bypass it. |

Diagnose with `depengine audit` or `depengine why <tool>`. Message-level
fixes: [troubleshooting](troubleshooting.md).

## Shared state

State is global per user and records tools by logical name, so lock isolation
per schema does not prove that two schemas' installs can coexist. Two safeguards
apply:

- **Same state, several schemas.** Exact same-manager, same-package aliases are
  checked.
- **Separate `XDG_STATE_HOME` roots.** Each root publishes its tracked
  manager/package pairs to a per-user registry. `remove` and incompatible
  replacements refuse while another live root tracks the same pair. Mutating
  commands also refuse when the registry or a registered state file is
  unreadable.

Both are best-effort barriers. Aliases across managers, across kinds or across
configuration namespaces are not detected. Keep one state root for schemas that
share package-manager resources, and do not use `undo` or `remove --all` to
clean up one project on a shared host.

Details: [support boundaries](support-boundary.md#global-state-across-schemas-and-undo),
[state model](design/state-model.md).
