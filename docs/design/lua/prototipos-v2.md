# Protótipos v2 — mesma simplicidade, menos armadilhas

Regra que segui: nenhum arquivo pode ficar mais longo ou mais difícil de escrever que o original. Se uma proteção custa ergonomia, ela está errada.

## ripgrep.lua (14 linhas, igual)

```lua
return artifact {
  name     = "ripgrep",
  versions = github "BurntSushi/ripgrep",
  url      = github.asset "ripgrep-{version}-{arch}-unknown-linux-musl.tar.gz",
  hash     = github.sums,          -- arquivo de somas do próprio release
  bin      = "rg",
}
```

Diferenças:
- Some a tabela `arch` manual e a função de URL: `github.asset` conhece o padrão de nomes de release e traduz `amd64 -> x86_64` porque isso é conhecimento do core, não de cada autor. Quem precisar de URL exótica continua podendo passar função.
- Some `permissions`: se `versions`/`url`/`hash` apontam para github.com, a permissão de rede é derivada, não redeclarada. Declarar de novo é oportunidade de divergir. Permissão explícita só para o que não é derivável.

## acme.lua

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

Diferenças:
- `http.json(url, seletor)` e `http.sums(url)` são sondas declarativas: o autor escreve uma linha, o core busca, registra evidência com digest no journal e pina no lock. Mesma ergonomia da função com `http.get`, sem avaliação impura e sem o autor precisar conhecer `.text`/`.json`/parse.
- Some `permissions.network` com lista remota de mirrors: se há mirrors, eles são declarados no arquivo ou descobertos como evidência e mostrados no plano antes de conceder. Permissão não se autoconcede em silêncio; mas também não custa uma função ao autor — custa zero linhas, porque o core deriva os hosts das URLs declaradas.
- `secrets` e `limits` sobem para o topo: não são permissão, são configuração. Agrupar tudo em `permissions` mistura autorização com ajuste operacional.

## npm.lua

```lua
return manager {
  name = "npm",
  package = npm.name,   -- validação de nome é conhecimento do ecossistema; o core já sabe

  resolve = { "npm", "view", "--json", "{name}@{range}", "version" },
  observe = {
    argv   = { "npm", "ls", "-g", "--json", "--depth=0", "--", "{name}" },
    found  = json.at { "dependencies", "{name}", "version" },
    broken = json.at { "problems" },
    -- absent é o default quando nem found nem broken casam; sem exit(1) frágil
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

Diferenças:
- `package = npm.name` em vez de regex escrita à mão: regex de nome de pacote é conhecimento repetido e fonte de erro (a sua tinha até erro de sintaxe Lua). Adapter de ecossistema novo declara a regex uma vez; os conhecidos vêm prontos. Escape continua existindo: `package = regex "..."`.
- `observe` agrupa argv+found+broken e define precedência: broken > found > absent (default). Some o `absent = exit(1)`, que classificava qualquer falha como ausência.
- Some `range = "latest"` do manager: range é política de quem declara a ferramenta, não do adapter. Adapter declara que aceita range; quem escolhe é o usuário.
- `needs` em vez de `permissions`: o adapter declara necessidade, o core concede. O nome importa porque é o contrato inteiro da RFC numa palavra. `write` com caminhos estreitos por default (`paths.npm_prefix`), `paths.home` continua disponível para quem pedir explicitamente — e aparece no plano como concessão ampla.
- Some `AUTH_TOKEN` do env: segredo segue o modelo escopado por host do acme, nunca variável de ambiente herdada por scripts transitivos.
- Some `runs_code = false` no remove: default é não executar código; declarar o óbvio em todo lugar treina o autor a ignorar o campo onde ele importa (`scripts`).

## O princípio por trás das diferenças

Quase tudo que removi era **redeclaração**: permissão derivável da URL, regex conhecida do ecossistema, tradução de arquitetura, default óbvio. Cada redeclaração é uma chance de divergir da verdade e um custo para quem escreve. A simplicidade máxima não vem de sintaxe curta, vem de **o autor só escrever o que só ele sabe**: nome, onde fica, o que é específico. O resto é conhecimento do core ou derivação mecânica.

O que mantive intacto dos seus: argv como array com placeholders, `errors` com categorias e `mutation`, `options` com `runs_code`, segredo escopado por host, `artifact` vs `manager`. Isso já estava certo.
