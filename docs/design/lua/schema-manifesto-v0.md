# Schema do manifesto individual — v0

**Estado: proposta consolidada para a PR #189; leitor Lua e bridge não implementados.**
Este documento fixa a forma que uma pessoa escreve para descrever **um software**
e as decisões da rodada de revisão: A, C, D e E aceitos, e B convergido com a
errata de `pkg_overrides`. A [autoria-manifest.md](autoria-manifest.md) registra
a consolidação anterior e os ensaios que levaram a esta forma. O `depends`,
grupos e contratos de novos métodos ficam fora deste corte.

## Forma

```lua
return {
  name = "fd",
  strategies = {
    {
      method = "native",
      pkg = "fd",
      pkg_overrides = { apt = "fd-find", emerge = "sys-apps/fd", winget = "sharkdp.fd" },
    },
    { method = "aur" },
    { method = "cargo", pkg = "fd-find" },
  },
}
```

| Onde | O que se pode escrever | Significado |
|---|---|---|
| Arquivo | Uma tabela retornada com exatamente `name` e `strategies`, ambos obrigatórios | Uma receita para uma ferramenta. Declará-la não a pede como dependência. |
| `name` | Texto não vazio | Nome pelo qual se pede a ferramenta. Pode diferir do pacote e do comando. |
| `strategies` | Lista ordenada de registros, sem lacunas | Só as alternativas escritas, em ordem de preferência. Omitir a lista é erro. `{}` declara que a receita não oferece alternativa. |
| `method` | Nome obrigatório de um método registrado | Define o vocabulário aceito naquele registro. A grafia escolhida faz parte da identidade; um alias não é reescrito para o nome canônico. |
| `label` | Texto opcional não vazio, sem placeholders | Dentro da receita, cada par de método e rótulo é único. Por método, no máximo um registro sem rótulo. A posição só muda a preferência. |
| `when` | Condição opcional, não vazia | Restringe apenas o registro que a contém. Entre campos vale **e**; dentro de uma lista de valores vale **ou**. Omitir `when` não acrescenta uma condição de autoria: quando o método tem uma condição padrão, ela vale na ausência de `when`. Uma condição escrita substitui a condição padrão, não se soma a ela. |
| `requires` | Lista opcional de nomes de ferramentas | Requisitos exclusivos daquela alternativa. Remover o registro remove também esses requisitos. |
| Demais opções | Campos diretamente no registro, admitidos pelo método | Campo desconhecido ou sem suporte naquele método é erro. Uma opção comum mantém seu significado onde for aceita. |

Funções e variáveis locais podem construir os dados; o resultado tem o mesmo
significado que um literal equivalente. `nil` deixa o campo ausente. `false`,
`0` e `{}` são valores presentes. Cada campo define se admite o vazio. Não há
lista paralela de nomes, `config` obrigatório nem atalho de estratégia por
string.

## Pacotes (decisão B)

Em `native`, `aur`, `brew`, `cargo`, `pipx`, `uv`, `npm`, `pnpm`, `bun`, `gem`
e `snap`, omitir `pkg` significa usar o `name` da ferramenta. Escrever o nome
por extenso continua válido. `pkg = ""` é erro. A regra só completa uma
estratégia que o autor escolheu; não cria candidato nem método.

Em `native`, `pkg_overrides` é um mapa de gerenciador para pacote:

| O que se escreve | O que significa |
|---|---|
| Sem `pkg` nem `pkg_overrides` | Usa o `name` da ferramenta. |
| `pkg` sem mapa | Pacote geral para todos os gerenciadores. |
| `pkg` e mapa | O mapa dá as exceções ao pacote geral. |
| Só o mapa | A estratégia cobre apenas os gerenciadores listados. Mapa vazio nessa forma é erro. |

Chave de gerenciador desconhecida em `pkg_overrides` é erro em qualquer host,
não fallback para `pkg` ou `name`. O vocabulário é o dos gerenciadores
reconhecidos, não só o gerenciador local; `pkg` é chave válida no mapa mesmo
não sendo alias global de método. Uma chave válida continua válida ao ler a
receita em outro host.

Em `go`, `composer`, `flatpak` e `asdf`, `pkg` é obrigatório: o caminho,
identificador ou nome qualificado fica visível. Em `http`, `appimage` e
`github`, a origem do artefato continua explícita; nenhuma URL, repositório ou
nome de arquivo é deduzido de `name`.

O custo da omissão aparece ao renomear a ferramenta: para manter os mesmos
pacotes, escreva `pkg` explicitamente, como em `tldr` (`pkg = "tealdeer"` nos
dois métodos).

## Lista vazia (decisão C)

`strategies = {}` é uma receita válida e fecha a seleção com zero candidatos.
Não converte a ferramenta em grupo nem autoriza outro método. Omitir
`strategies` é erro, não pedido de herança ou fallback.

