# Plano consolidado — auditoria arquitetural de 2026-11-08

Estado integrado (2026-11-08): P1 dep-avu.1/.2 permanecem integrados; dep-avu.3, .5, .6, .7 e .8/.9/.10 foram fechadas após aceitação; dep-ixd.11 foi fechada com o assignee `mimo` preservado. Corpus dep-ixd.13 foi aceito e fechado. O épico permanece aberto por dep-avu.4 (aguarda runtime nativo Windows); dep-ixd.9 permanece bloqueada somente pela medição comparável de tempo humano de autoria antes/depois (os 0,03 s do gerador não substituem essa medida). Worktree de integração `/home/khorea/Projetos/depengine/.worktrees/fix-catalog-diagnostics-contracts`, branch `fix/catalog-diagnostics-contracts`, HEAD `69aa3949c0cb29ccf4a6cdaf4e37c857b71b6c26`; `go build ./...`, `go vet ./...`, `go test -race ./...` e `golangci-lint run` passaram. Sem push/PR/merge remoto. Checkout primário segue em `52eef08d21d504a86fe6ece7bcb704be15e3038a`; sua alteração preexistente `docs/schema-reference.md` foi preservada.
Épico de execução: **dep-avu**. Épico relacionado de catálogo: **dep-ixd**.

## Fontes e limites da análise

1. [Auditoria em arquivo](../reports/auditoria_depengine_2026-11-08.md), achados A1–A6, backlog e protocolo de aceitação.
2. Relatório arquitetural fornecido pelo mantenedor na conversa de 2026-11-08: diagnóstico, três achados de catálogo, bibliotecas, histórico, quatro issues e ordem recomendada.

Os textos derivam do mesmo bundle/HEAD `52eef08d21d504a86fe6ece7bcb704be15e3038a`; não são duas reproduções independentes. O checkout atual também está nesse commit, na branch `feat/recipe-catalog-layer`, inicialmente sem alterações de código. O worktree `dev-notes` já tinha alterações em `.beads/issues.jsonl` e o relatório não rastreado; preservar esse trabalho. Não criar outro banco Beads.

Registro histórico da etapa de planejamento, antes da execução: naquela etapa foram lidos código, contratos, testes, mapa arquitetural e backlog; não haviam sido executados testes, benchmarks ou reproduções, e A1–A4 eram achados estáticos ainda por reproduzir. A5–A6 eram oportunidades de redução de responsabilidade/portabilidade, não vulnerabilidades demonstradas. A indisponibilidade de Go descrita no relatório original não se aplicava a este ambiente: `go version` retornou `go1.27.3-X:nodwarf5`. O estado posterior dos P1 está registrado no topo e na seção de execução.

Não reutilizar como medições atuais as contagens de linhas, frequências de commits ou tempos do relatório. São evidência histórica do snapshot e não medem bugs nem priorizam sozinhas o trabalho.

## Decisões e invariantes

- Não reescrever o motor. Preservar Parse → Graph → Execute, `Executor`, `run.Runner`, elevação, `os.Root`, ownership, WALs e verificação fail-closed.
- Precedência catálogo < manifest < projeto; `allow_new_tools` continua exclusivo do manifest. Closure segue `requires` efetivos, não valores sobrescritos.
- Ordem dos candidatos e digest canônico de receita permanecem host-independent. `MethodsHash`, identidade concreta e `recipe_digest` são contratos distintos; não exigir que toda mudança altere os três.
- Lookup por nome, JSON Schema derivado de Contracts, pin/proveniência e otimização de SortGraph já existem. Não recriar trabalho das issues encerradas `dep-ixd.1`–`.8`, `.10`, `.12`, `.14` ou `dep-ua4`.
- Correções começam por reprodução e regressão; bibliotecas começam por POC comparativa. Uma POC pode terminar em rejeição fundamentada sem adicionar módulo a produção.
- Sem corpus licenciado, não criar DSL, presets, herança nem novos limites arbitrários de candidatos. Não publicar dotfiles pessoais sem autorização e licença.
- Não mudar validação global, códigos de saída, autenticação, transporte ou identidade silenciosamente para obter ganho de desempenho.

## Confronto com o repositório

