# Depengine — modelo alvo Lua, revisão 2

## Objetivo

Uma engine programável, não uma DSL paralela a Lua. O autor declara intenção e conhecimento de instalação; Go normaliza, planeja, autoriza, executa e reconcilia. Esta revisão substitui a superfície pública do modelo alvo anterior, preservando suas garantias semânticas, salvo as mudanças explicitadas abaixo. Os dois arquivos Lua acompanham a proposta integralmente.

## Superfície pública

| Primitiva | Responsabilidade |
|---|---|
| `depends { ... }` | Intenção e política |
| `tool(nome, opções?)` | Identidade instalável |
| `native { nomes... }` | Lote de ferramentas nativas no depends |
| `group(nome, membros?)` | Nó coletivo, selecionável e referenciável |
| `edge(nome, condição)` | Requisito condicional |
| `manifest { ... }` | Conhecimento de instalação |
| `recipe(nome, opções)` | Candidatos e metadados |
| `native`, `npm`, `git`, `github`, etc. | Construtores de candidatos no manifest |
| `step`, `shell`, `hook`, `checksum`, `source`, `ownership` | Primitivas existentes de operação e integridade |

Cada arquivo tem ambiente privado com API nativa; não há necessidade de `require` ou namespace repetido. Construtores retornam dados, não executam efeitos. O retorno do arquivo é a raiz declarativa. `native` tem contrato específico ao tipo de arquivo, sem ambiguidade dentro dele. Campos desconhecidos e duplicatas são erros com diagnóstico de origem.

## Grupos: uma única abstração

```lua
group("image-dev-tools", {
  dependency_only = true,
  tool("gcc", { native = "gcc" }),
  tool("make", { native = "make" }),
  "image-libs"
})
```

`requires = { "image-dev-tools" }` é uma aresta normal para o grupo. O core percorre seus membros transitivamente, deduplica e detecta ciclos. Grupos podem conter referências a ferramentas ou grupos e declarações de ferramentas. Referências não criam nós implicitamente. Declarações internas continuam endereçáveis globalmente, sem prefixo automático. `dependency_only` retira o grupo das raízes padrão e é default apenas para ferramentas declaradas dentro dele; não altera ferramentas referenciadas. Seleção explícita continua permitida. Grupo vazio é marcador; grupo com `native` pode instalar a si mesmo. Falha de membro obrigatório propaga ao dependente. Grupos opcionais seguem as regras de arestas opcionais existentes, sem puxar membros novos por si só.

No caso nsxiv, os grupos common e image representam subconjuntos exatos dos requisitos anteriores. O grupo nsxiv-build original continua selecionável e contém os mesmos membros. Git e pkg-config específicos continuam explícitos; não se instala o grupo inteiro para todo build. A expansão conserva o conjunto de dependências de cada candidato; o spike deve verificar também ordem e diagnósticos.

## Receitas

```lua
recipe("fd", { mode = "extend", native { apt = "fd-find" }, cargo "fd-find" })
recipe("usql", { aur "usql", go "github.com/xo/usql" })
```

Por padrão a receita fecha o conjunto de candidatos. `mode = "extend"` soma candidatos; um candidato native nesse modo cria ou atualiza o nativo por gerenciador, preservando o nome anterior para os demais. Em receita fechada, native com mapa conserva a semântica do construtor original; native() referencia o nativo do depends. `ordered = true` exige receita fechada e torna a ordem da lista autoritativa. Tags e post_install ficam na própria tabela. Uma receita por identidade; receitas sem nó são ignoradas com diagnóstico por padrão. A preferência global continua sendo prefixo, não allowlist. Labels explícitos permanecem estáveis. Bundles python/node continuam expansões de dados.

## Composição e condições

Usar funções locais Lua antes de criar primitivas. Os helpers de Go archives e nsxiv no manifest substituem blocos repetidos sem matrix, profile, qualify ou dependencies. Manter por ora os predicados `when` e operadores do modelo anterior para não perder a árvore inspecionável; fatos desconhecidos devem propagar estado desconhecido inclusive sob negação, e somente verdadeiro torna elegível. Não adicionar uma segunda sintaxe de condições antes de testar a atual. Manter os kinds de artefato existentes nesta revisão; separar origem de instalação é hipótese futura, não requisito de migração.

## Garantias internas

Preservar o contrato anterior: avaliação pura e limitada, proveniência por declaração e expansão, lock materializado, requisitos duros e opcionais, autorização por operação, integridade e ownership do core, recuperação de mutação incerta e fallback apenas com prova de ausência de mutação. Necessidades derivadas não são permissões concedidas; isolamento obrigatório indisponível bloqueia. Build, shell e hooks permanecem gated. Checksum de mesma origem permanece TOFU; ausência de checksum é diagnosticada. Nenhuma mudança de URL, versão, hash, privilégio ou caminho de ownership foi pretendida.

## Extensibilidade e spike

O registro de construtores deve ser independente da implementação Go ou Lua. Incluir um adapter Lua externo (npm) no spike para demonstrar a simetria; não congelar sua API de hooks antes dos testes. Manter a comparação diferencial com os TOML e com o modelo Lua anterior, nos hosts previstos no documento original. Testar grupos aninhados, ciclos, seleção direta, membros compartilhados, ausência de instalação extra, precedência native, ordem de candidatos, labels, autorização e recuperação. Verificar limites do runtime, determinismo e ergonomia. Nenhum novo conceito específico de ecossistema no core. A API é experimental até passar esses testes.

## Decisões e limites desta revisão

Preferimos retorno declarativo em vez de registro global por efeitos, para preservar composição pura e reduzir estados implícitos. Mantemos `dependency_only`, `edge`, labels e álgebra de predicados; removemos builders encadeáveis, `extend/only/ordered` como funções separadas, `native_names` e namespaces obrigatórios. Não introduzimos novas camadas de agrupamento. Os arquivos são conversões de autoria, não implementação do runtime. Equivalência de planos ainda não demonstrada. As demais regras detalhadas do documento original continuam vigentes onde não substituídas explicitamente por esta revisão.
