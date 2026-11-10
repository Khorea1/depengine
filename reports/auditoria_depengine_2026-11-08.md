# Auditoria arquitetural do depengine

**Data da análise:** 8 de novembro de 2026  
**Snapshot:** `depengine.bundle`, HEAD `52eef08d21d504a86fe6ece7bcb704be15e3038a` (4/11/2026).  
**Segundo insumo:** `issues(1).json`, export parcial com quatro issues do Beads.  
**Método:** leitura estática de Go, ADRs, documentação, testes e CI; análise de 220 commits recentes e consulta à documentação pública de bibliotecas Go. Nenhuma alteração ao código-fonte. **Limitação:** os testes não foram executados: o ambiente oferece Go 1.23.2 e o módulo exige Go >= 1.27.1; o download do toolchain não estava disponível. Portanto, bugs apontados são *hipóteses fundamentadas em leitura estática*, não reproduções dinâmicas.

## Síntese executiva

A arquitetura `config -> graph/planner/plan -> exec/adapters -> state/lock` está bem delimitada. `run.Runner`, `methodkind.Contract`, `plan.ResolvedInstallPlan`, lock v2 e os WALs de preparação/substituição são fronteiras valiosas. Há 58.769 linhas Go internas não teste e 82.787 linhas de testes internas, distribuídas em 45 diretórios de pacotes e 588 arquivos `.go` internos. Apenas três dependências Go diretas (`go-toml/v2`, Cobra e pflag); a complexidade dominante é de domínio, não de dependências.

**Decisão recomendada:** corrigir inconsistências de catálogo, preservar invariantes de identidade, depois fazer provas de conceito de bibliotecas pontuais. Não introduzir DSL, ORM, framework de DI ou substituição global do grafo. A maturidade do projeto depende mais de *contratos de transição* do que do número de bibliotecas.

## Achados verificáveis no snapshot

### A1. Descoberta inicial da closure de catálogo pode parar prematuramente (P1, leitura estática)

**Código:** `internal/config/catalog.go:402-503`, especialmente `if len(recipes) == 0 { break }` antes de percorrer `requires` efetivos. Quando `[tools.app]` é definido integralmente no schema, `app.toml` não existe no catálogo, e `app` requer `helper` que possui receita, a implementação não parece chegar a `Lookup("helper")`. O teste `TestResolveLayersTransitiveCatalogRequires` cobre apenas um `app.toml` existente, não a variante inteiramente definida no projeto. Contratos documentados de closure: `docs/design/adr-008-catalog-layer.md` e `docs/design/adr-009-catalog-layout.md`.

**Proposta:** calcular a fronteira inicial de `requires` em cima da configuração efetiva mesmo sem receitas catalogadas, com `visited`/`pending` por nome, e preservar a precedência de overrides. **Golden:** schema local `app` -> catálogo `helper` -> catálogo `leaf`; `app.requires=[]` remove essa closure; dependências ausentes geram erro; dependências locais permanecem locais; mesma sequência de candidatos em hosts distintos. Se a intenção do ADR era limitar o lookup apenas a dependências originadas em receitas do próprio catálogo, documentar explicitamente a distinção em vez de corrigir silenciosamente a semântica.

### A2. Digest de um snapshot e especialização de outro (P1, leitura estática)

**Código:** `internal/config/catalog.go:126-145,147-194`. `Lookup()` calcula `Digest` a partir de bytes lidos uma vez, porém `Recipe.Specialize()` chama `ParseRecipe(r.Path, facts)`, relendo o arquivo. Se houver edição concorrente entre essas operações, os bytes interpretados podem divergir dos bytes verificados pelo lock. Isso não demonstra ataque prático e o ADR-009 aceita o risco Lstat/open; é um intervalo adicional, evitável, no contrato identidade-conteúdo.

**Proposta:** adicionar `raw []byte` privado a `Recipe` e chamar `ParseRecipeBytes(r.Path, r.raw, facts)` na especialização; manter uma única validação de entrada ou validar de modo coerente antes/depois, com testes de substituição do arquivo após `Lookup`. Não fazer cache persistente sem medição.

### A3. WarnInertTool não tem transporte uniforme (P2, confirmado no fluxo estático)