| Fonte | Evidência atual | Consequência no plano |
|---|---|---|
| A1 — closure | `internal/config/catalog.go:402-500`: `len(recipes)==0` interrompe antes do merge e da leitura de requires | P1; reproduzir raiz inteiramente local sem receita própria. O teste transitivo existente parte de receita principal no catálogo |
| A2 — snapshot | `catalog.go:126-192`: Lookup usa bytes lidos; Specialize chama ParseRecipe(path, facts) | P1; mesmo snapshot para especialização e digest, sem cache persistente |
| A3 — warnings | `internal/app/helpers.go:148-182` descarta warnings de ResolveLayers; `validate_check.go:140-147` os incorpora | P2; transporte consistente, respeitando filtro por ferramenta, stdout JSON e `validate --strict` |
| A4 — Registry | `internal/msi/registry_windows.go:74-88` usa `buf[0]` e não valida valueType | P2; reprodução Windows e leitura tipada. Buffer fixo de nomes não prova defeito: verificar limites reais do Registry |
| A5 — OCI | Resolver próprio e testes HEAD/GET, Bearer, redirects e credenciais em `internal/containerregistry` | P2; POC preserva as políticas atuais, não presume segurança superior por trocar de biblioteca |
| A6 — codecs | `internal/httpdownload/tar_reader.go:18-26` escolhe xz/zstd externos; materialização é separada do leitor | P2; comparar apenas codecs, manter extrator confinado e budgets |
| Contratos | Já há probes por efeito em `internal/contracttest`, testes de identidade e recovery em `internal/exec` | Inventariar lacunas antes de acrescentar matrizes; não duplicar cobertura existente |
| Metadados | `internal/config/jsonschema.go:15-17` já gera schema a partir de Contracts | P3; investigar redundância real, não adicionar outro gerador por antecipação |
| Desempenho | BenchmarkWhyCommand cobre 100/1.000/5.000; BenchmarkGraphCommand cobre 1.000/5.000 | Reusar dep-ixd.11 e completar graph=100; separar fases antes de otimizar |

Contratos: `README.md`, `docs/architecture.md`, ADR-007, ADR-008 (especialmente precedência, resolução compartilhada e digest), ADR-009 e `docs/support-boundary.md`. O mapa de arquitetura é ponto de navegação, não substituto desses contratos.

## Fatias de execução

Os critérios operacionais completos e o próximo passo de cada fatia estão nas respectivas issues. Prioridade define ordem recomendada; só pré-requisitos reais são arestas bloqueantes.

### 1. Correções funcionais e integridade

| Issue | Prioridade | Resultado e aceitação central | Verificação planejada |
|---|---|---|---|
| **dep-avu.1** | P1 | App local sem app.toml descobre helper → leaf de catálogo; overrides vazios removem closure; compartilhamento, ausência, ciclos e manifest admitido mantêm semântica | Regressões em config/app e smoke validate/graph em HOME/XDG temporários |
| **dep-avu.2** | P1 | Lookup preserva snapshot privado; trocar/remover arquivo antes de Specialize não mistura digest antigo com conteúdo novo; novo lookup detecta drift | Teste determinístico de substituição, race config/lock/app e smoke Lookup → substituição → Specialize |
| **dep-avu.3** | P2 | Warnings de camada chegam aos consumidores sem duplicação; filtro inclui a própria ferramenta; JSON continua válido e política de exit existente é preservada | Smoke validate texto/JSON/strict, why e install --dry-run; regressões app/config |
| **dep-avu.4** | P2 | Registry vazio/tipo inesperado não causa panic/falso match; preservar HKCU/HKLM, WOW64, publisher/ProductCode e fechamento | Testes e smoke em Windows nativo com chave temporária; cross-compile não é prova de runtime |

`dep-avu.1` e `.2` tocam catalog.go: implementar sequencialmente ou em worktrees isoladas com integração explícita. Não inventar dependência funcional entre elas. `.3` compartilha app com dep-ixd.11: coordenar integração com o responsável existente.

### 2. Invariantes entre componentes

