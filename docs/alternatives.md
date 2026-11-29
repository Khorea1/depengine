# Alternatives and positioning

depengine solves one problem: installing a project's tools on whatever machine
clones it. Neighboring tools solve overlapping but distinct problems. This page
compares behavioral scope, not feature checklists, so you can choose one tool or
combine them.

## The depengine model

- A committed `schema.toml` declares tools per project; an optional personal
  manifest adds operator-local packages.
- For each tool, depengine selects among declared and inferred methods: native
  package managers, language package managers, GitHub release assets, direct
  downloads, Git builds, containers, and more. Candidates run in priority order
  with per-tool fallback, and depengine installs through the first method the
  current machine supports. `when` conditions and OS detection drive the
  choice.
- Lifecycle fields (`pre_install`, `post_install`, `build`) run per install
  transition; arbitrary-code execution stays behind the CLI's explicit
  authorization gate (see [security](security.md)).
- `depengine.lock` pins the mutable references the lock model supports
  (release tags, resolved checksums) for `--frozen-lockfile` installs. The
  exact coverage is defined by the
  [support boundary](support-boundary.md).
- Install state is recorded, so `status`, `check`, `upgrade`, `remove`, and
  `undo` operate on what depengine actually did.

depengine installs and records. It does not activate environments or switch
tool versions in the shell, and it does not build its own package universe.

## Comparison

| Tool | Declares | Installs via | What it pins | Primary scope |
|---|---|---|---|---|
| depengine | tools per project (`schema.toml`) | whatever the host supports, with per-tool fallback across native managers, ecosystems, and artifacts | supported mutable references in `depengine.lock` | the same project tool set across distros and OSes |
| [metapac](https://github.com/ripytide/metapac) | package groups in TOML, with per-host enabled backends | the host's enabled backends, one set per host | nothing; managers install current versions | declarative sync and clean across managers on one machine |
| [Meta Package Manager / mpm](https://mpm.run/) | optional snapshots of the installed set; no per-project declaration | the managers it detects | nothing for individual installs; snapshots record observed state | inventory, install, remove, and upgrade across managers |
| [mise](https://mise.jdx.dev) | tool versions per project (TOML) | its own backends: asdf plugins, registry-backed binaries, language package managers | exact tool versions, activated per project via env or shims | version management and activation of runtimes/CLIs |
| [aqua](https://aquaproj.dev) | CLI tools and versions (YAML registry) | downloads declared binaries from registries (GitHub releases, OCI, HTTP) with checksum and optional signature verification | exact binary versions plus checksums | declarative installation of binary tools from one registry |
| [Nix](https://nixos.org/manual/nix/stable/) | package expressions and environments | its own package set and content-addressed store, built from derivations | store paths, with full closure reproducibility | a self-contained package universe and environment model |
| [Brewfile](https://docs.brew.sh/Bundle) | formulae, casks, and taps (manifest) | Homebrew only, via `brew bundle` | none; Homebrew installs current versions | declarative Homebrew installs on macOS and Linux |

## Safety under partial failure

The table above compares scope. The behavioral difference that survives the
comparison is what each tool does when an install does not end cleanly, or when
the package was already on the machine.

- **Unknown is not absent.** An install that fails after a manager started
  mutating is recorded as an unknown outcome, not as "not installed". A retry
  is refused until the host state is inspected, so a half-configured package is
  not reported as success.
- **Ownership comes from a record, not from a binary name.** `status`, `check`,
  `upgrade`, and `remove` act on the method, package, and identity depengine
  recorded, not on whatever executable happens to be on `PATH`.
- **Removal refuses ambiguity.** A target that another project tracks, or whose
  recorded identity no longer matches the host, is not removed. Cross-project
  conflicts are arbitrated by the physical package database: `aur` and
  `native` both write pacman's, `deb` writes dpkg's, and each native alias maps
  to its manager's database.
- **A failed install is not silently rolled back by trying another manager.**
  Fallback happens only when the previous outcome is known safe to retry.

One real-host comparison exists so far. On a Debian image, a package whose
`postinst` exits 42 leaves dpkg at `iF install ok half-configured`. depengine
records the unknown outcome, refuses the retry, and names the repair commands.
metapac 0.10.3's next `sync` reported that there was nothing to install, and
its `clean` removed base-image packages it had never installed; plain `apt`
repeats the failing configuration. See
[research 042](research/2026-11-27-gatec-apt-partial-042.md) and
[research 035](research/2026-11-26-partial-failure-comparison-035.md).

That is one fixture on one backend, not a benchmark. depengine has also been
observed installing two copies when two logical tools select different kinds
for the same package name ([research 033](research/2026-11-23-alternative-lifecycle-033.md)).
Its maintenance cost is currently unfavorable: 12.4x the production lines and
about 2,170x the test lines of metapac 0.10.3, with the state, lock, and
recovery layer accounting for the difference
([research 045](research/2026-11-27-gate-d-maintenance-045.md)). This page
explains a trade, not a claim of superiority.

## Where they compose

The overlap is smaller than the shared vocabulary suggests. metapac and mpm are
direct alternatives, not layers to combine: running two tools that install into
the same managers would duplicate ownership records. The composition paths
below are for tools with a different scope.

depengine can run `asdf` through either the `asdf` or the `mise` binary when
present. For an explicit `asdf.backend = "aqua"`, mise reads the Aqua registry,
chooses supported release artifacts and applies its configured verification
policy. `depengine catalog new --from aqua:owner/repo` scaffolds this declaration
without duplicating Aqua's metadata format; `catalog check-updates` queries
versions through mise. depengine still owns candidate selection and tracked
state, not shell activation: `mise install` does not run `mise use -g`.

This composition is not a substitute for an immutable Aqua registry/asset lock
inside depengine: only recipe content is pinned by the catalog digest. Keep
artifact trust and registry selection in the operator's mise configuration,
and use mise's own activation mechanism to run the installed tools.

Homebrew is a native method. `brew` goes through depengine's package-manager
registry with the same fallback and state model as any other native manager; it
is not a separate bundle path.

Nix and depengine make different reproducibility trades. Nix guarantees
closure reproducibility by owning the whole package graph. depengine guarantees
declaration portability by driving each host's existing managers and pinning
only what the lock model supports.

## Choosing

| If you need | Use |
|---|---|
| Version activation and switching for runtimes per project | mise or asdf; depengine can drive either as a method |
| One pinned set of CLI binaries from a curated registry | aqua |
| Whole-system or whole-environment reproducibility, and you accept a package language | Nix |
| A declarative Homebrew machine setup | Brewfile |
| A small declarative multi-manager sync that assumes the managers succeed | metapac |
| Inventory and operate packages that are already installed across managers | mpm |
| One project declaration that installs through each machine's package managers, with fallbacks, hooks, and recorded state | depengine |

Adapter coverage and guarantees are deliberately bounded. Read the
[support boundary](support-boundary.md) before relying on a specific method.
