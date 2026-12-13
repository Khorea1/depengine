-- manifest.lua — conhecimento de instalação dos dotfiles (modelo alvo)
--
-- O depends.lua é dono da intenção; este arquivo contribui candidatos.
-- Receita para ferramenta fora do depends.lua é ignorada
-- (allow_new_tools = false, o padrão): usql-bin/gomi-bin só entram se a
-- identidade for trocada no depends.lua.
--
-- checksum.sidecar()/index() verificam contra o arquivo publicado pelo
-- upstream, mas continuam TOFU: validate --strict reporta W_AUTO_CHECKSUM
-- por desenho; pinar exigiria atualizar hashes a cada release.

local arch = when.arch
local linux = when.linux
local darwin = when.darwin
local windows = when.windows
local unix = when.unix

-- Candidato GitHub release rotulado; o resto são opções nomeadas do kind.
local function gh(label, repo, asset, opts)
  opts = opts or {}
  opts.label = label
  return github(repo, asset, opts)
end

local sidecar = checksum.sidecar()

local legacy = "7a94a5ecc65b4e2a80795853ac344f4ee735d359"
local modern = "d4be2ca202b70f739aa28643b718b330a27c1530"
local function nsxiv_build(label, rev, condition, pkgconfig, image)
  local requires = { "nsxiv-build-common", "nsxiv-build-" .. pkgconfig }
  if image then requires[#requires + 1] = "nsxiv-build-image" end
  return git("https://github.com/nsxiv/nsxiv.git", {
    label = label, rev = rev, when = condition, requires = requires,
    build = { step { "make", "CC=gcc" } },
    artifact = "nsxiv", extract_to = "~/.local/bin", binary = "nsxiv",
  })
end

local function go_archive(os, cpu, arch, label)
  local win = os == "windows"
  local exe = win and ".exe" or ""
  return http("https://go.dev/dl/go1.27.4." .. os .. "-" .. arch .. (win and ".zip" or ".tar.gz"), {
    label = label, scope = "user", strip_components = 1,
    entrypoints = { go = "bin/go" .. exe, gofmt = "bin/gofmt" .. exe },
    when = when[os] * when.cpu[cpu],
  })
end

return manifest {
  allow_new_tools = false,

  -- Nomes nativos que diferem da identidade. native em extend cria/altera o
  -- candidato nativo; gerenciadores não citados usam o nome declarado no
  -- depends.lua (ou o da ferramenta). nvim/golang têm receita completa abaixo.
  recipe("hypr", { mode = "extend", native({ pacman = "hyprland" }) }),
  recipe("fd", { mode = "extend", native({ apt = "fd-find" }), cargo("fd-find") }),
  recipe("taskwarrior", { mode = "extend", native({ pacman = "task" }) }),
  recipe("dms", { mode = "extend", native({ pacman = "dms-shell" }), aur("dms-shell-git") }),
  recipe("tldr", { mode = "extend", native({ pacman = "tealdeer", apt = "tealdeer", brew = "tealdeer" }), cargo("tealdeer") }),
  recipe("sqlite3", { mode = "extend", native({ pacman = "sqlite", brew = "sqlite" }) }), -- CLI no pacote sqlite
  recipe("python3", { mode = "extend", native({ pacman = "python" }) }),
  recipe("nodejs", { mode = "extend", native({ brew = "node" }) }),
  recipe("nsxiv-build-imlib2", { mode = "extend", native({ apt = "libimlib2-dev" }) }),
  recipe("nsxiv-build-x11", { mode = "extend", native({ apt = "libx11-dev" }) }),
  recipe("nsxiv-build-xft", { mode = "extend", native({ apt = "libxft-dev" }) }),
  recipe("nsxiv-build-exif", { mode = "extend", native({ apt = "libexif-dev" }) }),
  recipe("nsxiv-build-gif", { mode = "extend", native({ apt = "libgif-dev" }) }),
  recipe("nsxiv-build-webp", { mode = "extend", native({ apt = "libwebp-dev" }) }),

  -- usql: AUR publica fonte (usql) e binário (usql-bin); depends declara
  -- usql. Nunca abre conexões ao pré-visualizar arquivos.
  recipe("usql", {
    aur("usql"),
    go("github.com/xo/usql"),
    asdf("xo/usql", { backend = "aqua" }),
  }),
  recipe("usql-bin", { aur("usql-bin") }),

  -- Aqua via mise: instalar não ativa versão nem põe binário no PATH.
  recipe("jq", { mode = "extend", asdf("jqlang/jq", { backend = "aqua" }) }),
  -- Bundle python: mesmo pacote via pipx/uv/pip, sem candidato nativo.
  recipe("organize", { python("organize-tool") }),
  recipe("bat", { mode = "extend", cargo("bat") }),
  recipe("lsd", { mode = "extend", cargo("lsd") }),
  recipe("zoxide", { mode = "extend", cargo("zoxide") }),
  recipe("starship", { mode = "extend", cargo("starship") }),
  recipe("just", { mode = "extend", cargo("just") }),

  -- Receita fechada não sintetiza fallback nativo escondido.
  recipe("matugen", { cargo_git("https://github.com/InioX/matugen") }),
  recipe("memy", { cargo_git("https://github.com/andrewferrier/memy") }),

  recipe("bun-runtime", { npm("bun"), pnpm("bun") }),
  recipe("codex-acp", { npm("@agentclientprotocol/codex-acp") }),

  -- Arch/AUR. gomi: fonte (gomi) vs binário (gomi-bin), como usql.
  recipe("gomi", {
    aur("gomi"),
    asdf("babarot/gomi", { backend = "aqua" }),
  }),
  recipe("gomi-bin", { aur("gomi-bin") }),
  recipe("buku", { aur("buku"), python() }), -- pacote python = nome da ferramenta
  recipe("rdrview", { aur("rdrview") }),
  recipe("glide-bin", { aur("glide-browser-bin") }),
  recipe("zpaq", { aur("zpaq") }),
  recipe("arc", { aur("arc") }),

  -- audio-share: comando as-cmd. AUR tem binário (escolhido) e fonte,
  -- mutuamente exclusivos; um candidato aur por ferramenta, fonte fica fora.
  -- GitHub só publica x86_64 glibc com sidecar; scope system instala em
  -- /usr/local/bin (a unit systemd invoca as-cmd pelo PATH). Runtime exige
  -- PipeWire; o pacote AUR já declara essa dependência.
  recipe("audio-share", {
    aur("audio-share-bin", { when = arch }),
    gh("linux", "mkckr0/audio-share", "audio-share-server-cmd-linux.tar.gz", {
      checksum = sidecar,
      scope = "system",
      entrypoints = { ["as-cmd"] = "audio-share-server-cmd/bin/as-cmd" },
      when = (linux * when.cpu.x86_64 * when.libc.glibc),
    }),
  }),

  -- ctpv: fork mantido no AUR; fora do Arch, build do fonte (código
  -- arbitrário, gated). PREFIX=/usr/local do Makefile; remoção mira só os
  -- caminhos possuídos, nunca um diretório compartilhado amplo.
  recipe("ctpv", {
    aur("ctpv-fork", { when = arch }),
    git("https://github.com/NikitaIvanovV/ctpv", {
      when = unix,
      build = {
        step { "make" },
        step({ "make", "install" }, { privilege = "sudo" }),
      },
      owns = {
        "/usr/local/bin/ctpv",
        "/usr/local/bin/ctpvquit",
        "/usr/local/bin/ctpvclear",
        "/usr/local/share/man/man1/ctpv.1",
      },
    }),
  }),

  -- omp: binários crus + SHA256SUMS.txt agregado (sem sidecar por asset),
  -- por isso checksum.index com URL estável de latest. Instaladores
  -- curl|bash não são expressíveis: depengine nunca executa script
  -- instalador. Runtime exige Bun; bundle node é o fallback npm/pnpm/bun.
  recipe("omp", {
    node { package = "@oh-my-pi/pi-coding-agent", bin = "omp" },
    aur("oh-my-pi-bin", { when = arch }),
    native({ brew = "omp" }, {
      sources = { source.brew_tap("can1357/tap", "https://github.com/can1357/homebrew-tap") },
      when = darwin,
    }),
    gh("linux", "can1357/oh-my-pi", "omp-linux-{arch_any}", {
      checksum = checksum.index(
        "https://github.com/can1357/oh-my-pi/releases/latest/download/SHA256SUMS.txt",
        { format = "sha256sum" }),
      scope = "user",
      when = (linux * when.libc.glibc),
    }),
    gh("musl", "can1357/oh-my-pi", "omp-linux-musl-{arch_any}", {
      checksum = checksum.index(
        "https://github.com/can1357/oh-my-pi/releases/latest/download/SHA256SUMS.txt",
        { format = "sha256sum" }),
      scope = "user",
      when = (linux * when.libc.musl),
    }),
    gh("mac", "can1357/oh-my-pi", "omp-darwin-{arch_any}", {
      checksum = checksum.index(
        "https://github.com/can1357/oh-my-pi/releases/latest/download/SHA256SUMS.txt",
        { format = "sha256sum" }),
      scope = "user",
      when = darwin,
    }),
    nix("omp", { source = "github:can1357/oh-my-pi" }),
  }),

  -- delta: executável delta, pacote git-delta na maioria; apk/xbps/pkg_add
  -- já chamam delta. Sem candidato GitHub: release sem checksums e .deb é
  -- rejeitado pelo depengine.
  recipe("delta", {
    native {
      pacman = "git-delta", apt = "git-delta", dnf = "rust-git-delta",
      zypper = "git-delta", emerge = "dev-util/git-delta", brew = "git-delta",
      pkg = "git-delta", winget = "dandavison.delta",
    },
    cargo("git-delta"),
    conda("git-delta", { channels = { "conda-forge" } }),
    nix("delta"),
    choco("delta"),
    scoop("delta"),
  }),

  -- wt: AUR worktrunk-bin é mais novo no Arch; nativo só macOS/Windows.
  -- No Windows, wt é do Windows Terminal: integração usa git-wt.
  recipe("wt", {
    native({ brew = "worktrunk", winget = "max-sixty.worktrunk" },
      { when = (when.darwin + when.windows) }),
    aur("worktrunk-bin", { when = arch }),
    cargo("worktrunk"),
    conda("worktrunk", { channels = { "conda-forge" } }),
    gh("mac", "max-sixty/worktrunk", "worktrunk-{arch}-apple-darwin.tar.xz", {
      checksum = sidecar, strip_components = 1, scope = "user",
      entrypoints = { wt = "wt", ["git-wt"] = "git-wt" },
      when = darwin,
    }),
    gh("linux", "max-sixty/worktrunk", "worktrunk-{arch}-unknown-linux-musl.tar.xz", {
      checksum = sidecar, strip_components = 1, scope = "user",
      entrypoints = { wt = "wt", ["git-wt"] = "git-wt" },
      when = linux,
    }),
    post_install = {
      hook({ "wt", "config", "shell", "install" }, unix),
      hook({ "git-wt", "config", "shell", "install" }, when.windows),
    },
  }),

  -- br: binários de release com sidecar por asset; roteamento glibc/musl
  -- replicado declarativamente. Instalador curl|bash não é método.
  recipe("br", {
    gh("mac", "Dicklesworthstone/beads_rust", "br-{version}-{os_any}_{arch_any}.tar.gz", {
      checksum = sidecar, scope = "user",
      entrypoints = { br = "br" }, when = darwin,
    }),
    gh("linux", "Dicklesworthstone/beads_rust", "br-{version}-{os_any}_{arch_any}.tar.gz", {
      checksum = sidecar, scope = "user",
      entrypoints = { br = "br" },
      when = (linux * when.libc.glibc),
    }),
    gh("musl", "Dicklesworthstone/beads_rust", "br-{version}-{os_any}_musl_{arch_any}.tar.gz", {
      checksum = sidecar, scope = "user",
      entrypoints = { br = "br" },
      when = (linux * when.libc.musl),
    }),
    gh("windows", "Dicklesworthstone/beads_rust", "br-{version}-{os_any}_{arch_any}.zip", {
      checksum = sidecar, scope = "user",
      entrypoints = { br = "br.exe" },
      when = (windows * when.cpu.x86_64),
    }),
  }),

  -- Identidades de helper AUR diferem dos nomes de método de propósito.
  -- makepkg -si entrega ownership ao pacman: declarar owns aqui deixaria o
  -- depengine apagar arquivos fora do banco do pacman. Remoção é dele.
  recipe("paru-helper", {
    aur("paru", { when = arch }),
    git("https://github.com/Morganamilo/paru", {
      when = arch,
      build = { step { "makepkg", "-si" } },
      ownership = ownership.delegated("pacman"),
    }),
    tags = { "aur-helper" },
  }),
  recipe("yay-helper", {
    aur("yay-bin", { when = arch }),
    tags = { "aur-helper" },
  }),

  -- nvim: cobre neovim.io/doc/install. Fora por falta de método: swupd,
  -- cave, Guix, Termux etc. AUR tem neovim-git e neovim-nightly-bin; um
  -- candidato aur, ficou o nightly. PPA/COPR de terceiros não entram.
  -- Upstream não publica checksums: nenhum candidato declara checksum, o
  -- digest do asset fica registrado no lock.
  recipe("nvim", {
    native {
      pacman = "neovim", apt = "neovim", dnf = "neovim", yum = "neovim",
      zypper = "neovim", emerge = "app-editors/neovim", apk = "neovim",
      xbps = "neovim", pkg_add = "neovim", pkg = "neovim", brew = "neovim",
      port = "neovim", winget = "Neovim.Neovim", choco = "neovim",
      scoop = "neovim",
    },
    aur("neovim-nightly-bin", { when = arch }),
    flatpak("io.neovim.nvim", { remote = "flathub" }),
    snap("nvim", { confinement = "classic" }),
    gh("linux", "neovim/neovim", "nvim-linux-{arch_any}.tar.gz", {
      scope = "user", strip_components = 1,
      entrypoints = { nvim = "bin/nvim" }, when = linux,
    }),
    gh("mac", "neovim/neovim", "nvim-macos-{arch_any}.tar.gz", {
      scope = "user", strip_components = 1,
      entrypoints = { nvim = "bin/nvim" }, when = darwin,
    }),
    gh("windows-x64", "neovim/neovim", "nvim-win64.zip", {
      scope = "user", strip_components = 1,
      entrypoints = { nvim = "bin/nvim.exe" },
      when = (windows * when.cpu.x86_64),
    }),
    gh("windows-arm64", "neovim/neovim", "nvim-win-arm64.zip", {
      scope = "user", strip_components = 1,
      entrypoints = { nvim = "bin/nvim.exe" },
      when = (windows * when.cpu.aarch64),
    }),
    appimage("neovim/neovim", "nvim-linux-{arch_any}.appimage", {
      label = "linux", binary = "nvim", scope = "user", desktop = true,
      when = linux,
    }),
    msi("neovim/neovim", "nvim-win64.msi", {
      label = "windows-x64", product_name = "Neovim",
      when = (windows * when.cpu.x86_64),
    }),
    msi("neovim/neovim", "nvim-win-arm64.msi", {
      label = "windows-arm64", product_name = "Neovim",
      when = (windows * when.cpu.aarch64),
    }),
    nix("neovim"),
    -- Build do fonte: código arbitrário gated. Dependências de build não
    -- são tools deste schema, logo não declaradas.
    git("https://github.com/neovim/neovim", {
      when = unix,
      build = {
        step { "make", "CMAKE_BUILD_TYPE=Release" },
        step({ "make", "install" }, { privilege = "sudo" }),
      },
      owns = { "/usr/local/bin/nvim", "/usr/local/share/nvim" },
    }),
  }),

  -- golang: comando go; pacote go/golang-go/golang conforme o gerenciador.
  -- go.dev não tem URL móvel nem sidecar .sha256: versão pinada à mão
  -- abaixo, sem checksum; git acompanha o upstream. Fora: .pkg do macOS
  -- (package_id não verificado) e MSI (ProductName embute a versão).
  recipe("golang", {
    native {
      pacman = "go", apt = "golang-go", dnf = "golang", yum = "golang",
      zypper = "go", emerge = "dev-lang/go", apk = "go", xbps = "go",
      pkg_add = "go", pkg = "go", brew = "go", port = "go",
      winget = "GoLang.Go", choco = "golang", scoop = "go",
    },
    aur("go-bin", { when = arch }), -- AUR não tem go; go-git congelado em 1.15
    go_archive("linux", "x86_64", "amd64", "linux-x64"),
    go_archive("linux", "aarch64", "arm64", "linux-arm64"),
    go_archive("darwin", "x86_64", "amd64", "darwin-x64"),
    go_archive("darwin", "aarch64", "arm64", "darwin-arm64"),
    go_archive("windows", "x86_64", "amd64", "windows-x64"),
    go_archive("windows", "aarch64", "arm64", "windows-arm64"),
    -- Fonte exige bootstrap em GOROOT_BOOTSTRAP: shell explícito e gated,
    -- não string escondida num argv.
    git("https://github.com/golang/go", {
      when = unix * (when.cpu.x86_64 + when.cpu.aarch64),
      build = {
        shell('GOROOT_BOOTSTRAP="$(go env GOROOT)" ./src/make.bash'),
        step({ "rm", "-rf", "/usr/local/go" }, { privilege = "sudo" }),
        step({ "cp", "-a", ".", "/usr/local/go" }, { privilege = "sudo" }),
      },
      owns = { "/usr/local/go" },
    }),
  }),

  -- nsxiv: ordem explícita — builds git rotulados antes do nativo, contra a
  -- preferência padrão. native() é o candidato declarado no depends.
  recipe("nsxiv", { ordered = true,
    nsxiv_build("leap", legacy, when.opensuse_leap("15.6"), "pkgconfig-leap", true),
    nsxiv_build("ubuntu-2204", legacy, when.ubuntu("22.04"), "pkgconfig-ubuntu", true),
    nsxiv_build("mint-213", legacy, when.linuxmint("21.3"), "pkgconfig-ubuntu", true),
    nsxiv_build("modern", modern, when.fedora + when.suse, "pkgconf", false),
    native(),
  }),

  -- lf: pacotes da comunidade, binários pré-compilados e go install.
  recipe("lf", {
    native {
      pacman = "lf", apt = "lf", dnf = "lf", apk = "lf", xbps = "lf",
      emerge = "app-misc/lf", pkg = "lf", brew = "lf",
    },
    go("github.com/gokcehan/lf"),
    gh("unix", "gokcehan/lf", "lf-{os_any}-{arch_any}.tar.gz", {
      scope = "user", entrypoints = { lf = "lf" }, when = unix,
    }),
    gh("windows", "gokcehan/lf", "lf-windows-{arch_any}.zip", {
      scope = "user", entrypoints = { lf = "lf.exe" }, when = windows,
    }),
    aur("lf-git", { when = arch }),
  }),

  -- fzf: checksums.txt carrega a versão no nome; sem fixar versão, nenhum
  -- candidato declara checksum verificável.
  recipe("fzf", {
    native {
      pacman = "fzf", apt = "fzf", dnf = "fzf", zypper = "fzf", apk = "fzf",
      xbps = "fzf", emerge = "app-shells/fzf", brew = "fzf",
      winget = "junegunn.fzf", choco = "fzf", scoop = "fzf",
    },
    go("github.com/junegunn/fzf"),
    gh("unix", "junegunn/fzf", "fzf-{version}-{os_any}_{arch_any}.tar.gz", {
      scope = "user", entrypoints = { fzf = "fzf" }, when = unix,
    }),
    gh("windows", "junegunn/fzf", "fzf-{version}-windows_{arch_any}.zip", {
      scope = "user", entrypoints = { fzf = "fzf.exe" }, when = windows,
    }),
  }),

  -- zellij: instalador curl|bash não executável; sidecars listam
  -- target/.../zellij em vez do asset, lookup exato não aproveita.
  recipe("zellij", {
    native { pacman = "zellij", brew = "zellij", dnf = "zellij", apk = "zellij" },
    cargo("zellij"),
    gh("linux-gnu", "zellij-org/zellij", "zellij-{arch_any}-unknown-linux-gnu.tar.gz", {
      scope = "user", entrypoints = { zellij = "zellij" },
      when = (linux * when.libc.glibc),
    }),
    gh("linux-musl", "zellij-org/zellij", "zellij-{arch_any}-unknown-linux-musl.tar.gz", {
      scope = "user", entrypoints = { zellij = "zellij" },
      when = (linux * when.libc.musl),
    }),
    gh("mac", "zellij-org/zellij", "zellij-{arch_any}-apple-darwin.tar.gz", {
      scope = "user", entrypoints = { zellij = "zellij" }, when = darwin,
    }),
    gh("windows", "zellij-org/zellij", "zellij-x86_64-pc-windows-msvc.zip", {
      scope = "user",
      entrypoints = { zellij = "zellij.exe", ["zellij-terminal"] = "zellij-terminal.exe" },
      when = (windows * when.cpu.x86_64),
    }),
    aur("zellij-git", { when = arch }),
  }),

  -- kitty: instalador curl|sh não executável e tarball Linux é .txz, que o
  -- adaptador não extrai. Restam nativo, cask/dmg no macOS e kitty-git.
  recipe("kitty", {
    native { emerge = "x11-terms/kitty" },
    cask("kitty", { when = darwin }),
    dmg("kovidgoyal/kitty", "kitty-{version}.dmg", {
      label = "mac", app = "kitty.app", when = darwin,
    }),
    aur("kitty-git", { when = arch }),
  }),
}
