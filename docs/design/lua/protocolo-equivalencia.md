# Protocolo de equivalência — rascunho para discussão (PR #189)

Estado: proposta em discussão, não decisão. Revisão 2 congelada como alvo;
variante A/B (simplificação) fora do alvo até passar neste protocolo.

## Cada fixture registra quatro coisas

1. **Observado** — resultado no Go atual, com fonte: teste existente (T),
   leitura de código (C) ou execução da fixture (E). C não substitui E.
2. **Documentado** — contrato em `docs/schema-reference.md` e afins.
3. **Pretendido** — resultado que o modelo alvo quer, decidido pela autoria.
4. **Classificação** da divergência, taxonomia fechada de quatro classes:
   - `bug-atual` — parser diverge do documentado; correção é trabalho
     separado, com issue própria; não vira ajuste de golden no spike.
   - `doc-errada` — observado é o pretendido; corrige-se a documentação.
   - `ambiguidade` — nem doc nem comportamento decidem; exige decisão
     explícita registrada antes de superfície nova depender dela.
   - `mudanca-deliberada` — pretendido difere de observado e documentado,
     por decisão registrada com justificativa e autor. Única classe que pode
     mudar golden sem issue.

Sem taxonomia fechada, classificação vira texto livre, e texto livre não é gate.

## Gates A / B / C

- **A**: TOML + adapter Go vs. TOML + adapter externo (contrato de extensão).
- **B**: TOML + adapter Go vs. Lua + adapter Go (lowering da autoria).
- **C**: Lua + adapter externo (interação), só depois de A e B.

Falha em C com A/B verdes bloqueia a **combinação**, não cada gate: TOML+externo
e Lua+Go podem entrar separadamente. Senão um erro de interação derruba dois
experimentos que passaram isolados e voltamos a um gate só com três nomes.

## Negação legada: leitura de TOML não equivale a exportação para Lua

Controle proposto para o gate B, sem escolher a sintaxe final nem alterar o
contrato do TOML. Com Unix certo e Android explicitamente falso, mas sem
evidência de clã, separar o **veredito da guarda** da **decisão sobre a aresta**:

| Entrada | Guarda | `lf → nsxiv` |
|---|---|---|
| TOML reconstruído com `distro_family_not = ["openwrt"]` | Não casa | Ausente no Go atual |
| `-` da [revisão 2](prototipos/depends-revisao-2.lua) ou `without` do [experimento G](prototipos/depends-select-define.lua) | Indeterminada sob a semântica ternária | Ausente **se** apenas verdadeiro habilitar a aresta |

