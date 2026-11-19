# Checkpoint de integração — depengine (18/11/2026)

## Objetivo

Consolidar as entregas anteriores em **um único delta cumulativo** sobre o
commit `7816f6921dce515ff36d4958a955d59eee7077dc`, antes de iniciar
arbitragem operacional de recursos globais da ADR-010. A entrega não contém
migração de formato persistido, commit Git ou ativação de admission no executor.

## Lacuna encontrada e corrigida nesta consolidação

As alterações de segurança do catálogo/importação originalmente entregues em
`depengine-security-completo.patch` não constavam nos project packs posteriores.
Foram integradas ao checkout atual e suas partes geradas foram reconciliadas
com a documentação CLI que já contém `--lock`:

- validação de integridade por distribuição, inclusive no lookup do catálogo;
- rejeição de `secret_ref` e referências correlatas em receitas compartilhadas;
- prévia com todas as origens declaradas;
- `import --expected-digest` como verificação de pin fornecido fora de banda;
- regressões e documentação do importador e da validação declarativa.

O checksum de uma receita **não** autentica seu publicador. O bloqueio de
referências a credenciais não constitui sandbox nem autorização granular.

## Frentes reunidas

| Frente | Estado nesta entrega |
| --- | --- |
| Segurança de receitas externas | Integrada e testada; modelos de confiança mais fortes seguem pendentes |
| `dep-q43`: locks por schema e transação por caminho | Código e testes presentes; issue segue aberta para cenários finais |
| `dep-xfg`: undo não ressuscita registros e bloqueia snapshots incompatíveis | Mitigação presente; não constitui ownership por projeto |
| `dep-fv6`: observação HTTP, identidade por checksum e destinos físicos | Mitigações presentes; nem todo adaptador fornece prova equivalente |
| `dep-vd0`: claims e efeitos prospectivos | Modelos puros com testes; **não** operam admission nem persistência no executor |
| ADR-010 | **Proposed**; a matriz de invariantes continua sendo plano, não prova de enforcement |

## Invariantes de escopo

1. Não atribuir ownership de instalações legadas a partir de `State.SchemaPath`.
2. Não interpretar `Observation.Resources` ou `ProspectiveTarget` como write-set exaustivo.
3. `unknown` não equivale a recurso independente/ausente.
4. Não anunciar conflitos globais resolvidos: ainda faltam ledger persistido,
   host transaction, integração batch/fallback/upgrade/remove/undo e migração.
5. Manter a separação entre schema/lock portáveis e estado físico do host.

## Verificações no conjunto integrado

- `go build ./...`: passou (Go 1.27.4, dependências vendor/offline).
- `go vet ./...`: passou.
- `go test ./internal/app -run 'Test(CLIDocs|Import|Catalog)' -count=1`: passou.
- `UPDATE_CLI_DOCS=1 go test ./internal/app -run '^TestCLIDocsGolden$'`:
  regenerou referências CLI; o teste subsequente passou.
- `go test -race ./... -count=1`: **passou com exit code 0**.
- `git diff --check` (root e dev-notes): passou.
- `gofmt -l` dos arquivos Go modificados e criados: nenhum resultado.

Não foram executadas instalações reais em múltiplas distribuições nem o
`docker compose` de integração; o baseline aqui é Linux em execução hermética.

## Decisão de entrega

Produzir um `project-pack changes --strict` **cumulativo**, que possa ser
aplicado em uma única operação sobre o commit base. Não reaplicar os patches
antigos sobre ele: a consolidação já os incorpora. O arquivo incremental
anterior não é pré-requisito para a entrega cumulativa.

A integração é um **checkpoint de revisão**, não uma aprovação da ADR-010
para ativar regras de ownership no executor. Issues de desenho e segurança
permanecem abertas.

## Verificação de reconstituição do delta

A aplicação cumulativa foi conferida sobre uma restauração limpa do project
pack original: 56 caminhos modificados no worktree principal e 10 no worktree
`dev-notes` correspondiam byte a byte à origem consolidada, antes da nota
final nesta ADR. O registro `dep-qnl` foi fechado no `br`. Ao reproduzir a
checagem, foi necessário ajustar somente o `core.worktree` **local** do
worktree restaurado `.dev`, pois o arquivo original não preserva esse override
após a restauração; nenhum arquivo de produção foi alterado por esse ajuste.

A validação integrada não cria commits nem habilita novos gates de execução.
O pacote cumulativo é a unidade de entrega; evitar reaplicar os patches e
arquivos incrementais anteriores sobre a mesma árvore.
