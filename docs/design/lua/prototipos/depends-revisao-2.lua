-- API alvo experimental; ambiente nativo privado.
return depends {
  policy = {
    default_manager = "native",
    aur_helper = "paru",
    -- Prefixo de preferência, não allow-list: métodos omitidos continuam
    -- disponíveis na ordem canônica do core.
    prefer = { "native", "aur", "cargo", "go", "pipx", "uv", "pip", "git", "github", "http", "nix" },
  },

  -- Pacotes nativos de mesmo nome. O manifest pode contribuir candidatos
  -- alternativos (extend) ou fechar o conjunto (only) para cada uma.
  native {
    "zathura", "w3m", "rofi", "mpv", "kitty", "tmux",
    "rclone", "podman", "docker-compose", "fastfetch", "jq", "niri",
    "bat", "lsd", "zoxide", "starship", "just", "zellij",
    "wl-clipboard", "xclip", "xsel", "7zip", "unrar", "atool",
    "chafa", "mplayer", "keepassxc", "surfraw", "wtype", "libnotify",
    "dolphin", "hyprlock", "playerctl", "brightnessctl", "wireplumber", "awww",
    "easyeffects", "firefox", "cabextract", "wget", "upower", "less",
    "cliphist", "unace",
  },

  -- Identidades não triviais: candidatos vivem no manifest porque o nome do
  -- pacote ou o ecossistema difere da identidade da ferramenta.
  tool("ctpv", { requires = { "file", "sqlite3", "qsv", "usql", "chafa" } }), -- prévias de arquivos para o lf
  tool("qsv", { native = "qsv" }),          -- processa e formata CSV
  tool "usql",                       -- consultas SQL (sem conexão na prévia)
  tool("file", { native = "file" }),        -- tipos de arquivos e MIME
  tool("sqlite3", { native = "sqlite3" }),  -- lê SQLite sem modificar o DB
  tool("lf", { requires = {                -- gerenciador de arquivos; nsxiv é o visualizador que `l` abre
    edge("nsxiv", when.unix - when.android - when.openwrt),
    edge("lf-setsid", when.void)
  } }),
  tool("nsxiv", { dependency_only = true, native = "nsxiv", requires = {
    edge("nsxiv-imlib2-loaders", (when.opensuse_tumbleweed + when.opensuse_leap)),
    edge("nsxiv-build-git", (when.fedora + when.suse)),
    edge("nsxiv-build-git-ubuntu", when.ubuntu("22.04")),
    edge("nsxiv-build-git-mint", when.linuxmint("21.3"))
  } }),
  tool("lf-setsid", { native = "util-linux", dependency_only = true }),
  tool("nsxiv-imlib2-loaders", { native = "imlib2-loaders", dependency_only = true }),
  -- Grupos reutilizáveis; referências não alteram a seleção dos membros.
  group("nsxiv-build-common", { dependency_only = true,
    "nsxiv-build-gcc", "nsxiv-build-make", "nsxiv-build-imlib2",
    "nsxiv-build-x11", "nsxiv-build-xft", "nsxiv-build-exif" }),
  group("nsxiv-build-image", { dependency_only = true,
    "nsxiv-build-gif", "nsxiv-build-webp" }),
  -- Membros declarados aqui herdam dependency_only; referências não herdam.
  -- Dependências de build do nsxiv: membros continuam endereçáveis por nome
  -- (candidatos git exigem subconjuntos; arestas acima condicionam o git).
  group("nsxiv-build", {
    dependency_only = true,
    tool("nsxiv-build-gcc", { native = "gcc" }),
    tool("nsxiv-build-make", { native = "make" }),
    tool("nsxiv-build-git", { native = "git" }),
    tool("nsxiv-build-git-ubuntu", { native = "git" }),
    tool("nsxiv-build-git-mint", { native = "git" }),
    tool("nsxiv-build-pkgconf", { native = "pkgconf-pkg-config" }),
    tool("nsxiv-build-pkgconfig-leap", { native = "pkg-config" }),
    tool("nsxiv-build-pkgconfig-ubuntu", { native = "pkg-config" }),
    tool("nsxiv-build-gif", { native = "giflib-devel" }),
    tool("nsxiv-build-webp", { native = "libwebp-devel" }),
    tool("nsxiv-build-imlib2", { native = "libimlib2-devel" }),
    tool("nsxiv-build-x11", { native = "libX11-devel" }),
    tool("nsxiv-build-xft", { native = "libXft-devel" }),
    tool("nsxiv-build-exif", { native = "libexif-devel" }),
  }),

  tool "matugen",                    -- esquemas de cores a partir de imagens
  tool("nvim", { requires = { "codex-acp", "lf" } }),
  tool "codex-acp",                  -- adaptador ACP para o agente Codex
  tool "hypr",                       -- compositor Hyprland (Wayland)
  tool "organize",                   -- organiza arquivos por regras
  tool "fd",                         -- busca arquivos e diretórios
  tool "golang",                     -- compilador e ferramentas Go
  tool "fzf",                        -- busca aproximada interativa
  tool "paru-helper",                -- auxiliar AUR paru
  tool "yay-helper",                 -- auxiliar AUR yay
  tool "bun-runtime",                -- runtime JavaScript/TypeScript Bun
  tool("nodejs", { native = "nodejs" }),    -- runtime JavaScript Node.js
  tool "gomi",                       -- move arquivos para a lixeira
  tool "memy",                       -- navegação por frequência de acesso
  tool "buku",                       -- gerenciador de bookmarks
  tool "rdrview",                    -- extrai conteúdo de leitura de páginas
  tool "glide-bin",                  -- navegador Glide
  tool "dms",                        -- shell DankMaterialShell
  tool "taskwarrior",                -- gerenciador de tarefas
  tool "zpaq",                       -- arquivador com backups versionados
  tool "arc",                        -- arquivamento usado nos dotfiles
  tool "audio-share",                -- áudio do PC para o app Android (as-cmd)
  tool "br",                         -- rastreador de tarefas Beads
  tool "wt",                         -- worktrees Git com Worktrunk
  tool("delta", { requires = { "less" } }),     -- diffs com destaque de sintaxe
  tool("omp", { requires = { "python3" } }),    -- agente de programação oh-my-pi
  tool("python3", { native = "python3" }),

  -- navi, lsd e memy são integrações opcionais instaladas separadamente:
  -- aresta opcional não puxa a ferramenta nem falha o pai se ela faltar.
  tool("zsh", { native = "zsh", requires = { "direnv", "python-secretstorage" }, optional = { "bat", "lsd", "memy", "fzf" } }),
  tool("direnv", { native = "direnv" }),
  tool("python-secretstorage", { native = "python-secretstorage" }),
  tool("atuin", { native = "atuin" }),      -- histórico de comandos pesquisável
  tool("navi", { native = "navi", requires = { "tldr" } }),
  tool "tldr",                       -- cliente tldr-pages (pacote tealdeer)

  -- Grupos de configuração: sem candidato próprio, --only=<grupo> atravessa
  -- as arestas e instala as ferramentas reais. Grupo pode instalar a si
  -- mesmo (tailscale) além de agrupar.
  group "agents",      -- Tuckr-only: skills compartilhados em ~/.agents/skills
  group("marina", { "golang", "podman", "docker-compose" }),
  group("glide", { "glide-bin", "bun-runtime", "nodejs" }),
  group("scripts", { "nodejs" }), -- project-pack usa Node; Bun é opcional de dev
  group("systemd", { "audio-share" }), -- unit executa as-cmd
  group("tailscale", { native = "tailscale" }),   -- Funnel; daemon/estado fora dos dotfiles
  group "tridactyl",   -- extensão Tridactyl para Firefox
  group "Documents",   -- documentos pessoais dos dotfiles
  group "mimeapps",    -- associações XDG; não instala ferramenta própria
  -- O grupo git é Tuckr-only: "git" é nome de método e não pode ser
  -- identidade de ferramenta. O binário é pré-requisito do repo.
}
