# Decision 051 — converge on policy-driven dependency installation

Date: 2026-11-30. Status: **decided**. This decision revises and complements
[014](2026-11-22-product-direction-014.md) and
[050](2026-11-29-product-scope-050.md). It sets the direction; it does not
claim that existing behavior, migrations, or platform support already meet it.

## Product and boundary

Continue depengine as an independent, progressively smaller **policy-driven
declarative dependency installer**. Do not rewrite it or migrate wholesale to
mise, PK, or metapac. The primary audience is maintainers of dotfiles across
heterogeneous environments; project provisioning and scripts with external
dependencies are secondary. Fleet management and a complete version manager
are not target uses.

Depengine manages intent; backends manage installation. Preserve the TOML
schema and personal manifest, logical tool identities, groups and profiles,
`requires`, `when`, native package overrides, user preferences and
restrictions, safe fallback, environment detection, dry-run and explanation.
Keep `Parse → Graph → Execute`: schema describes needs; manifest provides
installation knowledge; policy filters and orders candidates; the graph orders
dependencies; planning explains choices; execution delegates and verifies;
local state records evidence, not universal package ownership. Version
constraints must apply to every applicable candidate; a backend unable to
satisfy one must be rejected. Delegate version resolution to backends rather
than building new ecosystem resolvers.

A satisfied observation completes a candidate; an absent target may be
installed. Unknown or conflicting observations stop execution. After an
installation failure, fallback is allowed only when the absence of effects is
proven; uncertain effects stop execution. Do not infer ownership from presence.

## Backend and scope decisions

- Mise is the strategic preferred delegate for portable tools and runtimes
  when user policy permits; it is optional, not a replacement for native
  preference. Prefer native managers for system libraries and desktop
  integration, mise/Aqua for suitable portable binaries, specialist backends
  where appropriate, and exceptional recipes where no conventional
  distribution suffices. Do not implement another activation, shim, runtime,
  Aqua registry, or artifact-management system. PK and metapac remain
  references, not integrated backends.
- Preserve shareable multimethod recipes and the schema/manifest distinction;
  freeze expansion of the project catalog and adapters. Recipes should express
  acquisition policy rather than duplicate upstream distribution metadata.
  Review individual substitutions against coverage, integrity, activation,
  lifecycle, and actual use before changing them. The three direct-distribution
  exceptions in 050 remain until a replacement is demonstrated; a single host
  does not establish cross-platform parity.
- Install ensures availability. Removal is explicitly requested and requires
  evidence of ownership and safety; refuse uncertain cases and direct the user
  to the responsible manager. Unlinking a configuration does not request
  software removal. No universal garbage collector or global project-claim
  resolution. Cancel the ADR-010 global claim-ledger expansion without removing
  existing safety barriers by implication.
- Simplify state only after demonstrating the remaining guarantees. Deprecate
  universal upgrade and undo; do not remove them abruptly. Retire the v1 lock
  reader after an announced compatibility window and migration. Keep v2
  optional and freeze its scope; `update` remains its writer. Unlocked ordinary
  install must not require a complete project lock. Deprecate offline bundles
  and the project's own SBOM facilities through compatible transitions. Reduce
  direct downloads and complex artifact handling where verified delegation
  makes them redundant.

The intended small CLI centers on `install`, `validate`, `why`, and `status`,
with restricted `remove`, diagnostic `audit` and `forget`, and optional lock
`update`. Avoid cosmetic schema or command renames; semantic reduction comes
first. Existing behavior and published contracts remain in force until an
explicitly documented migration changes them.

## Convergence sequence

1. **Dotfiles:** retain Tuckr, Just, `depends.toml` and depengine. Make setup
   prepare and validate without generating a universal lock; remove automatic
   software uninstallation from unlink hooks while preserving group-specific
   service/configuration cleanup; consolidate repeated install hooks; update
   bootstrap and dependency-update workflows and distinguish observed from
   recorded state. Validate real groups in disposable environments.
2. **Distribution:** qualify real mise/Aqua on priority platforms; review the
   three exceptions in 050 and HTTP/GitHub dotfile recipes individually;
   preserve native alternatives and remove only demonstrably redundant code.
   Mise is installed on the maintainer's machine, but this fact is not evidence
   of a successful integration or platform parity.
3. **Lifecycle:** formalize restricted removal, deprecate universal upgrade and
   undo, and simplify state while preserving fences against uncertain effects.
4. **Infrastructure:** retire the v1 reader after its compatibility window,
   freeze v2, deprecate offline bundles and SBOM, consolidate redundant
   execution paths, and update the public contracts and architecture.
5. **Stabilization:** exercise real dotfile workflows, establish the evidence
   behind the support matrix, record maintenance effort, and release the
   converged product. This is technical validation, not a new existential
   review or an automatic archive decision.

Prioritize Arch Linux, Debian/Mint, Termux and Windows; WSL follows its Linux
environment. macOS and other Linux distributions are secondary; BSD and
specialized environments are community-supported priorities. This is an
investment and validation order, not proof that all targets are validated or
permission to withdraw existing support abruptly.

## Guardrails and evidence

A new feature must address a concrete need; a new adapter must demonstrate the
existing ones are insufficient; new persistent state must be indispensable to a
core guarantee; a new resolver must justify why delegation is impossible; a
new abstraction must reduce total complexity; and any new platform or guarantee
needs proportional validation. Competitor features alone do not justify scope.
The four-hour weekly maintenance budget is the owner's reference ceiling; use
actual effort and defects, not a line-count target, to assess sustainability.

The prior decisions contain historical experiments and their limitations. The
comparisons with upstream managers do not prove general superiority or
interchangeability. In particular, verify each proposed mise/Aqua replacement
and its trust and platform boundaries before relying on it. No new tests or
production behavior changes are implied by this decision.
