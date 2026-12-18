return manager { -- dep.manager, ou dep.adapter
  name  = "npm",
  tool_name = regex "^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$" -- aqui, proponho que possa ser função, ou qualquer outra coisa.
  range = "latest", -- protótipo. nem todo adapter tem ''range''

  resolve = { "npm", "view", "--json", "{name}@{range}", "version" }, -- também pode ser uma função
  list    = { "npm", "ls", "-g", "--json", "--depth=0", "--", "{name}" }, --idem
  found   = json.at { "dependencies", "{name}", "version" }, -- o mesmo. talvez parsear via jq, até.
  broken  = json.at { "problems" },
  absent  = exit(1), -- proponho melhor handling de exit-codes e melhor nomenclatura. algo como na tabelinha comentada abaixo de errors



  install = { "npm", "install", "-g", "{scripts}", "--no-fund", "--no-audit", "--", "{name}@{version}" },
  remove  = { "npm", "uninstall", "-g", "--ignore-scripts", "--", "{name}", runs_code = false },
  options = { scripts = { off = "--ignore-scripts", runs_code = true } },

  errors = {
    permission          = "EACCES",
    not_found           = "E404",
    no_matching_version = "ETARGET",
    conflict  = { "EEXIST", mutation = "possible" },
    transient = { "ETIMEDOUT", "ECONNRESET", "ENOTFOUND", "EAI_AGAIN" },
  },
  -- exit = {
  --   not_found = exit(1) .. "package not found"
  --   could_not_get = "falha em download"
  -- }, -- melhor ainda, ao invés disso, isso ser executado via api go e retornado, o usuário só precisaria alimentar o que é o quê
  -- exemplo:
  -- se dep.resolve falhar -> erro de resolve
  -- se dep.list falhar -> erro mais brutal
  -- se dep.found falhar -> fmt.println "ERRO: pacote não foi encontrado"
  --
  -- por aí vai

  permissions = {
    network = "registry.npmjs.org", -- ou função para, por exemplo, ler de um mirrors.txt
    env     = { "HOME", "PATH", "AUTH_TOKEN" },
    volumes = { rw(paths.home), rw(paths.cache), rw(paths.tmp) },  -- AUDIT: home é amplo
    limits  = { timeout = "120s", retries = 3 },
  },
}
