-- Sião: experiência G sobre o depends completo da revisão 2.
-- Superfície hipotética; não implementada nem aprovada.
-- select: raízes + lote de candidatos nativos explícitos (não exclusivos).
-- define: contribuição local de grafo/nativo, não substituição de receita.
-- group=true: nó coletivo; members aceita referências e declarações locais.
-- Seleção não inventa candidato; falta de resolução é erro.
-- A herança de dependency_only dos membros declarados permanece.
-- Definição não selecionada não cria raiz. Seleção e ordem global de
-- declarações não são equivalentes; o lowering precisa provar a ordem.
-- Comentários de cada ferramenta: depends-revisao-2.lua.

-- Apenas funções locais sobre os predicados estruturados já propostos.
local function without(base, ...)
  for _, excluded in ipairs({ ... }) do base = base - excluded end
  return base
end
local function either(a, b) return a + b end

policy {
  default_manager = "native",
  aur_helper = "paru",
  -- Prefixo de preferência, não allow-list: métodos omitidos continuam
  -- disponíveis na ordem canônica do core.
  prefer = { "native", "aur", "cargo", "go", "pipx", "uv", "pip", "git", "github", "http", "nix" },
}

select {
  native = {
    "zathura", "w3m", "rofi", "mpv", "kitty", "tmux", "rclone",
    "podman", "docker-compose", "fastfetch", "jq", "niri", "bat", "lsd",
    "zoxide", "starship", "just", "zellij", "wl-clipboard", "xclip", "xsel",
    "7zip", "unrar", "atool", "chafa", "mplayer", "keepassxc", "surfraw",
    "wtype", "libnotify", "dolphin", "hyprlock", "playerctl", "brightnessctl", "wireplumber",
    "awww", "easyeffects", "firefox", "cabextract", "wget", "upower", "less",
    "cliphist", "unace",
  },
  "ctpv", "qsv", "usql", "file", "sqlite3", "lf", "nsxiv-build",
  "matugen", "nvim", "codex-acp", "hypr", "organize", "fd", "golang",
  "fzf", "paru-helper", "yay-helper", "bun-runtime", "nodejs", "gomi", "memy",
  "buku", "rdrview", "glide-bin", "dms", "taskwarrior", "zpaq", "arc",
  "audio-share", "br", "wt", "delta", "omp", "python3", "zsh",
  "direnv", "python-secretstorage", "atuin", "navi", "tldr", "agents", "marina",
  "glide", "scripts", "systemd", "tailscale", "tridactyl", "Documents", "mimeapps",
}

-- Metadados locais; raízes simples não precisam de define vazio.
define "ctpv" { requires = { "file", "sqlite3", "qsv", "usql", "chafa" } }
define "qsv" { native = "qsv" }
define "file" { native = "file" }
define "sqlite3" { native = "sqlite3" }
define "lf" { requires = {
    { "nsxiv", when = without(when.unix, when.android, when.openwrt) },
    { "lf-setsid", when = when.void }
  } }
define "nsxiv" { dependency_only = true, native = "nsxiv", requires = {
    { "nsxiv-imlib2-loaders", when = either(when.opensuse_tumbleweed, when.opensuse_leap) },
    { "nsxiv-build-git", when = either(when.fedora, when.suse) },
    { "nsxiv-build-git-ubuntu", when = when.ubuntu("22.04") },
    { "nsxiv-build-git-mint", when = when.linuxmint("21.3") }
  } }
define "lf-setsid" { native = "util-linux", dependency_only = true }
define "nsxiv-imlib2-loaders" { native = "imlib2-loaders", dependency_only = true }
define "nsxiv-build-common" { group = true, dependency_only = true, members = { "nsxiv-build-gcc", "nsxiv-build-make", "nsxiv-build-imlib2",
    "nsxiv-build-x11", "nsxiv-build-xft", "nsxiv-build-exif" } }
define "nsxiv-build-image" { group = true, dependency_only = true, members = { "nsxiv-build-gif", "nsxiv-build-webp" } }
define "nsxiv-build" { group = true, dependency_only = true, members = {
    { "nsxiv-build-gcc", native = "gcc" },
    { "nsxiv-build-make", native = "make" },
    { "nsxiv-build-git", native = "git" },
    { "nsxiv-build-git-ubuntu", native = "git" },
    { "nsxiv-build-git-mint", native = "git" },
    { "nsxiv-build-pkgconf", native = "pkgconf-pkg-config" },
    { "nsxiv-build-pkgconfig-leap", native = "pkg-config" },
    { "nsxiv-build-pkgconfig-ubuntu", native = "pkg-config" },
    { "nsxiv-build-gif", native = "giflib-devel" },
    { "nsxiv-build-webp", native = "libwebp-devel" },
    { "nsxiv-build-imlib2", native = "libimlib2-devel" },
    { "nsxiv-build-x11", native = "libX11-devel" },
    { "nsxiv-build-xft", native = "libXft-devel" },
    { "nsxiv-build-exif", native = "libexif-devel" },
  } }
define "nvim" { requires = { "codex-acp", "lf" } }
define "nodejs" { native = "nodejs" }
define "delta" { requires = { "less" } }
define "omp" { requires = { "python3" } }
define "python3" { native = "python3" }
define "zsh" { native = "zsh", requires = { "direnv", "python-secretstorage" }, optional = { "bat", "lsd", "memy", "fzf" } }
define "direnv" { native = "direnv" }
define "python-secretstorage" { native = "python-secretstorage" }
define "atuin" { native = "atuin" }
define "navi" { native = "navi", requires = { "tldr" } }
define "agents" { group = true }
define "marina" { group = true, members = { "golang", "podman", "docker-compose" } }
define "glide" { group = true, members = { "glide-bin", "bun-runtime", "nodejs" } }
define "scripts" { group = true, members = { "nodejs" } }
define "systemd" { group = true, members = { "audio-share" } }
define "tailscale" { group = true, native = "tailscale" }
define "tridactyl" { group = true }
define "Documents" { group = true }
define "mimeapps" { group = true }
