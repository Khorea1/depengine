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

## Follow-up curation: 12 additional recipes (2026-11-22)

A second review compared the remaining 23 manifest identities against the
public library, the manifest's exact method tables, publisher instructions and
public registries. **Twelve** safe declarative subsets were added; **eleven**
remain private to the operator manifest. No method requiring unpinned release
artifacts, an installer script, an arbitrary build command or host-specific
configuration was imported. New recipe names are selectable only by explicit
project declaration and catalog opt-in.

| Added | Curated method(s) | Supporting primary evidence and trade-offs |
|---|---|---|
| `kitty` | native on Linux | [Upstream binary guide](https://sw.kovidgoyal.net/kitty/binary/); excludes macOS cask/DMG and shell installer, since these are not supported by the portable official recipe policy. |
| `lsd` | native, Cargo | [Publisher installation table](https://github.com/lsd-rs/lsd#installation); Gentoo and WinGet names are explicit. |
| `nodejs` | native Linux, Homebrew macOS | [Arch package](https://wiki.archlinux.org/title/Node.js) and [Homebrew formula](https://formulae.brew.sh/formula/node); avoids asserting a Windows installer identity. |
| `sqlite3` | native Arch/Debian, Homebrew macOS | [SQLite download page](https://www.sqlite.org/download.html) and [installation table](https://github.com/exercism/sqlite/blob/main/docs/INSTALLATION.md); `sqlite` for Arch/Homebrew, `sqlite3` for Debian. |
| `taskwarrior` | native | [Publisher's distribution table](https://taskwarrior.org/download/) distinguishes `task` from `taskwarrior` by manager. No source build. |
| `matugen` | Arch native, Cargo registry | [Maintainer's registry entry](https://crates.io/crates/matugen) and [Arch extra](https://archlinux.org/packages/extra/x86_64/matugen/). Replaces the manifest's moving Cargo Git candidate. |
| `buku` | pipx, uv | [Publisher's PyPI installation](https://github.com/jarun/buku#installation); isolated Python methods only. |
| `gomi` | AUR, Homebrew | [Publisher installation section](https://github.com/babarot/gomi#installation); uses AUR `gomi`, not the older `gomi-bin` binary feed; never sets an `rm` alias. |
| `bun-runtime` | npm, pnpm | [Bun installation guide](https://bun.com/docs/installation) names the npm package `bun`; existing Node-based package tooling is a prerequisite. No bootstrap installer. |
| `codex-acp` | scoped npm | [Published scoped package](https://www.npmjs.com/package/@agentclientprotocol/codex-acp) documents `npm install -g`; uses the actual publisher package rather than the manifest's npm alias. |
| `br` | publisher Homebrew tap | [Beads Rust installation](https://github.com/Dicklesworthstone/beads_rust#installation); `brew install dicklesworthstone/tap/br`. Cargo requires a pinned nightly; rolling prebuilt assets lack literal pinned checksums here. |
| `omp` | `oh-my-pi-bin` AUR, publisher Homebrew tap | [AUR package](https://aur.archlinux.org/packages/oh-my-pi-bin), [publisher's tap](https://github.com/can1357/homebrew-tap); no remote shell scripts or mutable assets. |

**Still not promoted (11 identities):**

| Candidate(s) | Reason / next evidence required |
|---|---|
| `hypr` | Manifest aliases `hypr` to Hyprland, but [Hypr](https://github.com/hyprwm/Hypr) is also a distinct Xorg window manager; must resolve the portable tool identity instead of silently changing what `hypr` means. |
| `memy` | Manifest installs a moving Cargo Git source; review crates.io publication or pin a reviewed source revision before shipping. |
| `arc`, `dms`, `glide-bin` | AUR-specific package or environment identity needs independent project/publisher review; catalog must not assume the operator's Arch environment. |
| `rdrview`, `zpaq` | AUR-only, comparatively old or niche distributions; verify current upstream maintenance and compatibility first. |
| `audio-share` | PipeWire/glibc runtime boundary and custom unit setup; rolling GitHub assets use `sha256:auto`, so require pinned, verified hashes to widen beyond a host-specific AUR recipe. |
| `ctpv` | AUR fork and manual privileged build have different ownership; avoid promoting a source install whose custom `sudo make install` cannot satisfy catalog safety policy. |
| `paru-helper`, `yay-helper` | AUR helper bootstrap/ownership cycles: do not assume the AUR adapter can bootstrap its own installer. |

### Verification boundary

For all 12 additions, `catalog audit` and `import --dry-run --json` validate
syntax, static safety policy, candidate labels and recipe digests. The
repository's recipe-library tests also check public/built-in parity and forbid
executable fields or moving artifact checksums. The evidence above confirms
publisher-declared methods, **not** installation tests on those hosts.

The source dotfiles manifest remains unchanged. This report supersedes the
"not promoted in this pass" table for the second review; that earlier table
remains an accurate record of the first (five-recipe) adoption.
