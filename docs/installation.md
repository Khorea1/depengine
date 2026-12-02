# Installing depengine

## Requirements

| Need | For |
|---|---|
| Linux, macOS or Windows | Running depengine. The binary has no runtime dependency on Go, Python, Node or a POSIX shell. |
| Go 1.27.1+ and Git | Building from source, the bootstrap script, `depengine self update`, and `git` install methods. |
| Network access | Release downloads and package managers. |

Each install method also needs its own package manager or tool. Platform
coverage is in the [platform matrix](platform-matrix.md).

## Install

| Path | When |
|---|---|
| [GitHub Releases](https://github.com/Khorea1/depengine/releases) | Default. Download the archive for your platform, verify it, put `depengine` on `PATH`. |
| Bootstrap script (Linux, macOS) | You have Git and Go but no depengine binary. |
| `go build -o depengine .` in a checkout | Development. |

Releases also publish native packages, `depengine_<version>_checksums.txt` and
cosign signatures. Check the archive before extracting:

```sh
sha256sum --check --ignore-missing depengine_<version>_checksums.txt   # macOS: shasum -a 256 --check
```

Signature and provenance verification: [security](security.md#release-artifacts).

### Bootstrap script

```sh
curl -fsSLo ./install-source.sh \
  https://raw.githubusercontent.com/Khorea1/depengine/master/scripts/install-source.sh
sh ./install-source.sh --bin-dir "$HOME/.local/bin"
```

Options: `--ref <branch|tag|commit>`, `--source <git-url>`, `--bin-dir <absolute path>`.

The script builds in a temporary checkout, runs the result, and swaps it in
with an atomic rename; a failed clone or build leaves the current executable
untouched. Read the script before running it, and run it as your own user.

`go install ...@vX.Y.Z` does not work: the module uses `replace` directives,
which the Go tool rejects for versioned installs.

## Update

```sh
depengine self update          # rebuild from upstream, swap atomically
depengine self update --check  # exit 1 when the running revision is behind
```

`self update` builds from the recipe embedded in the binary
([public copy](../recipes/depengine.toml.example)). It resolves the revision,
builds, checks that the new binary answers `version`, then replaces the running
executable. On failure the old executable stays in place.

| Flag | Effect |
|---|---|
| `--ref` | Branch, tag or commit |
| `--repo` | Build from a fork |
| `--bin-dir` | Destination directory |
| `--recipe <path>` | Another single-tool Git recipe |

On Windows, replace the executable manually from a release archive. To make a project track the binary, copy the recipe into its
`schema.toml` as `[tools.depengine]`, then run `depengine update` to pin it.
Trust implications: [security](security.md#self-update).

## Shell completion

`depengine completion <bash|zsh|fish|powershell>` prints the script.

```sh
depengine completion bash > ~/.local/share/bash-completion/completions/depengine
depengine completion zsh > "${fpath[1]}/_depengine"
depengine completion fish > ~/.config/fish/completions/depengine.fish
depengine completion powershell | Out-String | Invoke-Expression
```

Open a new shell afterwards.

## Editor support

[`schema/depengine.schema.json`](../schema/depengine.schema.json) gives
completion and validation for `schema.toml`. For Taplo in VS Code:

```json
{
  "taplo.schema.enabled": true,
  "taplo.schema.url": "https://raw.githubusercontent.com/Khorea1/depengine/master/schema/depengine.schema.json"
}
```
