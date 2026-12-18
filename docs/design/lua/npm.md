# Adapter npm externo em Lua

O CLI aceita [adapters/npm.lua](../../../adapters/npm.lua) para o método
`npm`. A seleção vale para o processo inteiro, inclusive `update`,
`install`, `upgrade` e `remove`. O padrão continua sendo o adapter Go.
O mesmo projeto TOML ou Lua e o mesmo lock v2 servem para ambos.

## Reproduzir com npm real

Em Linux com Go, Python 3.11+, Node.js e npm, execute na raiz do repositório.
Os dois últimos cenários também usam `ps` do procps.

```sh
go build -o depengine .
python3 tests/platform/npm-recovery.py ./depengine --compare-lua
python3 tests/platform/npm-recovery.py ./depengine --compare-lua --interrupt
python3 tests/platform/npm-recovery.py ./depengine --compare-lua --replace
```

O teste usa um registro HTTP em loopback, um pacote com `postinstall` e
diretórios temporários para HOME, prefixo npm, cache e estado. Cada execução
começa com o adapter Go e repete o cenário com o arquivo Lua do checkout.
O teste compara a entrada npm do lock e os efeitos reais do script.

- O primeiro cenário provoca uma falha após o primeiro efeito, verifica o
  registro da tentativa e impede fallback para HTTP. Depois da recuperação,
  verifica a repetição idempotente, a remoção e o replay cruzado. O outro
  adapter reinstala o pacote ausente com os mesmos bytes do lock congelado.
  O adapter original remove essa instalação. O teste também recusa um hook
  de projeto sem autorização e preserva uma instalação externa.
- `--interrupt` mata o CLI durante o script e verifica a recuperação.
- `--replace` interrompe uma troca de versão, provoca outra falha e
  verifica o journal, o novo alvo e a remoção final.

## Usar em um projeto

Revise a origem do arquivo e fixe o SHA-256 aprovado fora do projeto. Este
exemplo usa os bytes da primeira versão do adapter nesta PR. Execute o bloco
a partir da raiz do checkout, indicando o caminho do seu projeto.

```sh
(
  export DEPENGINE_LUA_ADAPTER="$PWD/adapters/npm.lua"
  export DEPENGINE_LUA_ADAPTER_SHA256="sha256:61e0f0c3c4cd6b03eed5b00f5aff4e415511e72d4fdeb149ea62a6bdf3c6a5fa"
  ./depengine install --schema /caminho/do/projeto/schema.toml --dry-run
)
```

Um projeto mínimo pode declarar uma versão exata.

```toml
schema_version = 1
[tools]
typescript = { npm = { pkg = "typescript", version = "5.9.2" } }
```

Retire `--dry-run` para instalar globalmente no prefixo do npm. Mantenha
as duas variáveis nas invocações que devem usar Lua. Sem ambas, o CLI usa Go.
Definir apenas uma, usar um caminho relativo, um link simbólico como arquivo
final, um digest divergente ou um descritor inválido impede a inicialização.
O digest fixa o código para cada invocação e fica fora do lock de pacotes.
O projeto, o manifesto e o catálogo não escolhem o arquivo executado.

## Contrato experimental da API 1

O [carregador](../../../internal/luaadapter/program.go) conserva os bytes
verificados. Cada fase recebe um registro em `...` numa VM nova com as
[cotas do leitor](uso.md), sem bibliotecas, ambiente, filesystem ou runner.
O código devolve exatamente um registro. A ponte rejeita campos extras.

| Fase | Entrada além de `phase` | Resposta |
| --- | --- | --- |
| `describe` | nenhuma | `{ api = 1, kind = "npm" }` |
| `resolve` | `version`, `locked` | `version` compatível com o plano e o pin |
| `probe` | nenhuma | `argv` da listagem global completa |
| `observe` | `success`, `found`, `missing`, `version` | `presence` entre `present`, `absent`, `unknown` e `broken` |
| `install` | `pkg`, `inventory`, `version`, `registry` | `argv` com o pacote resolvido e `--allow-scripts` limitado à identidade instalada |
| `remove` | `inventory` | `argv` de remoção pelo nome instalado |

A [ponte npm](../../../internal/ecosystem/lua_npm.go) implementa
`AdapterV2` e `Versioner`. Go valida a captura e o JSON, identifica o alias,
reconhece o diagnóstico de pacote ausente e confere a conclusão do Lua.
Uma captura incompleta ou contraditória nunca prova ausência. O executor
mantém a autorização, o journal e a propriedade dos recursos. A permissão
de scripts do npm é independente de `--allow-arbitrary-code` para hooks do
projeto. A política local do npm continua valendo.

Por enquanto, o Go confere o vetor inteiro proposto pelo Lua contra o comando
permitido pelo método npm. Só o vetor aprovado chega a `run.Runner`. O
carregador é reutilizável, mas outro ecossistema ainda exige implementação
do contrato e dos limites no host. A API experimental cobre apenas npm.

## Verificar sem npm instalado

```sh
go test ./internal/luaadapter
go test ./internal/ecosystem -run 'Test(LuaNPM|NPMExactVersionObserve)'
go test ./tests/integration -run TestCLIExternalLuaNPM
```

Esses testes comparam planos e argumentos, inclusive aliases e registros
alternativos, e confrontam observações, erros e consultas de inventário.
O teste de CLI em POSIX altera a proposta de versão e atualiza o digest.
O binário precisa recusar a proposta antes de chamar o npm. Isso detecta
uma seleção que ignore o arquivo ou recorra silenciosamente ao adapter Go.