| Issue | Prioridade | Resultado e aceitação central | Verificação planejada |
|---|---|---|---|
| **dep-avu.5** | P2 | Matriz por campo conecta receita → plano → lock → estado → diagnóstico, com efeito esperado e controles sem drift falso | Race contracttest/plan/lock/exec/app e smoke update/why/graph/install --dry-run isolados |
| **dep-avu.6** | P2 | Matriz de preparação/substituição cobre interrupções antes/durante/depois da mutação e antes de commit; restart conserva ownership e bloqueia resultado ambíguo | Race exec/state/contracttest e smoke de interrupção/restart com processos e estado temporários |
| **dep-avu.7** | P2 | Conformidade Present/Absent/Unknown/Broken cobre lacunas por adapter; falha de consulta não vira ausência; só rastrear instalação verificada | Race contracttest/exec/native/ecosystem e replay nativo/contêiner aplicável |

`.5` depende de `.1`, `.2` e `.3`: sua comparação integrada pressupõe closure, snapshot e diagnósticos corrigidos. `.6` e `.7` não esperam as POCs. Não prometer exactly-once para efeitos externos não verificáveis; preservar o bloqueio seguro de hooks ambíguos e a identidade durável.

### 3. Simplificação nas bordas externas

| Issue | Prioridade | Experimento e veto de adoção | Verificação planejada |
|---|---|---|---|
| **dep-avu.8** | P2 | go-containerregistry remote.Head/Get/name contra resolver atual; veto se ampliar HTTP além de loopback, permitir downgrade, vazar credenciais ou perder limites/identidade | Servidores HTTP/TLS locais, HEAD/GET/Bearer/redirects, cancelamento; race e benchmark |
| **dep-avu.9** | P2 | ulikunitz/xz e klauspost/compress/zstd avaliados separadamente; veto se perder limites, formatos atuais, checksum/trailing data, cancelamento ou confinamento | Extração real temporária, arquivos bons/corrompidos/truncados e bombs limitadas; race, CPU/RSS/binário |
| **dep-avu.10** | P3 | Inventário fonte → consumidores revela duplicação real além do JSON Schema existente; simplificar apenas se comprovada ou registrar não-adoção | Testes methodkind/config/contracttest; geração determinística e validação do schema se houver mudança |

Cada POC compara antes/depois com mesma toolchain, plataforma, build flags e fixtures: linhas/branches removidos, módulos transitivos, licenças, vulnerabilidades (`govulncheck`), tamanho do binário `CGO_ENABLED=0`, CPU/alocações, RSS quando relevante, cancelamento/timeout, redaction, identidade e SOs da CI. Registrar comandos, versões, amostra e limitações em `.dev/reports/`.

Não há limiar numérico universal inventado pelo plano. Segurança/compatibilidade são requisitos eliminatórios; benefício de manutenção e custo de dependências devem ser demonstrados. Adoção aprovada gera tarefa concreta de cutover com callers/docs/testes e remoção do caminho antigo; não tratar POC como migração pronta nem manter dois resolvers em produção.

### 4. Ergonomia e desempenho — reaproveitar backlog

| Issue existente | Tratamento neste plano | Critério preservado |
|---|---|---|
| **dep-ixd.13** | Prioridade P3 → P2; corpus primeiro | Origem/licença, saneamento, amostra representativa, script e baseline enumerado × intenção+catálogo; recomendações sobre D3/presets fundamentadas |
| **dep-ixd.9** | Continuar blocked; depende do corpus | Só abstrações que eliminem repetição real, com TOML canônico, rejeição de ambiguidade, proveniência e comparação antes/depois |
| **dep-ixd.11** | Manter in_progress e assignee mimo | Perfis por parse, camadas, validação, projeção, seleção e output; 100/1.000/5.000; outputs/exit e validação global preservados |

Correção do grafo Beads: removida aresta `dep-ixd.13 depende de dep-ixd.9`; adicionada `dep-ixd.9 depende de dep-ixd.13`. O corpus pode comparar as formas já implementadas e recomendar decisões sem implementar presets. A medição posterior da nova abstração continua em `.9`, evitando dependência circular de aceitação.

O épico dep-avu tem relações `related` com essas issues, dep-ixd e dep-ua4; elas não foram reparentadas nem duplicadas. Não usar uma relação de acompanhamento como bloqueio: concluir uma POC não depende de terminar o corpus, e o corpus não depende de corrigir Registry.