O significado para os consumidores ainda precisa de um motivo compartilhado
entre `why`, lock e execução: hoje o executor trata seleção vazia como
`StatusVirtual`, `why` identifica grupo virtual pela ausência de métodos
declarados e o caminho `--frozen` pula `LockToolApplies` quando `Tool.Methods`
está vazio. Uma ferramenta pedida como instalável deve reportar "sem estratégia
por decisão do manifesto", com origem em `CandidateOrder`, em vez de sucesso
virtual. Um grupo virtual com `requires` e sem métodos é o controle positivo.

## Plataforma e distribuições (decisão D)

`strategies` responde "quais alternativas aceito e em que ordem?".
`distributions` responde "qual arquivo desta mesma alternativa corresponde à
plataforma?". A segunda só aparece quando o método admite variação de artefato
(no v0, `github`).

- Omitir `distributions` usa a declaração comum. Se escrita, a lista precisa de
  pelo menos uma entrada, cada uma com `when`.
- A condição da estratégia vale em conjunto com a da entrada. Zero
  correspondências tornam a alternativa inaplicável; duas ou mais tornam a
  receita ambígua antes de qualquer chamada de rede. Mover Windows para o topo
  não lhe dá prioridade.
- A entrada herda os campos omitidos e pode substituir `asset`, `checksum`,
  `checksum_url`, `checksum_file_format`, `signature_url`, `binary`,
  `entrypoints`, `strip_components` e `extract_to`. Um mapa de comandos
  substitui o mapa inteiro. Mudar a origem ou os requisitos pede outra
  estratégia.
- **Checksum literal:** se a base fixa um checksum literal (por exemplo
  `sha256:<hex>`), uma entrada que declara `asset` precisa declarar também um
  checksum literal próprio. Pode repetir o mesmo digest se os dois nomes de
  arquivo apontarem para os mesmos bytes; não é preciso provar que os seletores
  são equivalentes. Se a entrada só declara `when`, herda os dois. Trocar o
  literal por `<algo>:auto` não passa como simples variação de arquivo. O caso
  `br`, com `sha256:auto` na própria base, mantém a política de integridade
  comum enquanto só o arquivo muda.
- Em `github`, `asset` aceita um modelo textual ou uma tabela com uma única
  chave `regex` de texto não vazio. Em `http`, quando houver `asset`, ele é
  textual. A regra de validação é a do Go atual, inclusive a âncora final do
  regex; não se cria uma terceira exceção na ponte.

## Dados retornados

O valor final é uma árvore de dados materializada e acíclica: tabelas sem
metatables em todos os níveis, valores dos tipos admitidos pelo schema, listas
densas e mapas com chaves válidas. Validar sem invocar metamétodos e rejeitar
com caminho preciso (`strategies[1]`, `strategies[1].when`, etc.) antes do
lowering.

- Compartilhar uma subtabela acíclica entre dois caminhos é permitido e não é
  ciclo. Cada ocorrência é interpretada conforme o campo de destino: a mesma
  tabela `{}` pode virar lista vazia em `requires` e mapa vazio em `arch_map`.
- A detecção de ciclo olha a pilha do caminho atual, não um conjunto global de
  tabelas vistas. Os limites de profundidade e tamanho contam os nós emitidos
  no IR depois da expansão, não apenas as tabelas Lua distintas; exceder o
  limite falha antes de entregar IR parcial.
- Para uma lista, validar índices de 1 a N, sem buracos nem chaves extras; para
  um mapa, validar as chaves admitidas pelo contrato. O operador `#` não prova
  densidade. Não converter número para string silenciosamente.
- Presença independe de o valor parecer vazio: `false`, `0` e `{}` continuam
  presentes; `nil` equivale a ausência e não expressa remoção de dados
  herdados. Assim `when.is_android = false`, `strip_components = 0` e
  `entrypoints = {}` substituem o valor base, enquanto `nil` ou campo omitido
  herdam.

Duplicata de chave dentro de um construtor Lua não é observável no valor final:
o manual trata `when = ...` como açúcar para `["when"] = ...` e a ordem das
atribuições repetidas é indefinida. A validação do valor retornado não promete
detectar essa duplicata. Para exemplos e receitas mantidos no repositório, um
lint de fonte separado deve acusar as duas ocorrências, inclusive uma de cada
grafia; uma atribuição posterior em instrução separada continua válida.

## Nomes reservados e propriedade

O registro é plano, sem envelope `config`. O core define o significado dos
nomes estruturais e transversais (`method`, `label`, `when`, `requires`,
`sources`, hooks, `distributions`, mapas de plataforma, referências de segredo
etc.) em um conjunto versionado; o contrato do método decide se o campo está
disponível. Um descritor externo não pode redefinir um nome do core com
semântica própria: `channel` pode ser opção do método `acme`, mas `requires` e
`secret_ref` não podem ser reivindicados como parâmetros arbitrários.

