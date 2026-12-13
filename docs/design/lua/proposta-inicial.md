# depengine: Lua como linguagem de configuração e adapters

Proposta para discussão. Nenhuma decisão tomada; o objetivo é comparar alternativas antes de um corte que será caro de reverter.

## Contexto

O depengine hoje tem ~180 mil linhas de Go. A declaração é em TOML (`schema.toml` do projeto, `manifest.toml` pessoal, recipes), e os adapters de ecossistema (npm, pip, cargo, gem etc.) são código Go compilado, mantidos individualmente.

Dois sintomas:

1. **O TOML já é um programa disfarçado.** Merge por tipo, `when`, `requires`, métodos condicionais por distro, precedência schema-vs-manifest. Como TOML não tem lógica, a lógica vazou para o engine em forma de regras especiais — e é aí que mora boa parte da complexidade de `internal/config` (~15k linhas) e do planner.
2. **Adapter novo ou correção de flag exige release.** Conhecimento declarativo (comando de instalar, desinstalar, checar, onde fica o cache) não merece Go compilado nem ciclo de release do depengine.

Inspiração: mpv e Hyprland — núcleo pequeno e estável, extensibilidade na borda, comunidade mantém o resto. No nosso caso, gopher-lua (embedável em Go, sem cgo, sandboxável removendo bibliotecas).

## A proposta

Substituir integralmente o modelo TOML por arquivos `.lua`, que servem tanto para declaração (schema/manifest/recipes) quanto para adapters de ecossistema. O arquivo Lua usa uma API externa do depengine para declarar intenção; o engine valida, planeja e executa.

Esboço preliminar (pseudocódigo, para discutir forma, não sintaxe final):

```lua
-- adapter npm.lua
local dep = require("depengine")

return dep.adapter {
  name = "npm",
  scopes = {
    user   = { args = { "--prefix", "~/.local" } },
    global = { args = { "-g" }, privilege = "sudo" },
  },
  install   = { argv = { "npm", "install", "{scope_args}", "{pkg}@{version}" } },
  uninstall = { argv = { "npm", "uninstall", "{scope_args}", "{pkg}" } },
  check     = { argv = { "npm", "list", "{scope_args}", "{pkg}" }, parse = "json" },
  clean     = { paths = { "~/.npm/_cacache" } },
  capabilities = {
    exec    = { "npm" },
    network = { "registry.npmjs.org" },
    write   = { "~/.npm", "~/.local/lib/node_modules" },
  },
}
```

E a declaração do usuário ganha lógica de verdade:

```lua
-- schema.lua
local dep = require("depengine")

dep.tool("ripgrep", {
  methods = {
    dep.native(),                       -- pacman/apt/brew conforme a distro
    dep.cargo("ripgrep"),
  },
  when = dep.platform.os == "linux",
})
```

APIs propostas para o adapter declarar:

- `install` / `uninstall` — argv (array, nunca string de shell)
- `check` — como verificar presença/versão
- `scope` — usuário vs. global; o engine infere elevação
- `privilege` — sudo vs. usuário (Windows em aberto, ver abaixo)
- `hash` / `sign` — onde buscar e em que formato; **a verificação é do engine**, o adapter só declara dados
- `clean` — cache e resíduos removíveis
- `capabilities` — permissões pedidas (binários, caminhos, operações, rede)

## Princípios de segurança (não negociáveis no desenho)

1. **Lua computa, engine decide.** O `.lua` roda em sandbox sem `os`, sem `io`, sem rede, e retorna uma estrutura: o plano declarativo. Quem executa, verifica hash/assinatura, pede sudo e grava estado é o engine. `depengine plan` precisa ser puro e reproduzível: mesmo arquivo, mesmo plano, sempre. Se Lua puder executar durante a avaliação da config, perdemos auditabilidade.
2. **Nada de `os.execute` "read-only".** Leitura arbitrária não é inofensiva: `grep`/`cat` leem credenciais e tokens. Adapter de terceiros com execução arbitrária torna qualquer guardrail decorativo.
3. **Sem gate `--allow-arbitrary-code` para adapter distribuído.** Flag que todo mundo liga para funcionar não é segurança. Código arbitrário, se existir, é só para recipe local do próprio usuário — nunca para adapter que veio de fora.
4. **Sandbox de execução é do engine, não do adapter.** Permissões declarativas estilo bwrap (binários, caminhos, leitura/escrita, rede), mas com inversão importante: quem declara a permissão não pode ser quem a recebe. O adapter *pede* capacidades; o engine *concede* conforme política do usuário; o plano mostra o que foi concedido antes de executar. Allowlist escrita pelo próprio adapter é só documentação.
5. **Hash/assinatura não são "estratégia do adapter".** Se o adapter decide como verificar, adapter comprometido responde "verificado". Verificação é primitiva do engine; adapter declara URL/formato/chave.
6. **Injeção impossível por construção.** argv sempre como array, placeholders validados com charset estrito (nome de pacote, versão), nunca shell.