## Recomendações condicionais, não adoções agendadas

- **gofrs/flock:** só abrir migração se auditoria/medição demonstrar benefício líquido; preservar 0600, locks shared/exclusive e cancelamento. Não substituir locks corretos para reduzir poucas linhas.
- **go-cmp:** avaliar oportunisticamente nas matrizes se diffs atuais dificultarem diagnóstico de estruturas; dependência apenas de teste, sem refatoração em massa por estilo.
- **singleflight:** primeiro comprovar duplicação concorrente em ghrelease; depois definir chave por credenciais e semântica de cancelamento individual. Sem evidência, não adicionar cache/deduplicação.
- **SemVer:** apenas se existir necessidade concreta de constraints/tags semânticas; nunca substituir comparação dpkg/rpm ou de versões arbitrárias.
- Não adotar agora Gonum, go-git, go-github, parser TOML alternativo, DSL, DI, ORM ou workflow genérico. Reabrir somente com problema atual e comparação de contratos/custos; não criar tarefas especulativas para instalar bibliotecas.

## Ordem, paralelismo e integração

1. Começar pelos P1 dep-avu.1 e dep-avu.2; depois diagnóstico `.3`. Reproduzir antes de corrigir.
2. Registry `.4`, corpus dep-ixd.13, medição dep-ixd.11 e inventários `.6`/`.7` podem avançar independentemente. Coordenar os arquivos compartilhados de exec/contracttest/app; uma fatia por worktree em trabalho concorrente.
3. `.5` roda após os três pré-requisitos registrados. POCs `.8`/`.9` são independentes em worktrees isoladas e não bloqueiam correções.
4. Metadados `.10` é menor prioridade. Autoria dep-ixd.9 só desbloqueia depois de cumprir corpus/licença/métricas.
5. Fechar cada issue por evidência de seus próprios critérios, não por número de testes ou conclusão de outra fase. O épico não fecha enquanto aceitação própria ou issues acompanhadas necessárias estiverem pendentes.

### Execução dos P1 — 2026-11-08

As etapas e critérios acima são o planejamento original. Execução posterior:

- `dep-avu.1`: concluída em `fd5f3a1`; reprodução pré-patch falhou para app local → helper de catálogo → leaf; após a correção, helper e leaf entram como dependências, não raízes. Cobertura existente de ausência, override vazio e ordem host-independent foi preservada; regressões novas cobrem raiz local, closure compartilhada/cíclica e manifest admitido por `allow_new_tools`.
- `dep-avu.2`: concluída e integrada de `21ec368` como `b6cb3ec`; `Recipe.Specialize` usa snapshot privado de `Lookup`. Testes determinísticos cobrem substituição/remoção, múltiplas especializações, digest e lock frozen.
- Gates integrados: `go test -race ./...` passou em HOME/XDG isolados; `go build ./...`, `go vet ./...` e `golangci-lint run` passaram. O primeiro race run isolado falhou em três testes de integração de validação porque não desativavam a camada de catálogo; os casos foram ajustados com `--no-catalog` para testar somente diagnósticos de schema. Reexecução completa passou.
- Smoke CLI: `validate` e `graph` em HOME/XDG temporários resolveram app → helper → leaf sem `app.toml` nem instalação; `install --dry-run --frozen-lockfile` aceitou o lock do snapshot original e rejeitou drift após alteração da receita, sem executar instalador.
- `dep-avu.3`, `.5`, `.6`, `.7` e POCs `.8`, `.9`, `.10` estão concluídas; `dep-avu.4` continua aberta aguardando runtime nativo Windows. `dep-ixd.13` fechada; `dep-ixd.11` fechada com assignee mimo; `dep-ixd.9` segue bloqueada somente pelo AC1 de tempo de autoria humana pré/pós ainda sem baseline comparável. Consulte Beads para o estado corrente e evidências finais abaixo.

