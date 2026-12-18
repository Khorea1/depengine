# Usar declarações Lua

O suporte é experimental. O executável Go inclui o interpretador. A descoberta
automática continua procurando os nomes TOML habituais. Escolha o projeto e o
manifesto Lua pela extensão `.lua` em `--schema` e `--manifest`. O manifesto
também pode ser indicado por `DEPENGINE_MANIFEST`. Cada camada pode usar uma
linguagem diferente.

## Experimento reproduzível

A partir da raiz do repositório, com o Go indicado no `go.mod`, execute

```sh
go build -o depengine .
d="$PWD/docs/design/lua/exemplos"
./depengine validate --schema "$d/depends.lua" --manifest "$d/manifest.lua" --catalog "$d/catalog" --with-optional --strict
./depengine why fd --schema "$d/depends.lua" --manifest "$d/manifest.lua" --catalog "$d/catalog" --fields
./depengine catalog audit --catalog "$d/catalog"
./depengine import "$d/catalog/black.lua" --catalog "$d/catalog" --dry-run
```

O [projeto](exemplos/depends.lua) pede `fd` e define `shfmt` diretamente.
O [manifesto](exemplos/manifest.lua) fornece três estratégias para `fd`.
O [catálogo](exemplos/catalog/black.lua) define `black` com uma função local.
O grupo `dev` inclui `black` quando o opcional está ativo. O comando `why`
pode fazer sondagens de leitura. No Debian, confira o pacote `fd-find` na
estratégia nativa e a origem `manifest` em `CandidateOrder`.

Para iniciar um projeto, use `depengine init --schema depends.lua --add fd,bat`.
Edite a lista diretamente. Os editores TOML (`add`, `init --interactive` e
adoção) recusam destinos Lua. Em um projeto com receitas resolvíveis, use os
mesmos argumentos de camada em `update` e `install --dry-run --frozen-lockfile`.

## Projeto

```lua
return {
  schema_version = 1,
  defaults = { optional_dependencies = { "fmt" } },
  tools = {
    "fd",
    {
      name = "fmt", dependency_only = true,
      strategies = { { method = "go", pkg = "mvdan.cc/sh/v3/cmd/shfmt" } },
    },
    {
      name = "dev", group = true,
      requires = { "fd" }, optional_requires = { "fmt" },
      requires_when = { fmt = { os = { "linux", "darwin" } } },
    },
  },
}
```

- Uma string é uma necessidade. `"fd"` e `{ name = "fd" }` consultam
  manifesto e catálogo. Sem receita, a resolução falha. Para pedir um pacote
  nativo explicitamente, escreva `strategies = { { method = "native" } }`.
- Cada nome aparece uma vez. Um registro pode trazer `description`, `version`,
  `requires`, `optional_requires`, `requires_when`, `dependency_only`, `tags`,
  `pre_install` e `post_install`. As regras de [versão, hooks, opcionais e
  defaults](../../schema-reference.md) continuam em vigor.
- `group = true` exige ao menos uma dependência obrigatória ou opcional.
  Grupos admitem descrição, tags, dependências e `dependency_only`. Não
  consultam o catálogo pelo próprio nome e rejeitam receitas homônimas no
  manifesto. Declare as ferramentas do manifesto na lista do projeto.
- `strategies` substitui todos os candidatos da camada inferior, inclusive as
  opções e os requisitos exclusivos das alternativas removidas. Os campos
  de ferramenta continuam sujeitos ao merge normal. A ordem fechada limpa
  `method_only` e `method_prefer` herdados. Essas políticas continuam
  disponíveis para consumir receitas legadas. Combiná-las com ordem fechada
  na mesma camada ou acima dela provoca erro.

## Manifesto e catálogo

O [contrato individual](schema-manifesto-v0.md) vale para uma receita. Um
manifesto pessoal também pode agrupar várias receitas no mesmo arquivo.

```lua
local function python(name)
  return { name = name, strategies = { { method = "pipx" }, { method = "uv" } } }
end

return { recipes = { python("black"), python("ruff") } }
```

Definir uma receita não a instala. Um catálogo aceita apenas uma por
`<nome>.lua`, com nome igual ao arquivo. A primeira raiz que contém a
receita vence. Na mesma raiz, TOML tem prioridade e uma receita inválida
interrompe a busca. `catalog audit` verifica também as receitas ocultas.
`import` recusa conflito de formatos no mesmo destino, mesmo com `--force`.

O digest de catálogo Lua é SHA-256 dos bytes originais, incluindo comentários
e espaços. `import --expected-digest` verifica o arquivo antes da avaliação.
O TOML mantém o digest canônico existente. O catálogo continua exigindo o
contrato declarativo e as mesmas garantias de integridade. Hooks ou referências
de credenciais no catálogo são rejeitados. Hooks em projeto e manifesto passam
pelos controles de execução existentes.

## Avaliação e limites

Cada arquivo é um trecho de texto UTF-8 que retorna uma tabela. Funções locais,
laços e variáveis podem montar dados. O ambiente começa sem bibliotecas,
módulos, relógio, rede, processos ou acesso ao host. Os placeholders são
expandidos pelo Go depois da avaliação. A VM recebe cotas de 2 milhões de
unidades de CPU, 32 MiB de memória contabilizada e 2 segundos. O código-fonte
tem limite de 256 KiB. A árvore expandida admite 32 níveis, 32.768 nós, 2 MiB
de texto somando chaves e valores e 512 bytes por chave. As cotas da VM não
constituem isolamento do processo pelo sistema operacional.

Listas começam em 1. Buracos, chaves misturadas, ciclos, metatables, funções
retornadas e números não inteiros falham. O leitor verifica chaves literais
duplicadas em construtores, incluindo `when` e `["when"]`. Chaves calculadas
são observáveis pelo valor final. Omissão e `nil` preservam a herança.
`false`, `0` e tabelas vazias têm presença própria.

## Verificação

```sh
go test ./internal/luadata
go test ./internal/config ./internal/exec ./internal/app -run Lua
```

Os testes comparam candidatos e planos estáticos com TOML explícito para cada
grafia registrada. Também exercitam o lock v2 sem rede, o tratamento de
estratégias vazias e o catálogo. A execução dos métodos continua nos adapters
Go. As APIs de adapters externos e os builders dos protótipos históricos
continuam fora desta implementação.