Reconhecer um nome reservado não concede acesso nem o torna disponível em todo
método. `secret_ref` continua tipado, fora de `Config`, e só é aceito onde o
contrato do método o habilita; a referência não concede permissão. Campo
desconhecido ou sem suporte gera erro com caminho.

## Lowering para o modelo Go

| Entrada Lua | Destino na representação explícita atual |
|---|---|
| `name` | Identidade da ferramenta na camada que recebe a receita. |
| `method` e `label` opcional | `kind` e `label` do candidato; a grafia de `method` é preservada. |
| Campos do core | Campos tipados existentes de `MethodCandidate`; não aparecem também em `Config`. |
| Demais campos validados | `Config` do candidato, preservando escopo e presença. |
| `strategies`, na ordem escrita | `candidates` **e** `candidate_order` com as mesmas identidades. |
| `strategies = {}` | Ambas as listas vazias, com a presença da ordem fechada preservada. |
| `native` sem `pkg` nem mapa | Completa `config.pkg = name` no candidato nativo explícito. |
| `native` só com mapa | Mantém o mapa sem inventar `pkg` geral. |
| `distributions` | Carregadas no contrato do método; sem sistema genérico de `overrides`. |

Candidatos produzidos pela autoria Lua são explícitos (`Explicit = true`), como
os de `candidates` no TOML. Materializar um candidato nativo que era inferido
no legado preserva métodos, ordem e pacote, mas muda `Candidate.Explicit`; o
lock anterior rejeita a intenção nova. Um exportador que não preserve a origem
legada deve recusar a conversão com diagnóstico, sem inventar label nem campo
público de proveniência.

## Limites e pendências

- Composição com catálogo legado: a lista única substitui a política de
  alternativas da camada inferior, mas o merge atual preserva `method_only`
  herdado e a validação rejeita a combinação com `candidate_order` (baseline de
  `shfmt`). A ponte precisa tratar essa substituição e sua proveniência; até
  lá, a composição conflitante deve ser rejeitada. Política do consumidor em
  camada superior não é revogada.
- Consumidores da lista vazia: motivo compartilhado entre `why`, lock e
  execução, incluindo `--frozen` v2, antes de liberar `install`.
- Fora do v0: `depends`, grupos e seleção; novos contratos de método
  (`from_source`, `git`, etc.); leitor Lua/sandbox; lint de fonte; distribuição
  e versionamento de adapters; paridade de plano/lock/status com o TOML.

## Fixtures sentinela

| Caso | Resultado esperado |
|---|---|
| `black` com `pipx` e `uv` sem `pkg` | Ambos completam `pkg = "black"`; ordem preservada. |
| `tldr` com `pkg = "tealdeer"` nos dois métodos | Nome explícito preservado. |
| `fd` nativo com `pkg = "fd"` e mapa; `golang` só com mapa | Mapa de `fd` é exceção; `golang` cobre só os gerenciadores listados. |
| `pkg_overrides = { pacamn = ... }` | Erro de chave desconhecida, mesmo em host não Arch. |
| `native` só com `pkg_overrides = {}` | Erro: estratégia nativa sem alvo. |
| `go` sem `pkg` | Erro: caminho obrigatório. |
| `{ method = "aur" }` sem `when`; `usql` com `when` explícito | `aur` mantém a condição padrão Arch; `when` escrito substitui o padrão. |
| `github` sem label + `github` com `label = "mirror"` | Duas identidades; inverter a ordem só muda preferência. |
| Dois registros com mesmo `(method, label)`; `label = ""` | Erro. |
| `strategies = {}` vs. `strategies` omitido | Lista fechada vazia presente vs. erro. |
| Mesma tabela `{}` em `requires` e `arch_map` | Lista vazia e mapa vazio, respectivamente. |
| `when.is_android = false`, `strip_components = 0`, `entrypoints = {}` | Valores presentes substituem a base; `nil`/omissão herdam. |
| Metatable com `__index`/`__pairs` ou ciclo | Erro com caminho, sem invocar metamétodo. |
| `asset = { regex = "..." }` em `github` e em `http` | Aceito em `github`; rejeitado em `http`; string aceita nos dois. |
| `nvim`: base com checksum literal, distribuição troca `asset` sem `checksum` | Erro; par `asset` + checksum literal aceito; entrada só com `when` herda ambos. |
| `br`: base com `sha256:auto`, distribuição troca `asset` | Aceito; política de integridade comum. |
| `acme` com `channel`; adapter redefine `requires`; `secret_ref` sem suporte | `channel` aceito; redefinição rejeitada no registro; `secret_ref` rejeitado no método sem suporte. |