## O que não vira Lua

deb, msi, dmg, instaladores Windows, verificação de assinatura, lock, estado transacional, elevação: isso é o núcleo de segurança e continua Go auditado. O corte é: **ecossistemas e declaração viram dados/Lua; mecanismos perigosos continuam código**.

Estimativa inicial: isso remove a maior parte de `internal/ecosystem` (~13k linhas) e simplifica `internal/config`, sem tocar no coração (`plan`, `state`, `lock`, `integrity`).

## Alternativas consideradas

### A. Manter TOML + adapters Go (não fazer nada)
Preço: manutenção individual de cada adapter, lógica condicional continua vazando para o engine, config sem expressividade. É o custo que a proposta tenta eliminar; serve de régua para as outras.

### B. Lua só para adapters, TOML continua para declaração
Corta a manutenção de adapters, mas mantém duas linguagens e não resolve a lógica disfarçada no TOML. Meio-caminho que provavelmente vira migração dupla depois.

### C. Lua integral (esta proposta)
Declaração e adapters na mesma linguagem, com os princípios acima. Maior ganho de simplificação, maior custo de migração e de desenho da API pública — API que outros vão acoplar, portanto cara de mudar depois.

### D. Outra linguagem de config programável (Starlark, Dhall, Nickel, CUE)
Starlark é hermética por desenho (sem IO), o que casa com o princípio 1, mas ecossistema e familiaridade menores que Lua, e adapters da comunidade teriam curva maior. Dhall/Nickel/CUE são declarativas com tipos, ótimas para config, fracas para a lógica condicional de adapter. Lua vence em familiaridade (Neovim, Hyprland, mpv) e em gopher-lua ser Go puro.

## Migração proposta (coexistência, não big bang)

1. Lua e TOML coexistem por um ciclo, produzindo **o mesmo plano interno**.
2. `depengine convert` traduz manifest/schema/recipes TOML para Lua.
3. Testes de contrato provam equivalência: para cada recipe existente, plano via TOML == plano via Lua.
4. Quando tudo que usamos estiver equivalente, TOML vira legado e sai numa major.

Sem isso, reescrevemos 180k linhas no escuro.

## Perguntas em aberto para a discussão

1. **Sandbox multiplataforma.** bwrap é Linux. Qual o equivalente em macOS/Windows, e qual a degradação explícita aceitável onde não houver isolamento real? Isso precisa estar no desenho desde o início.
2. **Privilégio no Windows.** `privilege = "sudo"` não traduz. UAC por operação? Instalação sempre por usuário? O que o adapter declara vs. o que o engine decide?
3. **Distribuição de adapters.** Repo central curado, git URL, arquivo local? Como o usuário audita um adapter antes de confiar — o plano com capacidades concedidas basta?
4. **Versionamento da API Lua.** Como evoluir `dep.*` sem quebrar adapters da comunidade? Semver da API separado do binário?
5. **Check/parse.** Quanto de parsing de saída (JSON, texto) o engine oferece como primitiva, para adapter não precisar de lógica de string arbitrária?
6. **Escopo do primeiro spike.** Sugestão: um adapter (npm) + um manifest pequeno em Lua produzindo plano idêntico ao TOML atual, medindo o tamanho real do corte antes de comprometer.

## Resumo

A direção parece certa: o depengine vira engine de fato — núcleo Go pequeno cuidando de plano, lock, estado, integridade e execução sandboxada; declaração e adapters em Lua declarativo, mantidos fora do binário. As condições são os princípios de segurança acima e migração com coexistência provada por testes de contrato.
