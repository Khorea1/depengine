# Autoria do manifest — autoridade, composição e alternativas

Resposta à Sofia sobre precedência, escala de autoria e alternativas não
equivalentes, com as duas experiências pedidas antes dos adapters:
customizar receita de registro sem copiá-la e reutilizar uma família de
receitas com parâmetros. Grafias exploratórias, nada congelado.

## 1. Precedência: autoridade é proveniência, não localização

- Receita local vence a de registro pela identidade inteira, sem merge
  implícito de candidatos. Duas receitas locais concorrentes são erro;
  duas fontes remotas sem precedência configurada também.
- "Local" não pode significar "está neste arquivo": depends e manifest
  viraram convenção de organização, e um arquivo importado pode definir.
  O que decide é a **fonte configurada** (este usuário, este registro
  nomeado), registrada como proveniência de cada definição. Mover uma
  definição de arquivo não muda sua autoridade.
- Erro na receita vencedora não autoriza fallback para a descartada.
  A explicação de resolução mostra origem vencedora, fontes descartadas
  e por quê — sem isso, precedência vira comportamento invisível.
- Estender exige nomear a fonte base. `extend` sem fonte herdaria
  silenciosamente outra base se a precedência configurada mudasse.

## 2. Experiência A — customizar receita de registro sem copiar

```lua
-- registro configurado "comunidade" define ripgrep; quero só trocar o
-- nome nativo no apt e acrescentar um candidato, sem copiar a receita
extend("ripgrep", {
  from = "comunidade",
  native = { apt = "ripgrep-custom" },  -- sobrescreve só este mapeamento
  add = { cargo "ripgrep" },
})
want "ripgrep"
```

Contrato proposto, deliberadamente estreito:

- Operações são poucas e nomeadas: `add` candidato, sobrescrever
  mapeamento nativo por gerenciador, `drop` de mecanismo. Nada de patch
  arbitrário sobre a tabela da receita — patch genérico quebra em
  silêncio quando o registro muda a forma interna.
- Operação sobre alvo inexistente na base é erro, não no-op: se o
  registro remover o candidato `native`, meu `native = { apt = ... }`
  precisa falhar fechado na resolução, não virar decoração.
- A base é flutuante por padrão (acompanha o registro) ou pinada se o
  usuário pedir; nos dois casos lock e explicação registram qual versão
  da receita base foi estendida. Customização que herda mudança
  upstream sem registro no lock não é reproduzível.
- `extend` também não cria raiz: sem `want`, nada instala.

O que isto testa: se customização comum cabe em operações estreitas com
falha visível, ou se usuários vão precisar de patch genérico — nesse
caso, copiar a receita com proveniência declarada pode ser mais honesto
que uma linguagem de patch.

## 3. Experiência B — família de receitas com parâmetros

```lua
-- uma função Lua comum; nenhuma sintaxe nova do modelo
local function rust_tool(name, crate)
  define(name, { native(name), cargo(crate or name) })
end

rust_tool("ripgrep")
rust_tool("fd", "fd-find")
rust_tool("bat")
want { "ripgrep", "fd", "bat" }
```

- Reuso é poder da Lua, não recurso do DSL: a família é uma função do
  autor, e cada chamada é uma declaração sequencial comum.
- Por ser sequencial, detecção de duplicata continua funcionando:
  chamar `rust_tool("fd")` duas vezes é duas definições concorrentes da
  mesma identidade, e isso é erro diagnosticável em tempo de declaração.
- A expansão precisa ser inspecionável: a explicação de resolução mostra
  a receita expandida de `fd` e sua origem (a chamada), não só o nome da
  função. Geração na autoria, modelo normalizado explícito — o mesmo
  princípio dos buckets que expandem visível.
- Parâmetro que muda identidade (ex.: `node_major(24)` vs `node_major(22)`
  gerando `node24`/`node22`) é caso distinto de parâmetro que muda só a
  receita; o primeiro cria identidades novas e precisa aparecer como tal
  no plano, não como variante escondida de `node`.

## 4. Escala: tabela-mapa perde para declarações sequenciais

A grafia `return manifest { ripgrep = {...}, bat = {...} }` tem um
defeito que não é cosmético: chaves repetidas numa tabela Lua literal
são sobrescritas antes de qualquer validação. Mas acabamos de decidir
que duas definições locais concorrentes são erro — a tabela-mapa torna
esse erro indetectável na forma mais provável de ele acontecer (copiar
um bloco e esquecer de trocar a chave). Detectar exigiria lint sobre o
fonte, ou seja, um parser especial sobre uma linguagem que escolhemos
justamente por ser programável; e lint de fonte não alcança tabela
gerada por função.

Proposta: declarações sequenciais (`define`, chamadas de família) são a
forma canônica de autoria, porque cada declaração é um evento validável.
Tabela-mapa pode existir como formato de intercâmbio de registro, onde
duplicatas já foram resolvidas na origem — não como superfície primária
do usuário. Se `define` repetido doer no manifest real, a resposta é a
família parametrizada da experiência B, não um lote novo.

## 5. Alternativas não são equivalentes: três classes de candidato

Misturar no mesmo ranking mecanismos com efeitos diferentes esconde
decisões. Distinguir:

| Classe | Exemplo | Ownership | Remoção/upgrade |
|---|---|---|---|
| Instalar | `native`, `cargo` | do depengine/gerenciador | gerenciado |
| Obter artefato | `tarball`, `github` | do depengine | gerenciado |
| Satisfação externa | `path` | de ninguém aqui | não gerenciado |

- `path` não é candidato comum competindo por ordem: uma receita de
  registro contendo `path("/opt/homebrew/...")` não é conhecimento
  portátil, é fato desta máquina. Satisfação externa pertence à política
  do consumidor (depends/configuração local), que pode declarar "aceito
  um node existente que satisfaça o want"; a receita declara como obter.
  Exceção: definição pessoal local pode declarar `path`, porque ali
  autor e consumidor são a mesma pessoa — e mesmo assim a classe fica
  marcada como externa no plano.
- Satisfação externa exige verificação: existente mas versão errada não
  satisfaz; versão indeterminável é diagnóstico de incerteza, não
  sucesso. O lock registra o que foi observado (caminho, versão lida),
  sem fingir ownership.
- Elegibilidade e preferência são coisas distintas. Condições (`when`,
  capacidade de interpretar `match`, confiança) filtram candidatos;
  só então a ordem ranqueia os elegíveis. Ordem escrita na receita é
  recomendação do autor, substituível por política explícita do
  consumidor (`want(..., { prefer = "cargo" })` ou proibição de
  mecanismo), preservadas as restrições do `want`. Substituição aparece
  na explicação de resolução; empate sem critério declarado resolve por
  regra determinística documentada, nunca pela ordem em que registros
  foram consultados.

## Perguntas que ficam

1. `extend` com operações estreitas cobre a customização real, ou o
   primeiro caso sério já pede patch genérico?
2. Política do consumidor sobre mecanismo mora no `want`, num arquivo
   de política separado, ou nos dois com precedência declarada?
3. Satisfação externa aceita por política precisa de opt-in por
   ferramenta, ou um opt-in global com exceções é seguro o bastante?