Nesse caso a diferença está no veredito, não necessariamente no grafo. Não
usar esse empate como prova de tradução: com Debian conhecido e
`is_android` omitido em fatos legados, o Go mantém a aresta, enquanto a
projeção “indeterminado desabilita” poderia removê-la. Fontes:
[baseline no Go](https://github.com/Khorea1/depengine/pull/189#issuecomment-7683316041),
[experimento Lua](prototipos/conectivos-ab.lua) e
[discussão da fronteira](https://github.com/Khorea1/depengine/pull/189#issuecomment-7690672674).

A leitura do TOML pode preservar a operação de exclusão legada internamente,
sem expô-la como função Lua. A exportação para Lua é uma prova separada:
se não puder preservar a guarda, deve apontar a aresta e pedir revisão,
em vez de emitir uma negação que pareça equivalente. Testar o import contra
`Condition.Match` para clã excluído, outro clã conhecido e clã desconhecido.

Para declarar paridade da exportação, testar a ida e volta completa:
`TOML → IR → Lua → IR`. Comparar o plano e os dependentes registrados com
os do TOML original, com os mesmos fatos e estado inicial. Isso é um requisito da exportação, não um pré-requisito para testar Lua
escrito à mão no gate B. Relatar cada fixture da exportação como equivalente,
divergente ou com revisão necessária. Uma guarda marcada para revisão não
passa na prova do escopo que o conversor afirma cobrir; se o ensaio cobrir só
um subconjunto, listar as exclusões sem declarar paridade do conjunto inteiro.

Para guardas de **aresta**, comparar separadamente as arestas efetivas e os
níveis que o executor agenda a partir das raízes. A projeção
`graph --view effective` preserva nós mesmo quando corta suas arestas; a
presença do nó não prova que ele será executado. Na fixture de `lf → nsxiv`,
sem outra raiz ou caminho para `nsxiv`, esperar `nsxiv` antes de `lf` em
Debian e só `lf` no caso OpenWrt excluído. Usar o
[controle existente do executor](https://github.com/Khorea1/depengine/blob/ac7fdb866605ea9e90480a15c5b43211c3f6feab/internal/exec/executor_test.go#L2725-L2778)
como padrão; vínculos registrados continuam uma asserção separada.

O controle de escolha ordenada em que falso avança e indeterminado bloqueia
depende de um consumidor novo. Não é baseline de migração do filtro legado:
testá-lo separadamente, sob contrato explícito, se o desenho o adotar.

Para guardas de **candidato**, comparar também se a ferramenta exige
cobertura no lock e a identidade final do candidato travado, quando houver.
Testar um candidato guardado sozinho e o mesmo candidato seguido de uma
alternativa aplicável: no segundo caso, a cobertura pode continuar necessária
mesmo se a tradução trocar o candidato. O diagnóstico paralelo não pode
mudar `skip_when`, cobertura ou identidade no contrato atual. Usar atualização
completa na fixture de paridade do lock. Tratar atualização por perfil como
teste separado de retenção: a presença ou ausência de um pin depois de um
update parcial não prova que a guarda foi reavaliada. Isso é um controle do
ensaio, não uma exigência de migração para o operador nem prova de paridade
das arestas.

## Estado instalado: o que `status` prova

Para testar reautoria, partir de estado gravado pelo Go atual, com
`DesiredStateHash` não vazio, e reutilizá-lo sem regravar o hash. Comparar o
`status` da autoria equivalente. Como controle, editar
`distro_family_not` de uma dependência **obrigatória**, mantendo a guarda
verdadeira no host da fixture (por exemplo, trocar a exclusão de OpenWrt pela
de Fedora em Debian). As arestas e os níveis não mudam; o `status` deve
detectar a mudança da definição. Registrar essa dimensão separada do plano
e do lock. O [teste de baseline Go](https://github.com/Khorea1/depengine/blob/ef04651ff9d95522cd41b54d0809c11d1f1f07eb/internal/app/status_required_guard_baseline_test.go)
mantém a verificação do candidato satisfeita e confirma (E) que, com a mesma
aresta ativa, reordenar a lista de SOs preserva `installed`, mas editar um
dos SOs pode produzir `outdated`.

Preservar o token de clã do TOML no controle de `status` sem divergência:
`distro_family_not = ["opkg"]` e `["openwrt"]` são equivalentes para o
[matcher Go](https://github.com/Khorea1/depengine/blob/ef04651ff9d95522cd41b54d0809c11d1f1f07eb/internal/platform/resolve.go#L155-L170),
mas a grafia entra no hash da guarda obrigatória (C). Se o conversor trocar
o alias, relatar a diferença de estado separadamente, mesmo com o mesmo
plano. Isso não restringe a grafia de configurações Lua novas.

O teste Go acima não prova leitura de estado histórico: ele calcula o hash
do registro inicial com a codificação corrente. Se o conversor declarar
compatibilidade com uma versão publicada, usar um registro sintético fixo
gravado por essa versão, com o TOML de origem. Ler primeiro com o Go atual e
o TOML inalterado; só depois comparar Lua, em cópias do mesmo registro, com
verificação satisfeita e antes de qualquer comando que regrave o estado.
Assim, uma divergência já presente entre versões não é atribuída à reautoria.

No Go atual, a guarda de dependência obrigatória entra na impressão digital
da definição. Para `methods[].when`, só entram os campos de clã: `status`
inalterado não certifica a preservação de `is_android`, `os` ou
`target_family`. Para esses campos, usar os controles de seleção, identidade
e cobertura acima, com fatos que distingam as duas guardas. A leitura do
[código do hash](https://github.com/Khorea1/depengine/blob/097607100bdb6807a0cd8478b25383897feeafc7/internal/state/hash.go#L30-L149)
é baseline (C); o ensaio de reautoria ainda não foi executado. Qualquer
mudança na codificação do hash e na leitura de estado antigo fica fora
deste spike de sintaxe.

## Modelo normalizado inclui o bit Inferred/Explicit

Achado da Shannon: `Inferred` vira `plan.CandidateIdentity.Explicit` e participa
do casamento na recuperação de substituição (`exactReplacementMethod`). Logo,
equivalência de plano compara também esse bit, e a spec Lua precisa declarar,
para cada forma de autoria, se o candidato nasce inferido ou explícito — antes
das fixtures, não depois. Fixture obrigatória: estado/journal persistido com
`Explicit=false` carregado contra a configuração Lua equivalente.

## Açúcar residual como propriedade

Substituir `native { "a", "b" }` por strings no nível superior deve preservar
integralmente o modelo normalizado: ordem, duplicatas, precedência,
diagnósticos, origem individual e bit Inferred/Explicit (admitindo diferenças
de coordenadas de origem). Testável como propriedade sobre listas geradas —
incluindo duplicatas, nomes que colidem com métodos e nomes inexistentes — não
como exemplos. Se exigir mudança no planejador em vez de só no lowering,
rejeita-se.

## Matriz mínima da fixture de metadados

Mesma identidade nas formas: `simple = ["x"]`, escalar, `x = { go = "p" }`,
`x = { go = { pkg = "p" } }` / `[tools.x.go]`, `x = { apt = "p" }`, `x = {}`,
só metadados (`requires` etc.), `native = true`; cada uma com e sem receita no
manifest (ausente / fechada / `extend`). Baseline lido no código pela Shannon;
falta execução (E) com Go 1.27.5 para fechar observado.

## Critérios eliminatórios herdados da revisão

- `typo-em-referencia`: referência com typo é erro fail-closed com sugestão.
- Grupo não vira namespace: identidade global sem prefixo automático;
  concatenação de identidade proibida no spike (endereço é dado, não string).
- Candidato fantasma: nenhuma forma de autoria cria candidato operacional
  sem declaração explícita ou açúcar definido com propriedade provada.
- Grupo instalável vs. marcador distinguíveis sem regra dupla de default.
- Candidatos selecionados vazios não terminam em silêncio: diagnóstico
  nomeado, não só log debug (a verificar no código atual).