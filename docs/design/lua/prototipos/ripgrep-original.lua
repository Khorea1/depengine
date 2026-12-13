local arch = { amd64 = "x86_64", arm64 = "aarch64" }

return artifact {
  name     = "ripgrep",
  versions = github "BurntSushi/ripgrep",

  url = function(c)
    return ("https://github.com/BurntSushi/ripgrep/releases/download/%s/ripgrep-%s-%s-unknown-linux-musl.tar.gz")
      :format(c.version, c.version, arch[c.platform.arch])
  end,

  hash = sums "{url}.sha256",
  bin  = "rg",

  permissions = { network = github.hosts },
}
