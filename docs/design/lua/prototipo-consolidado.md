# depengine — protótipo consolidado

Três papéis, três arquivos. Adapter é denso porque especialista escreve; declaração é explícita porque todo mundo lê. O core valida os dois e executa.

## 1. Adapter de ecossistema — `managers/npm.lua`

```lua
return manager {
  name = "npm",
  package = npm.name,

  resolve = { "npm", "view", "--json", "{name}@{range}", "version" },
  observe = {
    argv   = { "npm", "ls", "-g", "--json", "--depth=0", "--", "{name}" },
    found  = json.at { "dependencies", "{name}", "version" },
    broken = json.at { "problems" },
  },

  install = { "npm", "install", "-g", "{scripts}", "--no-fund", "--no-audit", "--", "{name}@{version}" },
  remove  = { "npm", "uninstall", "-g", "--ignore-scripts", "--", "{name}" },
  options = { scripts = { off = "--ignore-scripts", runs_code = true } },

  errors = {
    permission          = "EACCES",
    not_found           = "E404",
    no_matching_version = "ETARGET",
    conflict  = { "EEXIST", mutation = "possible" },
    transient = { "ETIMEDOUT", "ECONNRESET", "ENOTFOUND", "EAI_AGAIN" },
  },

  needs = {
    network = "registry.npmjs.org",
    write   = { paths.npm_prefix, paths.cache },
    env     = { "HOME", "PATH" },
    limits  = { timeout = "120s", retries = 3 },
  },
}
```

## 2. Artefato direto — `artifacts/ripgrep.lua`, `artifacts/acme.lua`

```lua
return artifact {
  name     = "ripgrep",
  versions = github "BurntSushi/ripgrep",
  url      = github.asset "ripgrep-{version}-{arch}-unknown-linux-musl.tar.gz",
  hash     = github.sums,
  bin      = "rg",
}
```

```lua
local HOST = "dl.acme.internal"

return artifact {
  name     = "acme-cli",
  versions = http.json("https://" .. HOST .. "/versions.json", ".list"),
  url      = "https://" .. HOST .. "/{version}/acme-{os}-{arch}.tar.gz",
  hash     = http.sums("https://" .. HOST .. "/{version}/md5sums.txt"),
  bin      = "acme",
  secrets  = { [HOST] = "ACME_TOKEN" },
  limits   = { timeout = "60s", retries = 3 },
}
```

Permissão de rede derivada das URLs declaradas; sondas (`http.json`, `http.sums`) são declarativas, o core busca e registra evidência com digest.

## 3. Declaração do projeto — `depends.lua`

Explícita e verbosa de propósito: é o arquivo lido em review e auditoria.

```lua
local d = require("depengine")

return d.depends {
  d.tool("ripgrep", "15"):only("linux", "macos"),
  d.tool("python", "3.14.8"),
  d.tool("go", d.prefix("1.20")),
  d.tool("node", "24"):after(d.run("corepack", "enable")),
  d.tool("node", d.path("/opt/homebrew/opt/node@24")),  -- alternativa: adotar existente
  d.cargo("sqlx-cli", "latest"):features("postgres", "rustls"),
  d.cargo("cargo-edit", "latest"):default_features(false),
  d.tool("aqua:google/osv-scanner", "2.6.0"):sign(d.slsa {
    identity = "https://github.com/slsa-framework/slsa-github-generator/.github/workflows/generator_generic_slsa3.yml@refs/tags/v2.1.0",
    issuer   = "https://token.actions.githubusercontent.com",
  }),
}
```

Composição quando a política se repete — função do projeto, não repetição:

```lua
local function ferramenta(nome, versao)
  return d.tool(nome, versao):sign(d.sign.required)
end
```

Base compartilhada entre projetos, com override local:

```lua
local base = require("empresa.ferramentas")  -- módulo pinado por digest
return d.depends(base, { node = "24" })
```

## Regras que o protótipo codifica

1. **Autor só escreve o que só ele sabe.** Permissão derivável, regex conhecida, tradução de arquitetura e default óbvio são do core.
2. **`needs`, não `permissions`.** Adapter declara necessidade; core concede conforme política; plano mostra solicitado, concedido e imponível.
3. **Declaração só aperta.** Assinatura exigida no depends.lua nunca afrouxa o default; se o adapter não verifica, o plano falha fechado.
4. **Avaliação sandboxada, resultado materializado.** Composição Lua roda sem IO; a declaração expandida entra no lock com proveniência por valor. Auditoria não reexecuta código.
5. **Evidência externa registrada.** Toda sonda consumida entra no journal com digest; `latest` resolve uma vez e o lock fixa.
6. **Escape sempre disponível e visível.** `paths.home`, regex própria, função de URL: possíveis, explícitos, e aparecem no plano como concessão ampla. Disciplina não forçada, atrito proporcional ao risco.
7. **Hook é argv declarado**, executado nas permissões da instalação. String de shell não existe na API.

## O que continua em aberto

- Sandbox multiplataforma e degradação explícita onde não há isolamento real.
- Privilégio no Windows.
- Distribuição e versionamento de adapters/módulos compartilhados.
- Se a camada de composição (funções/módulos) paga o custo — decisão do spike, com autores reais escrevendo os mesmos casos dos dois jeitos.