**Código:** `internal/config/catalog.go:310-368`, `internal/app/helpers.go:121-184` e `internal/app/validate_check.go:140-147`. `ResolveLayers` produz `LayerResolution.Warnings`; `validate` os publica, `loadProject` não os encaminha. Comandos que utilizam o carregador principal podem omitir o alerta de ferramenta sem métodos/requires. **Proposta:** propagar warnings por `loadedProject`, com política de exibição independente do exit code; golden para `validate`, `why`, `install --dry-run`.

### A4. MSI usa chamadas Windows e decodificação manual de Registry (P2, risco estático)

**Código:** `internal/msi/registry_windows.go`. `registryString()` aloca `make([]byte, size)` e acessa `&buf[0]`; para valor de Registry com `size == 0`, há possibilidade de pânico. A rotina também recebe `valueType`, mas não valida o tipo de valor antes de interpretá-lo como UTF-16. `RegEnumKeyEx` usa buffer fixo de 256 elementos e não trata explicitamente nomes maiores. **Proposta:** substituir esta borda por `golang.org/x/sys/windows/registry`, com `GetStringValue`, `ReadSubKeyNames`, views WOW64 e fechamento explícito de handles. Testes Windows para valor vazio, tipo inesperado, nome grande e conflitos HKCU/HKLM.

### A5. OCI Distribution e desafios de autenticação próprios (P2, risco futuro)

**Código:** `internal/containerregistry/resolver.go` (339 linhas), `internal/containerref/ref.go` (138 linhas). O projeto implementa HEAD/GET de manifest, Bearer challenge, OAuth-like token exchange, parse de challenge, política TLS, redirecionamentos e hashing. Há testes de transporte seguro. **Proposta:** prova de conceito com `github.com/google/go-containerregistry/pkg/v1/remote` + `name` apenas para resolver digest; comparar integridade, host/repo, autenticação, limites de resposta, redirects, loopback-only HTTP, binário e dependências transitivas. Atenção: a política padrão do pacote `name` tolera HTTP em algumas redes privadas, enquanto depengine só o permite para loopback. Não aceitar mudança silenciosa.

### A6. Decodificadores XZ/Zstd exigem processos externos (P2, ergonomia e portabilidade)

**Código:** `internal/httpdownload/tar_reader.go`, `internal/httpdownload/extract.go`. A escrita do TAR já é confinada por `os.Root` e limitada por orçamento, mas `.tar.xz` e `.tar.zst` usam `xz` e `zstd` externos. **Proposta:** POC com `github.com/ulikunitz/xz` e `github.com/klauspost/compress/zstd`, somente para fornecer `io.Reader` ao extrator já existente. Para XZ definir limite de dicionário; para Zstd limitar janela/memória e concorrência; preservar cancelamento, trailing data e erro de checksum; medir CPU, RSS, tamanho do executável e suporte aos formatos atuais. Não substituir o extrator seguro nem habilitar formatos adicionais implicitamente.

## Bibliotecas candidatas

