-- VARIANTE A/B da simplificação proposta — fora da revisão 2, não é o alvo.
-- Aplica literalmente os três cortes de simplificacao-proposta.md:
--   1. ferramenta sem candidato declarado ganha candidato nativo de mesmo nome;
--   2. string solta no depends declara ferramenta nativa de mesmo nome;
--   3. grupo declara membros por nome curto qualificado (grupo/membro),
--      com mapa nome -> pacote nativo quando os nomes diferem.
-- Os comentários marcados [A/B] apontam onde a variante muda a semântica da
-- revisão 2, para a comparação ser feita sobre o arquivo, não sobre estimativa.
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
  -- [A/B] Sem o lote native { ... }, a string solta declara a ferramenta.
  "zathura", "w3m", "rofi", "mpv", "kitty", "tmux",
  "rclone", "podman", "docker-compose", "fastfetch", "jq", "niri",
  "bat", "lsd", "zoxide", "starship", "just", "zellij",
  "wl-clipboard", "xclip", "xsel", "7zip", "unrar", "atool",
  "chafa", "mplayer", "keepassxc", "surfraw", "wtype", "libnotify",
  "dolphin", "hyprlock", "playerctl", "brightnessctl", "wireplumber", "awww",
  "easyeffects", "firefox", "cabextract", "wget", "upower", "less",
  "cliphist", "unace",

  -- Identidades não triviais: candidatos vivem no manifest porque o nome do
  -- pacote ou o ecossistema difere da identidade da ferramenta.
  -- [A/B] Pelo corte 1, ctpv/lf/nvim/delta/omp também ganham candidato
  -- nativo implícito de mesmo nome, embora só declarem metadados aqui.
  tool("ctpv", { requires = { "file", "sqlite3", "qsv", "usql", "chafa" } }), -- prévias de arquivos para o lf
  "qsv",                            -- processa e formata CSV
  "usql",                           -- consultas SQL (sem conexão na prévia)
  "file",                           -- tipos de arquivos e MIME
  "sqlite3",                        -- lê SQLite sem modificar o DB
  tool("lf", { requires = {         -- gerenciador de arquivos; nsxiv é o visualizador que `l` abre
    edge("nsxiv", when.unix - when.android - when.openwrt),
    edge("lf-setsid", when.void)
  } }),
  -- [A/B] As referências abaixo mudam de identidade: nsxiv-build-git vira
  -- nsxiv-build/git etc., porque o grupo qualifica os membros (corte 3).
  tool("nsxiv", { dependency_only = true, requires = {
    edge("nsxiv-imlib2-loaders", (when.opensuse_tumbleweed + when.opensuse_leap)),
    edge("nsxiv-build/git", (when.fedora + when.suse)),
    edge("nsxiv-build/git-ubuntu", when.ubuntu("22.04")),
    edge("nsxiv-build/git-mint", when.linuxmint("21.3"))
  } }),
  tool("lf-setsid", { native = "util-linux", dependency_only = true }),
  tool("nsxiv-imlib2-loaders", { dependency_only = true }),
  -- Grupos reutilizáveis; referências não alteram a seleção dos membros.
  group("nsxiv-build-common", { dependency_only = true,
    "nsxiv-build/gcc", "nsxiv-build/make", "nsxiv-build/imlib2",
    "nsxiv-build/x11", "nsxiv-build/xft", "nsxiv-build/exif" }),
  group("nsxiv-build-image", { dependency_only = true,
    "nsxiv-build/gif", "nsxiv-build/webp" }),
  -- Dependências de build do nsxiv. Membros herdam dependency_only e são
  -- endereçáveis pelo nome qualificado (candidatos git exigem subconjuntos;
  -- arestas acima condicionam o git).
  -- [A/B] "git" como membro colide com o nome do método git; o prefixo
  -- nsxiv-build- da revisão 2 evitava a colisão sem qualificação.
  -- [A/B] O mapa fixa um nome de pacote por membro (nomes RPM abaixo);
  -- overrides por gerenciador (apt = "libgif-dev", três variantes de
  -- pkgconf) não têm onde morar nesta forma e continuariam no manifest.
  group("nsxiv-build", {
    dependency_only = true,
    "gcc", "make", "git",
    ["git-ubuntu"] = "git",
    ["git-mint"] = "git",
    pkgconf = "pkgconf-pkg-config",
    ["pkgconfig-leap"] = "pkg-config",
    ["pkgconfig-ubuntu"] = "pkg-config",
    gif = "giflib-devel",
    webp = "libwebp-devel",
    imlib2 = "libimlib2-devel",
    x11 = "libX11-devel",
    xft = "libXft-devel",
    exif = "libexif-devel",
  }),

  "matugen",                        -- esquemas de cores a partir de imagens
  tool("nvim", { requires = { "codex-acp", "lf" } }),
  "codex-acp",                      -- adaptador ACP para o agente Codex
  "hypr",                           -- compositor Hyprland (Wayland)
  "organize",                       -- organiza arquivos por regras
  "fd",                             -- busca arquivos e diretórios
  "golang",                         -- compilador e ferramentas Go
  "fzf",                            -- busca aproximada interativa
  "paru-helper",                    -- auxiliar AUR paru
  "yay-helper",                     -- auxiliar AUR yay
  "bun-runtime",                    -- runtime JavaScript/TypeScript Bun
  "nodejs",                         -- runtime JavaScript Node.js
  "gomi",                           -- move arquivos para a lixeira
  "memy",                           -- navegação por frequência de acesso
  "buku",                           -- gerenciador de bookmarks
  "rdrview",                        -- extrai conteúdo de leitura de páginas
  "glide-bin",                      -- navegador Glide
  "dms",                            -- shell DankMaterialShell
  "taskwarrior",                    -- gerenciador de tarefas
  "zpaq",                           -- arquivador com backups versionados
  "arc",                            -- arquivamento usado nos dotfiles
  "audio-share",                    -- áudio do PC para o app Android (as-cmd)
  "br",                             -- rastreador de tarefas Beads
  "wt",                             -- worktrees Git com Worktrunk
  tool("delta", { requires = { "less" } }),     -- diffs com destaque de sintaxe
  tool("omp", { requires = { "python3" } }),    -- agente de programação oh-my-pi
  "python3",

  -- navi, lsd e memy são integrações opcionais instaladas separadamente:
  -- aresta opcional não puxa a ferramenta nem falha o pai se ela faltar.
  tool("zsh", { requires = { "direnv", "python-secretstorage" }, optional = { "bat", "lsd", "memy", "fzf" } }),
  "direnv",
  "python-secretstorage",
  "atuin",                          -- histórico de comandos pesquisável
  tool("navi", { requires = { "tldr" } }),
  "tldr",                           -- cliente tldr-pages (pacote tealdeer)

  -- Grupos de configuração: sem candidato próprio, --only=<grupo> atravessa
  -- as arestas e instala as ferramentas reais. Grupo pode instalar a si
  -- mesmo (tailscale) além de agrupar.
  group "agents",      -- Tuckr-only: skills compartilhados em ~/.agents/skills
  group("marina", { "golang", "podman", "docker-compose" }),
  group("glide", { "glide-bin", "bun-runtime", "nodejs" }),
  group("scripts", { "nodejs" }), -- project-pack usa Node; Bun é opcional de dev
  group("systemd", { "audio-share" }), -- unit executa as-cmd
  -- [A/B] Sem native = "tailscale", este grupo fica indistinguível de um
  -- grupo marcador vazio; o corte 1 não diz se grupo ganha candidato próprio.
  group "tailscale",   -- Funnel; daemon/estado fora dos dotfiles
  group "tridactyl",   -- extensão Tridactyl para Firefox
  group "Documents",   -- documentos pessoais dos dotfiles
  group "mimeapps",    -- associações XDG; não instala ferramenta própria
  -- O grupo git é Tuckr-only: "git" é nome de método e não pode ser
  -- identidade de ferramenta. O binário é pré-requisito do repo.
}
