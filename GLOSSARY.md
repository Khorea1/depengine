# Dependency installation

depengine describes the tools a project needs, the eligible ways to install them, and the evidence needed to manage their installed state safely across hosts.

## Declarations

**Tool**:
A named project requirement that may be satisfied by an installed package or artifact, or by a group of other tools without its own installation.
_Avoid_: Package, when referring to the project requirement rather than a manager's package.

**Project schema**:
The project's declared tools and installation intent. Its explicit choices take precedence over personal and catalog definitions.
_Avoid_: Personal manifest.

**Personal manifest**:
An operator's installation recipes and defaults that can supplement a project schema without overriding its explicit choices.
_Avoid_: Project schema.

**Catalog**:
An ordered collection of reusable recipes looked up by exact tool name. Operator-selected roots take precedence over an optional read-only embedded fallback.
_Avoid_: Project schema; package registry.

**Layer**:
One of the ordered sources of declarations merged before identity is computed: catalog, personal manifest, or project schema.
_Avoid_: Catalog, when referring to all merged sources.

**Recipe**:
A reusable declaration of installation options for one named tool, supplied by the catalog when that tool is needed.
_Avoid_: Tool, when referring to the reusable declaration rather than the requirement.

**Tool dependency**:
Another named tool required before a tool can be satisfied; some dependencies apply only to a particular installation candidate.

**Dependency-only tool**:
A tool that is available as a prerequisite but is excluded from the normal set of installation roots unless explicitly selected.
_Avoid_: Virtual tool.

**Virtual tool**:
A named group of tool dependencies with no installation method of its own; satisfying it means satisfying its dependencies.
_Avoid_: Dependency-only tool.

**Profile**:
A tag that groups declared tools for selective operations without changing their identity or placement.
_Avoid_: Installation scope.

## Planning and selection

**Declared intent**:
The normalized installation request produced from merged declarations, before host-specific candidate resolution.
_Avoid_: Resolved install plan.

**Method**:
A kind of installation mechanism, such as a native package manager, an ecosystem manager, or an artifact download.
_Avoid_: Method candidate, when referring only to the mechanism's kind.

**Method candidate**:
One configured alternative for satisfying a tool, with its own identity and eligibility conditions. Candidates are considered in a defined order and may fall back to another eligible alternative.
_Avoid_: Method, when the distinction between alternatives matters.

**Candidate sequence**:
The count, order, kind, and label of a tool's declared method candidates. It is fixed by declarations and must not depend on host facts.
_Avoid_: Candidate list, when the identity-bearing order matters.

**Package source**:
A repository, tap, or bucket made available to a package manager for a candidate; it is distinct from the downloadable artifact itself.
_Avoid_: Artifact URL.

**Installation scope**:
The ownership and placement namespace of an installation, commonly the current user or the system. It does not select which tools participate.
_Avoid_: Profile.

**Install closure**:
The selected tools plus the transitive tool dependencies that apply under the current selection and host facts.
_Avoid_: Dependency graph, when referring only to the tools an operation must account for.

## Identity and lock

**Requested identity**:
The selector a declaration asks for: exact version, constraint, latest, channel, Git ref, container tag, or digest.
_Avoid_: Resolved identity.

**Resolved identity**:
The concrete package, version, revision, digest, source, scope, environment, or platform chosen to satisfy a requested identity.
_Avoid_: Requested identity.

**Plan intent**:
The adapter-neutral installation intent for one candidate before host-specific resolution. Adapters may enrich it with concrete identity but may not rewrite its stable request.
_Avoid_: Resolved install plan.

**Resolved install plan**:
The concrete target an adapter resolves from a candidate's plan intent, including the identity, artifacts, sources, placement, hooks, and capabilities that execution must honor.
_Avoid_: Declared intent; resolved identity, when referring to the whole plan.

**Lockfile**:
depengine's persisted record of locked identities and requested method/source intent. Lock v2 is the operational resolved-identity authority; lock v1 is compatibility-only.
_Avoid_: State file, when referring to reproducibility data rather than installed state.

**Locked identity**:
An immutable resolved identity retained for reproducible operations where the installation method provides enough evidence to pin it.
_Avoid_: Requested identity.

**Recipe digest**:
A canonical hash of a catalog recipe's content, independent of host placeholders, used to pin the recipe itself rather than only its resolved plan.
_Avoid_: Locked identity, when referring to the recipe rather than the installed target.

## Lifecycle and verification

**Lifecycle hook**:
A declared pre-install or post-install command associated with a tool or candidate's selected installation transition. A successful hook is not evidence that desired state is satisfied.
_Avoid_: Build command, when referring to an install lifecycle hook.

**Preparation**:
Mutating work that makes a candidate usable, such as adding a package source or installing a prerequisite; distinct from read-only probing.
_Avoid_: Resolution, when referring to host mutation rather than candidate selection.

**Preparation journal**:
A durable record of preparation phases and the exact plan they belong to, used to resume, commit, or roll back work after interruption.
_Avoid_: Install log.

**Observation**:
Read-only evidence of whether an installation target exists and which aspects of its identity can be established authoritatively.
_Avoid_: Recorded state.

**Verification state**:
The outcome of comparing a resolved target with an observation: satisfied, absent, drifted, unknown, or broken. Unknown means insufficient evidence; broken means invalid observation or verification, not proven absence.

**Drift**:
A proven mismatch between the desired resolved identity and an installed target's known identity, rather than mere uncertainty about the target.
_Avoid_: Unknown state.

**Resource ownership**:
Recorded authority to manage a tracked installation within the supported lifecycle, including resources shared by logical tools. It is not yet a verified cross-schema physical-resource claim; observed presence or prospective effects alone cannot authorize destructive operations.
_Avoid_: Installed presence; prospective effect.
