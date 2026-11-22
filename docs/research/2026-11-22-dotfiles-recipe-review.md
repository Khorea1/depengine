# Dotfiles manifest → public recipes (2026-11-22)

## Source and scope

Source: the user-provided 2026-11-22 dotfiles snapshot,
`project/Configs/depengine/manifest.toml` (the project intent remains in
`project/depends.toml`). This is a **one-time candidate review**, not a new
canonical upstream or an automatic synchronization mechanism. No private
settings, user paths, secrets, systemd units, or dotfiles hooks were copied.

The source manifest has **38** package identities. Of these, **10** already have
public recipes (`bat`, `delta`, `fd`, `fzf`, `golang`, `just`, `nvim`, `starship`,
`zellij`, `zoxide`); the current official recipes take precedence. The remaining
**28** were screened for standalone declarative, reusable recipes: **5** were
added, and **23** remain unpromoted.

## Imported (declarative-only)

| Recipe | Methods retained | Evidence and limitations |
|---|---|---|
| `lf` | native, Go | The upstream `gokcehan/lf` README documents `go install github.com/gokcehan/lf`; drop checksum-less rolling GitHub artifacts and the `lf-git` AUR build. |
| `usql` | `usql-bin` AUR, Go | The upstream `xo/usql` README documents both; Go method may require appropriate driver support when used. |
| `organize` | pipx, uv | PyPI `organize-tool` documents `uv tool install`; omit direct `pip` global installation. |
| `tldr` | native, Cargo | Tool identity is the `tldr` CLI backed by the `tealdeer` package. Upstream Tealdeer install guide documents Cargo and package managers. |
| `wt` | Homebrew/WinGet native, `worktrunk-bin` AUR, Cargo | Upstream Worktrunk install docs support Homebrew, WinGet and Cargo. Drop mutable GitHub downloads, and **do not** copy the `post_install` shell-integration command: `wt config shell install` is an explicit operator step. |

Upstream sources inspected for method availability (2026-11-22):

- https://github.com/gokcehan/lf
- https://github.com/xo/usql
- https://pypi.org/project/organize-tool/
- https://docs.tealdeer.org/stable/installing.html
- https://worktrunk.dev/

These links are **publisher documentation evidence, not recorded installation
success**. Catalog audit/import verifies only the syntax, structure, declared
methods and safety policy. It does not prove a package exists in every manager,
that the current version installs, or that a platform has been exercised.

## Not promoted in this pass

| Reason | Names | Follow-up |
|---|---|---|
| Native aliases / simple installer identity not yet reviewed across providers | `hypr`, `kitty`, `lsd`, `nodejs`, `sqlite3`, `taskwarrior` | Verify manager-specific package names and scope; avoid adding redundant or guessed coverage. |
| Source-dependent Cargo candidates need independent provenance review | `matugen`, `memy` | Check publication/versioning before promoting. |
| AUR-only or strongly host/environment-specific | `arc`, `buku`, `dms`, `glide-bin`, `gomi`, `rdrview`, `zpaq` | Require broader relevance and independent upstream verification; retain in operator manifest for now. |
| Mutable artifact downloads, build hooks or privileged source installation | `audio-share`, `br`, `ctpv`, `omp` | Require literal verified checksums for shipped downloads, and no arbitrary build or `sudo` hooks in a catalog recipe. Safe sub-methods can be reviewed separately. |
| Runtime bootstrap or npm alias semantics not independently audited | `bun-runtime`, `codex-acp` | Check official package identity, install semantics and reproducibility. |
| AUR helper bootstrap cycle / ownership | `paru-helper`, `yay-helper` | Resolve bootstrap and installer ownership before making public recipes. |

The overlapping 10 recipes must be diffed method-by-method before any later
expansion; **never** replace a pinned artifact with the source manifest's
`sha256:auto` or unchecked GitHub candidate. The original dotfiles manifest is
not modified and retains all local installation methods.

## Validation expected for the import

From the repository root:

```sh
go test ./internal/app -run 'TestRepositoryRecipeLibraryImportAndBuiltinPolicy|TestRepositoryRecipeLibraryCoversMethodFamilies|TestCatalogAuditOfficialRecipes' -count=1
go run . catalog audit --catalog "$(pwd)/recipes" --json
for name in lf organize tldr usql wt; do
  go run . import "recipes/$name.toml" --dry-run --json
done
```

The review is complete only for declarative import and static catalog audit.
No host package installation or remote artifact download is part of this pass.
