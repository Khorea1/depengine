return {
  name = "fd",
  strategies = {
    {
      method = "native", pkg = "fd",
      pkg_overrides = { apt = "fd-find", emerge = "sys-apps/fd", winget = "sharkdp.fd" },
    },
    { method = "aur" },
    { method = "cargo", pkg = "fd-find" },
  },
}
