local HOST = "dl.acme.internal"
local BASE = "https://" .. HOST .. "/"

return artifact {
  name     = "acme-cli",
  versions = function() return http.get(BASE .. "versions.json").json.list end,
  url      = BASE .. "{version}/acme-{os}-{arch}.tar.gz",

  hash = function(c)
    return sums.find(http.get(BASE .. c.version .. "/md5sums.txt").text, c.filename)
  end,

  bin = "acme",

  permissions = {
    network = function()                         -- host principal + espelhos de uma lista remota
      return concat({ HOST }, lines(http.get(BASE .. "mirrors.txt").text))
    end,
    secrets = { [HOST] = "ACME_TOKEN" },         -- o token só viaja para este host
    limits  = { timeout = "60s", retries = 3 },
  },
}
