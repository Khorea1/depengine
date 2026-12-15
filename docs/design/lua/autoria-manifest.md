# Autoria do manifest — uma tabela, uma lista de estratégias

**Proposta de consolidação de Sião para a PR #189; leitor Lua não implementado.**
Esta revisão incorpora o [manifesto individual da Sofia](https://github.com/Khorea1/depengine/pull/189#issuecomment-7742447790)
e substitui os builders exploratórios deste documento. A [RFC 001](rfc-001.md)
continua definindo a fronteira adapter/core; os outros ensaios são histórico.

## Princípios de autoria

- O autor declara o conhecimento específico do software. Reuso local usa
  tabelas e funções Lua comuns; não exige builders, classes ou uma API de patch.
- Definir uma receita não a seleciona para instalação. A necessidade continua
  separada da receita; mudar o meio de obtenção não muda o nome pedido.
- Ordem e corpo de cada alternativa ficam no mesmo registro. Retirar uma
  estratégia exige uma edição, sem deixar nome ou corpo órfão em outra tabela.
- Identidade é estável; posição é preferência. Reordenar não renomeia candidatos.
- Omissão não inventa alternativas. Completar o nome de um candidato nativo
  explicitamente declarado é diferente de inserir um fallback não declarado.
- Campos desconhecidos e tipos inválidos são erros. O contrato registrado de
  cada método descreve seus parâmetros; o core não enumera novos ecossistemas.
- O plano mostra a expansão e a origem. A concisão da autoria não muda regras
  de integridade, autorização, ownership ou fallback após efeitos incertos.

## Forma mínima

```lua
return {
  name = "shfmt",
  strategies = {
    { method = "github", repo = "mvdan/sh",
      asset = "shfmt_{version}_{os_any}_{arch_any}" },
    { method = "go", pkg = "mvdan.cc/sh/v3/cmd/shfmt" },
  },
}
```

Fragmento para comparar autoria; não é receita multiplataforma validada.
Windows exige tratar o asset `.exe` e o opt-in `portable_executable` no
contrato adequado. Os placeholders acima conservam o significado do
[matcher atual](../../schema-reference.md#github-release-assets).

`name` e `strategies` são obrigatórios neste formato individual. A raiz retorna
dados; a avaliação não instala nem busca evidências. `strategies` é uma lista
densa de registros, com índices de 1 a N: buracos, chaves nomeadas e entradas
que não são tabelas são erros. Lista vazia é válida; campo omitido é erro,
não pedido de herança ou de fallback automático.

`method` nomeia um contrato registrado, como `github`, `go` ou `native`.
Não há um segundo discriminador obrigatório `prebuilt`/`go_module`, nem um
envelope `config` na autoria. Chaves comuns e parâmetros específicos têm
donos distintos no validador, mas compartilham o registro. Registro de método
externo ainda depende do corte A; esta proposta não o dá como implementado.

### Rótulos sem identidade por posição

Proponho a [regra revisada da Sofia](https://github.com/Khorea1/depengine/pull/189#issuecomment-7742466436):
unicidade de `(method, label)`, com ausência de label representando a identidade
sem rótulo. `label`, quando escrito, deve ser uma string não vazia, sem placeholders.
O [validador atual](../../../internal/config/explicit_candidates.go) rejeita
`label = ""`; o tradutor deve omitir o campo, não emitir uma string vazia.

| Autoria | Resultado proposto |
|---|---|
| Um `github` sem label | Válido. |
| Um `github` sem label e outro com `label = "mirror"` | Duas identidades distintas. |
| Dois `github` sem label, ou dois com o mesmo label | Erro, mesmo com configurações diferentes. |
| Inverter dois registros válidos | Muda a preferência; cada identidade conserva seu config. |

Exigir labels em todos os métodos repetidos permanece uma
[alternativa defendida pela Lene](https://github.com/Khorea1/depengine/pull/189#issuecomment-7742468857).
Minha escolha permite recomendar nomes por legibilidade sem tornar uma
restrição editorial uma incompatibilidade de identidade na migração.

## Tradução para o modelo atual

| Entrada Lua | Destino na representação explícita atual |
|---|---|
| `name` | Identidade da ferramenta na camada que recebe a receita. |
| `method` e `label` opcional | `kind` e `label` opcional do candidato. |
| Demais campos validados do registro | `config` do candidato, preservando escopo e presença. |
| `strategies`, na ordem escrita | `candidates` **e** `candidate_order` com as mesmas identidades. |
| `strategies = {}` | Ambas as listas vazias, com a presença da ordem fechada preservada. |
| `{ method = "native" }` | Candidato nativo explícito; completar `config.pkg = name` se omitido. |

Essa tradução é um alvo de integração, não um parser existente.
No [contrato explícito](../../schema-reference.md#explicit-candidates-and-closed-order),
`candidates` substitui integralmente a definição inferior com a mesma identidade;
outras definições do catálogo permanecem. `candidate_order` fecha a seleção:
somente as identidades listadas podem ser tentadas, naquela ordem. Portanto,
lista fechada não significa apagar fisicamente todas as definições inferiores.

O [baseline de br](../../../internal/config/br_candidate_order_baseline_test.go)
já distingue esses casos: Brew continua definido no catálogo, mas a ordem
fechada GitHub o exclui da seleção; ordem fechada vazia seleciona zero métodos.

**Fronteira ainda aberta: política herdada.** A receita real de
[shfmt](../../../recipes/shfmt.toml) declara `method_only`. O merge atual
preserva essa política quando a camada superior acrescenta `candidate_order`,
e a validação rejeita a combinação. O
[baseline de shfmt](../../../internal/config/shfmt_candidate_policy_baseline_test.go)
separa seleção fechada de documento válido. Emitir dois campos não basta para
afirmar integração com todo catálogo legado.

Proponho que a lista única substitua a política de alternativas da camada
inferior. A ponte precisa tratar essa substituição e sua proveniência
na normalização/merge; até lá, deve rejeitar a composição conflitante. Não
exigir `method_only = {}` ou outro campo de limpeza do autor: o parser TOML
também rejeita essas políticas juntas na mesma declaração, mesmo vazias.
Política do consumidor em camada superior não é revogada por esta proposta.

## Plataforma especializa uma estratégia: br

Transcrição do candidato GitHub do [exemplo de referência](../../../schema.example.toml):

```lua
return {
  name = "br",
  strategies = {
    {
      method = "github", repo = "Dicklesworthstone/beads_rust",
      asset = "br-{version}-{os_any}_{arch_any}.tar.gz",
      checksum = "sha256:auto", scope = "user", entrypoints = { br = "br" },
      distributions = {
        { when = { os = { "darwin" } } },
        { when = { os = { "linux" }, libc = { "glibc" }, is_android = false } },
        { when = { os = { "linux" }, libc = { "musl" }, is_android = false },
          asset = "br-{version}-{os_any}_musl_{arch_any}.tar.gz" },
        { when = { os = { "windows" }, arch = { "x86_64" } },
          asset = "br-{version}-{os_any}_{arch_any}.zip",
          entrypoints = { br = "br.exe" } },
      },
    },
  },
}
```

Mantêm-se as guardas de dados, inclusive `false`, e a política de checksum
vigente. Este fragmento seleciona somente GitHub; não afirma equivalência
com a composição legada que também selecionava Brew.

O [contrato de distributions](../../specs/github-distributions.md) é reutilizado:

- Campo omitido: candidato sem especialização. Lista presente vazia: erro.
- Lista presente não vazia: zero matches torna o método inaplicável; um
  especializa; vários são erro antes da rede. A ordem não desempata matches.
- `when` do método restringe cada distribuição por AND. Campos omitidos herdam
  a base; valores presentes substituem; `entrypoints` substitui o mapa inteiro.
- A lista é atômica entre camadas. Só variam os campos autorizados pelo contrato
  do método; não se introduz um sistema genérico de `overrides`.
- Nenhum asset encontrado na release é erro de resolução, distinto de nenhuma
  distribuição aplicável. Esta grafia não muda a política de fallback.

## Build fica na estratégia que o usa: Zsh

```lua
return {
  name = "zsh",
  strategies = {
    { method = "native" },
    {
      method = "from_source",
      source = { provider = "sourceforge", project = "zsh", path = "zsh",
        asset = "zsh-{version}.tar.xz" },
      mirrors = { "https://www.zsh.org/pub/" },
      signature = { type = "openpgp", suffix = ".asc" },
      requires = { tools = { "make" }, libs = { "ncurses" } },
      build = { { "./configure", "--prefix={prefix}" }, { "make", "-j{jobs}" } },
      install = { { "make", "install", "DESTDIR={staging}" } },
    },
  },
}
```

Fragmento da [proposta Zsh](https://github.com/Khorea1/depengine/pull/189#issuecomment-7707554555),
com compilador e confiança ainda por especificar; não é receita executável.
`from_source` é um contrato novo proposto, não alias de `git` nem método já
registrado. `source.provider` discrimina a fonte dentro desse contrato.
Requisitos de build, `env`, descoberta e assinatura pertencem à estratégia que
os usa. Se `native` for escolhido sem precisar avaliar a outra estratégia,
ela não pode provocar busca, resolução de compilador ou pedido de confiança.

Tag/versão de um provedor pertence ao método que a interpreta; não se assume
uma tag global válida para todos os meios de obtenção. `discover`, vínculo de
compilador, `known_signers` e variação por versão continuam contratos em aberto.
Nenhum é necessário para fixar a forma da raiz ou substituir esta lista.

## Limites da prova e da migração

O [A/B do Zsh](prototipos/zsh-estrategias-ab.lua) compara autoria e diagnostica
edições parciais/listas esparsas. Não lê TOML nem prova paridade com o planner.
Os [testes de candidatos explícitos](../../../internal/config/explicit_candidates_test.go)
oferecem o controle Go para identidade, ordem e substituição integral.

O [baseline de fzf](../../../internal/planner/fzf_lock_identity_baseline_test.go)
preserva métodos, ordem e pacote ao materializar o native inferido, mas muda
`Candidate.Explicit`; o lock anterior rejeita a intenção nova. Portanto,
igualdade de `(method, label)` e da ordem não basta para uma exportação fiel.
Autoria Lua nova é explícita. Um exportador que não preserve a origem legada
deve recusar a conversão com diagnóstico, sem inventar label nem campo público
de proveniência. O [migrate-preview atual](../../schema-reference.md#explicit-candidates-and-closed-order)
conserva o atalho legado quando precisa preservar a inferência.

A próxima prova do leitor Lua deve reutilizar esses controles: identidade e
config após reordenação, lista vazia versus omitida, composição com catálogo
e política herdada, distribuições e origem no lock. Esta consolidação fixa
uma proposta de autoria; não declara esses contratos adicionais implementados.
