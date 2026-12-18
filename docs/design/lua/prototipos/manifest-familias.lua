-- Sião: variante de composição do manifest-revisao-2.lua, não API nova.
-- Reconstrução estática de campos verificada; equivalência de plano pendente.
-- Depends original permanece inalterado. Protótipo não executado no depengine.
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

-- Composição local: a tabela de opções é nova a cada candidato.
-- Nenhum default é acrescentado ao core.
local function release_family(repo, defaults)
  return function(label, asset, condition, overrides)
    local opts = defaults()
    for k, v in pairs(overrides or {}) do opts[k] = v end
    opts.when = condition
    return gh(label, repo, asset, opts)
  end
end

-- A lista de gerenciadores permanece explícita; não existe fallback universal.
local function native_names(pkg, managers, overrides)
  local names = {}
  for _, manager in ipairs(managers) do names[manager] = pkg end
  for manager, name in pairs(overrides or {}) do names[manager] = name end
  return native(names)
end

local omp_release = release_family("can1357/oh-my-pi", function()
  return { checksum = checksum.index( "https://github.com/can1357/oh-my-pi/releases/latest/download/SHA256SUMS.txt", { format = "sha256sum" }), scope = "user" }
end)

local wt_release = release_family("max-sixty/worktrunk", function()
  return { checksum = sidecar, strip_components = 1, scope = "user", entrypoints = { wt = "wt", ["git-wt"] = "git-wt" } }
end)

local br_release = release_family("Dicklesworthstone/beads_rust", function()
  return { checksum = sidecar, scope = "user", entrypoints = { br = "br" } }
end)

local nvim_release = release_family("neovim/neovim", function()
  return { scope = "user", strip_components = 1, entrypoints = { nvim = "bin/nvim" } }
end)

local lf_release = release_family("gokcehan/lf", function()
  return { scope = "user" }
end)

local fzf_release = release_family("junegunn/fzf", function()
  return { scope = "user" }
end)

local zellij_release = release_family("zellij-org/zellij", function()
  return { scope = "user", entrypoints = { zellij = "zellij" } }
end)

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
    omp_release("linux", "omp-linux-{arch_any}", (linux * when.libc.glibc)),
    omp_release("musl", "omp-linux-musl-{arch_any}", (linux * when.libc.musl)),
    omp_release("mac", "omp-darwin-{arch_any}", darwin),
    nix("omp", { source = "github:can1357/oh-my-pi" }),
  }),

  -- delta: executável delta, pacote git-delta na maioria; apk/xbps/pkg_add
  -- já chamam delta. Sem candidato GitHub: release sem checksums e .deb é
  -- rejeitado pelo depengine.
  recipe("delta", {
    native_names("git-delta", { "pacman", "apt", "zypper", "brew", "pkg" }, {
      dnf = "rust-git-delta", emerge = "dev-util/git-delta", winget = "dandavison.delta",
    }),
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
    wt_release("mac", "worktrunk-{arch}-apple-darwin.tar.xz", darwin),
    wt_release("linux", "worktrunk-{arch}-unknown-linux-musl.tar.xz", linux),
    post_install = {
      hook({ "wt", "config", "shell", "install" }, unix),
      hook({ "git-wt", "config", "shell", "install" }, when.windows),
    },
  }),

  -- br: binários de release com sidecar por asset; roteamento glibc/musl
  -- replicado declarativamente. Instalador curl|bash não é método.
  recipe("br", {
    br_release("mac", "br-{version}-{os_any}_{arch_any}.tar.gz", darwin),
    br_release("linux", "br-{version}-{os_any}_{arch_any}.tar.gz", (linux * when.libc.glibc)),
    br_release("musl", "br-{version}-{os_any}_musl_{arch_any}.tar.gz", (linux * when.libc.musl)),
    br_release("windows", "br-{version}-{os_any}_{arch_any}.zip", (windows * when.cpu.x86_64), { entrypoints = { br = "br.exe" } }),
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
    native_names("neovim", { "pacman", "apt", "dnf", "yum", "zypper", "apk", "xbps", "pkg_add", "pkg", "brew", "port", "choco", "scoop" }, {
      emerge = "app-editors/neovim", winget = "Neovim.Neovim",
    }),
    aur("neovim-nightly-bin", { when = arch }),
    flatpak("io.neovim.nvim", { remote = "flathub" }),
    snap("nvim", { confinement = "classic" }),
    nvim_release("linux", "nvim-linux-{arch_any}.tar.gz", linux),
    nvim_release("mac", "nvim-macos-{arch_any}.tar.gz", darwin),
    nvim_release("windows-x64", "nvim-win64.zip", (windows * when.cpu.x86_64), { entrypoints = { nvim = "bin/nvim.exe" } }),
    nvim_release("windows-arm64", "nvim-win-arm64.zip", (windows * when.cpu.aarch64), { entrypoints = { nvim = "bin/nvim.exe" } }),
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
    native_names("go", { "pacman", "zypper", "apk", "xbps", "pkg_add", "pkg", "brew", "port", "scoop" }, {
      apt = "golang-go", dnf = "golang", yum = "golang", emerge = "dev-lang/go", winget = "GoLang.Go", choco = "golang",
    }),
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
    native_names("lf", { "pacman", "apt", "dnf", "apk", "xbps", "pkg", "brew" }, {
      emerge = "app-misc/lf",
    }),
    go("github.com/gokcehan/lf"),
    lf_release("unix", "lf-{os_any}-{arch_any}.tar.gz", unix, { entrypoints = { lf = "lf" } }),
    lf_release("windows", "lf-windows-{arch_any}.zip", windows, { entrypoints = { lf = "lf.exe" } }),
    aur("lf-git", { when = arch }),
  }),

  -- fzf: checksums.txt carrega a versão no nome; sem fixar versão, nenhum
  -- candidato declara checksum verificável.
  recipe("fzf", {
    native_names("fzf", { "pacman", "apt", "dnf", "zypper", "apk", "xbps", "brew", "choco", "scoop" }, {
      emerge = "app-shells/fzf", winget = "junegunn.fzf",
    }),
    go("github.com/junegunn/fzf"),
    fzf_release("unix", "fzf-{version}-{os_any}_{arch_any}.tar.gz", unix, { entrypoints = { fzf = "fzf" } }),
    fzf_release("windows", "fzf-{version}-windows_{arch_any}.zip", windows, { entrypoints = { fzf = "fzf.exe" } }),
  }),

  -- zellij: instalador curl|bash não executável; sidecars listam
  -- target/.../zellij em vez do asset, lookup exato não aproveita.
  recipe("zellij", {
    native { pacman = "zellij", brew = "zellij", dnf = "zellij", apk = "zellij" },
    cargo("zellij"),
    zellij_release("linux-gnu", "zellij-{arch_any}-unknown-linux-gnu.tar.gz", (linux * when.libc.glibc)),
    zellij_release("linux-musl", "zellij-{arch_any}-unknown-linux-musl.tar.gz", (linux * when.libc.musl)),
    zellij_release("mac", "zellij-{arch_any}-apple-darwin.tar.gz", darwin),
    zellij_release("windows", "zellij-x86_64-pc-windows-msvc.zip", (windows * when.cpu.x86_64), { entrypoints = { zellij = "zellij.exe", ["zellij-terminal"] = "zellij-terminal.exe" } }),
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