| Lib (Go Packages) | Onde aplicar | Benefício provável | Risco/condição | Ordem |
|---|---|---|---|---|
| [golang.org/x/sys/windows/registry](https://pkg.go.dev/golang.org/x/sys/windows/registry) | MSI Registry (`registry_windows.go`) | Remove ponteiros/UTF-16/enumeração manual | Testar visibilidade WOW64, valores vazios, tipos | P1-P2; melhor primeiro experimento |
| [github.com/google/go-containerregistry](https://pkg.go.dev/github.com/google/go-containerregistry/pkg/v1/remote) | `containerregistry` e `containerref` | Evita manter autenticação OCI customizada | Pode ampliar dependências e alterar política de HTTP | P2; POC antes de adotar |
| [github.com/klauspost/compress/zstd](https://pkg.go.dev/github.com/klauspost/compress/zstd) | `.tar.zst` | Remove dependência no executável zstd | Memória, tamanho e CPU; limites explícitos | P2 |
| [github.com/ulikunitz/xz](https://pkg.go.dev/github.com/ulikunitz/xz) | `.tar.xz` | Remove dependência no executável xz | Suporte restrito a filtros; limite de dicionário | P2 |
| [github.com/gofrs/flock](https://pkg.go.dev/github.com/gofrs/flock) | `state/lock_unix.go`, `lock_windows.go` | Possível eliminação de código de locking por SO | Preservar permissão 0600, shared/exclusive e cancelamento | P2 condicional |
| [github.com/google/go-cmp/cmp](https://pkg.go.dev/github.com/google/go-cmp/cmp) | Testes de lock/plan/state/proveniência | Diffs precisos em estruturas profundas | Test-only; sem impacto no binário | P2 baixo risco |
| [golang.org/x/sync/singleflight](https://pkg.go.dev/golang.org/x/sync/singleflight) | `ghrelease.Resolver` | Deduplicar GETs simultâneos para mesma release | Chave deve distinguir contexto de credenciais; cancelamento | P3; medir antes |
| [github.com/Masterminds/semver/v3](https://pkg.go.dev/github.com/Masterminds/semver/v3) | Apenas ordenação/constraints de tags SemVer explícitas | Simplifica parser de SemVer real | Não usar para dpkg/rpm, distro ou comparação arbitrária | P3 condicional |

### Bibliotecas que NÃO adotaria agora

- `gonum/graph`: a necessidade de grafo tipado, edges de scheduling/activation e ordem de candidatos é particular; o algoritmo topológico já foi otimizado com fronteira de grau zero (`e935bf4`). Só trocar com benchmark e goldens.
- `go-git`: os adapters já dependem de semântica do CLI Git. Migração completa pode aumentar superfície de compatibilidade, submodules, credential helpers e complexidade.
- `go-github`: `ghrelease` usa pequena parte da API e uma política própria de credenciais. Avaliar apenas se a superfície crescer.
- Frameworks de DI, ORMs, DSLs, motor genérico de workflow: não há gargalo que justifique acrescentar nova semântica sobre o próprio WAL.
- Novo parser TOML para resolver desempenho do catálogo: o custo extremo de tabela única já foi eliminado por lookup um arquivo/nome; trocar parser agora seria um desvio.

## Histórico e risco de regressões

A amostra inspecionada tem 220 commits recentes (sem merges). Frequência de referências a arquivos por pacote na amostra: `app` 262, `exec` 236, `httpdownload` 147, `config` 111, `ecosystem` 98, `plan` 59, `state` 49, `lock` 42, `graph` 31. **Não são contagens de bugs:** incluem features, documentação e testes, e uma alteração pode tocar vários arquivos. Entretanto, os títulos recorrentes de fixes sinalizam temas persistentes:

1. **Identidade/lock/upgrade:** v1-v2, pin, source revision, artefato selecionado e drift. Risco previsto: uma nova dimensão de receita não fazer parte do resolved plan ou do lock. Mitigação: golden de identidade e testes metamórficos de mudança por campo.
2. **Preparação/rollback:** recuperação após crash, WAL, estado desconhecido e remoção de recursos compartilhados. Risco previsto: reexecução de hook ou destruição antes da escrita durável. Mitigação: matriz de falhas injetadas em cada fronteira persistência/mutação, testes de restart e propriedade de monotonicidade.
3. **HTTP/arquivos não confiáveis:** limites de download/expansão, TAR links, ownership e erro de retry. Risco previsto: nova extensão ou backend ignorar orçamento/`os.Root`. Mitigação: um só caminho de materialização seguro e conformance em todos os formatos.
4. **OS e package managers:** observação exata e ausência vs falha de consulta. Risco previsto: novo adapter tratar erro de probe como pacote ausente. Mitigação: contract tests `Present/Absent/Unknown/Broken`, scoped native identity e failure mode por distro.
5. **Proveniência/diagnósticos:** `why` e `graph` podem discordar do caminho de instalação se usarem seletores simplificados. Mitigação: paridade entre `validate`, `why`, `graph`, `update` e `install --dry-run` sobre o mesmo schema.

## Beads: estado e tratamento

O JSON contém só 4 issues: `dep-ixd` (open), `dep-ixd.9` (blocked), `dep-ixd.13` (open) e `dep-ixd.11` (in_progress). O arquivo **não** é todo o histórico de problemas; para tendências foi usado também o Git. A issue `dep-ixd.9` atualizada em 8/11 é posterior ao HEAD do bundle em 4/11; a revisão pode não refletir trabalho local posterior.

- **`dep-ixd` (P1):** fechar por critérios verificáveis, não pelo nome do épico. Lookup, digest e proveniência já existem. O que permanece pendente é corpus representativo, autoria canônica e provas de cobertura/invariância.
- **`dep-ixd.13` (P3):** prioridade operacional mais alta do que o rótulo sugere, pois bloqueia decisão de presets e threshold de candidatos. Construir corpus licenciado, versionado, sem dados pessoais, com métricas e golden. Começar com receitas inventadas verificáveis? Não contam como corpus real; separar fixtures de amostra licenciada.
- **`dep-ixd.9` (P2, blocked):** respeitar o bloqueio; não criar DSL ou presets sem corpus. Ferramentas simples de geração de TOML e validação de ambiguidade podem ser prototipadas sem fixar sintaxe nova.
- **`dep-ixd.11` (P3, in_progress):** `why` e `graph` ainda chamam `loadProject`, que parseia e valida o schema inteiro; catálogo lazy não torna o *schema do projeto* lazy. Separar custo de parse, layer resolution, validação, graph projection, selection e output antes de alterar comportamento. Uma `why` pontual precisa preservar validação global ou documentar seu novo escopo. Há otimização do sort já aplicada (`e935bf4`).

## Backlog proposto

1. **`catalog: descobrir closure a partir de ferramenta definida localmente`**. Teste de reprodução; ajuste de fronteira em `resolveCatalogLayer` conforme contrato; golden multihost.
2. **`catalog: especializar o mesmo snapshot cujo digest foi calculado`**. Guardar bytes imutáveis por lookup, paridade de hash com frozen lock e teste de edição concorrente.
3. **`app: propagar advertências da resolução a todos os diagnósticos`**. UX consistente, sem alterar códigos de saída sem deliberação.
4. **`windows/msi: remover decodificador Registry com unsafe`**. POC `x/sys/windows/registry`, CI nativo Windows, teste de tipos vazios e views WOW64.
5. **`contracttest: matrizes de transições crash x observação x ownership`**. Automatizar failpoints por etapa, exigir nenhuma duplicação ou destruição sem identidade confirmada.
6. **`registry: comparar resolver OCI próprio e go-containerregistry`**. POC medindo linhas retiradas, dependências e paridade de segurança.
7. **`extract: estudar decodificação XZ/Zstd nativa`**. POC com orçamento e benchmark, sem alteração da policy do materializador.
8. **`catalog: corpus real e licenciado + script de métricas`**. Desbloqueia presets, warnings e discussão de combinatória.
9. **`why/graph: benchmark por fase e seleção parcial sem afrouxar validação`**. Medir 100/1.000/5.000, corrigir apenas custos evitáveis.
10. **`metadata: derivar schema, docs e contract tests do methodkind.Contract`**. Há geração parcial (`internal/config/jsonschema.go`); revisar redundâncias reais antes de adicionar outro gerador.

## Protocolo de aceitação de bibliotecas

Cada POC deve apresentar: linhas e branches removidos, tamanho do binário estático antes/depois, contagem de dependências transitivas, CPU/alocações, compatibilidade de Go e licença, integração com `run.Runner`/`os.Root`, comportamento de timeout/cancelamento, redaction, suporte nos SOs de CI, golden de outputs e invariância de identidade do lock. Adoção só quando o benefício compensa o custo de atualização e o risco de alterar um contrato observável.

## Referências locais e externas

- `docs/architecture.md`, `docs/design/adr-001..009`, `docs/adapter-authoring.md`, `docs/research/go-native-design.md`.
- `internal/config/catalog.go`, `catalog_test.go`, `catalog_intent_test.go`; `internal/app/helpers.go`, `validate_check.go`, `graph_why.go`; `internal/containerregistry/resolver.go`; `internal/httpdownload/tar_reader.go`; `internal/msi/registry_windows.go`; `internal/state/lock_unix.go`, `lock_windows.go`.
- [Go Packages: x/sys/windows/registry](https://pkg.go.dev/golang.org/x/sys/windows/registry), [go-containerregistry/remote](https://pkg.go.dev/github.com/google/go-containerregistry/pkg/v1/remote), [compress/zstd](https://pkg.go.dev/github.com/klauspost/compress/zstd), [xz](https://pkg.go.dev/github.com/ulikunitz/xz), [flock](https://pkg.go.dev/github.com/gofrs/flock), [go-cmp](https://pkg.go.dev/github.com/google/go-cmp/cmp), [singleflight](https://pkg.go.dev/golang.org/x/sync/singleflight).