Implementações devem atualizar docs/changelog aplicáveis e todos os callers, sem shims obsoletos. Antes da integração: `go build ./...`, `go vet ./...`, `go test -race ./...`, `golangci-lint run`, formatando apenas arquivos tocados. Testes focados e smoke do caminho alterado vêm antes; CI nativa é necessária para Windows. Instalação real alterada exige integração apropriada; usar comandos Docker Compose da CI, não assumir que um dry-run verifica instalação/recovery. Não afirmar que gates futuros já passaram.

## Registro e próximo passo

Beads central: `.dev/.beads`, descoberto por `br where --json`; exportação com `br sync --flush-only`. Não há commit/push automático. Preservar mudanças locais anteriores e não versionar SQLite/sidecars.

Após os P1, as issues autorizadas foram executadas em worktrees isoladas e integradas na branch descrita no estado atual. Próximos bloqueios reais: obter runtime Windows nativo para `dep-avu.4` e cumprir o critério residual de tempo humano de autoria de `dep-ixd.9` somente se houver baseline comparável observável. `dep-ixd.13` está fechada; 0,03 s é geração+verificação automatizada, não autoria.

Verificação deste entregável: conferir IDs/aceitação no banco e no JSONL exportado, ausência de ciclos, orientação corpus → presets e resultado de `br ready --json`. Isso verifica o plano e sua integração, não os defeitos do produto.

### Verificação do registro inicial — planejamento antes da execução (2026-11-08)

Os itens abaixo registram somente a conferência inicial do plano e do Beads, antes da implementação de dep-avu.1/.2; não descrevem o estado atual nem substituem a execução e verificação posteriores registradas acima.

- `br show`: épico + dez filhos novos + três issues reaproveitadas conferidos contra plano e JSONL (14 registros); todos os filhos têm critérios de aceitação e vínculo parent-child.
- `br dep cycles --json`: zero ciclos. Confirmadas as três dependências de dep-avu.5 e a orientação corpus antes de presets.
- `br ready --json`: dep-avu.1 e dep-avu.2 prontos; dep-ixd.13 agora pronto; dep-avu.5 e dep-ixd.9 não aparecem como prontos.
- `br sync --flush-only` concluído; `br sync --status --json`: healthy, dirty_count=0, 67 issues no banco/exportação e sem coverage drift. Exportação automática já havia persistido as mutações.
- Mantidos dep-ixd.9 blocked e dep-ixd.11 in_progress/assignee mimo. Nenhum teste de produto ou benchmark executado; nenhum commit/push realizado.
### Estado integrado — 2026-11-08

Worktree final: `/home/khorea/Projetos/depengine/.worktrees/fix-catalog-diagnostics-contracts`, branch `fix/catalog-diagnostics-contracts`, HEAD `69aa3949c0cb29ccf4a6cdaf4e37c857b71b6c26`. Commits finais desta integração incluem `484d551` (inventários/scoop/Flatpak), `b3ebd30` (alocação Flatpak e correções de lint), `69aa394` (fechamento seguro de arquivos do corpus), mais os commits focalizados anteriores e os commits MSI/performance integrados.

Verificação final após as últimas alterações: `go build ./...` PASS; `go vet ./...` PASS; `go test -race ./...` PASS; `golangci-lint run` PASS (0 issues). Smoke adicional `go run ./scripts` PASS: 7 arquivos de receita/267 linhas e 3 licenças separadas/70 linhas; projeções enumerada e catálogo resultam em 6 candidatos/6 condições `when` para as mesmas ferramentas e arquiteturas. Ver smokes CLI e limites específicos nos relatórios indexados em `../reports/README.md`.

Fechadas nesta integração após aceitação e gates: `dep-avu.5`, `.6`, `.7`, `dep-ixd.11` (assignee `mimo` preservado) e corpus `dep-ixd.13`; `dep-avu.3` já fora aceita/fechada. `dep-ixd.9` fica bloqueada apenas pelo critério AC1 ainda sem baseline humano comparável pré/pós-autoria; os 0,03 s observados são geração+verificação automatizada e não tempo humano. `dep-avu.4` continua aberta aguardando execução em Windows nativo. Outros estados permanecem no Beads central. O checkout primário não recebeu edição desta integração; seu WIP `docs/schema-reference.md` foi mantido. Nenhum push, PR ou merge remoto foi feito.
