# depends.lua — alternativas

A primeira versão traduziu mise para Lua. Aqui estão desenhos que usam Lua como linguagem, não como TOML com outra sintaxe. Mesmo caso em todos: ripgrep 15 só Linux/macOS, node 24 com postinstall, osv-scanner pinado com SLSA, sqlx-cli com features.

## A. Declarativo puro (a tradução do mise)

```lua
return depends {
  ripgrep = { "15", os = { "linux", "macos" } },
  node    = { "24", postinstall = run "corepack enable" },
}
```

Simples, reproduzível, auditável. Mas é TOML disfarçado: se é só dado, por que Lua? A resposta honesta é "porque o adapter já é Lua" — economia de linguagem, não ganho de expressividade.

## B. Funções do projeto (Lua como biblioteca)

```lua
local d = require("depengine")

local function tool(name, version)
  return d.tool(name, version, { sign = d.sign.required })
end

return d.depends {
  tool("ripgrep", "15"):only("linux", "macos"),
  tool("node", "24"):after(d.run("corepack", "enable")),
  d.cargo("sqlx-cli", "latest"):features("postgres", "rustls"),
}
```

O projeto define suas próprias abstrações: política de assinatura da empresa vira uma função, não repetição em cada linha. É o poder real do Lua — composição. Custo: o plano depende de executar código do projeto; reproduzibilidade exige sandbox de avaliação (sem IO) e registro do resultado. Método encadeado também esconde ordem e pode virar DSL opaca.

## C. Módulos compartilhados (Lua como ecossistema)

```lua
local base = require("empresa.ferramentas")  -- módulo versionado, digest pinado

return depends(base, {
  node = "24",          -- sobrescreve o default da empresa
  ripgrep = "15",
})
```

A lista de ferramentas vira biblioteca compartilhável entre projetos, com override local. É o que manifest pessoal + schema de projeto já tentam fazer com merge de TOML — aqui merge é função explícita, não regra especial do engine. Custo: dependência entre arquivos de declaração precisa de pin e proveniência, senão "de onde veio este valor" fica impossível de responder.

## D. Gerador (Lua computa, arquivo é saída)

O projeto escreve um programa que emite a declaração; o depengine consome o resultado pinado, não o programa.

```lua
-- gen.lua, executado pelo projeto, não pelo depengine
for _, t in ipairs({ "ripgrep", "fd", "bat" }) do
  print(("%s = %q"):format(t, latest(t)))
end
```

Expressividade total, zero acoplamento: o depengine nunca executa código de declaração. Custo: dois artefatos para manter sincronizados, e a simplicidade de uso que você prioriza sofre — editar a lista vira editar o gerador e rodar.

## E. Híbrido em camadas (minha recomendação)

- **Declaração** continua dado (alternativa A): reproduzível, difável, o plano nasce dela.
- **Composição** é Lua de verdade (B/C), mas roda em avaliação sandboxada e o resultado é materializado: o depengine registra a declaração expandida no lock/journal, com proveniência por valor. Quem lê o plano vê o quê e de onde veio, sem reexecutar nada.
- **Gerador** (D) fica como escape para quem precisa computar de verdade, fora do depengine.

Ou seja: Lua com poder total na autoria, dado puro no contrato. A tradução do mise era o contrato; faltava a camada de autoria por cima dela.

## O que decide entre elas

1. Quantos projetos compartilham a mesma base de ferramentas? Se muitos, C paga o custo. Se um, é cerimônia.
2. A política (assinatura, origem permitida) se repete por ferramenta? Se sim, B elimina repetição real.
3. Auditoria precisa responder "de onde veio este valor" sem executar código? Se sim, materialização com proveniência é obrigatória em B/C.
