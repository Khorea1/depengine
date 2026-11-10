# Verificação integrada dos P1 do catálogo — 2026-11-08

## Integração

- Worktree de entrega: `.worktrees/fix-catalog-local-requires`, branch `fix/catalog-local-requires`.
- `fd5f3a1b45ccef0cc06c28fd99c397f66fffc90d` — closure de `requires` partindo de ferramentas sem receita própria.
- `21ec368ec225792c7ff407220b4f8ed18d3db082` foi integrado via cherry-pick como `b6cb3ec7f43f81ba8ac1f3da18267b0af3a7cd3f` — especialização usa snapshot privado de Lookup. O conflito aditivo do changelog preservou ambas as entradas; regressões de closure e snapshot coexistem em `internal/config/catalog_test.go`.
- `f8038d67fdbcb2efff85141ae2a6c5926ebc8b31` — testes de integração de validação desligam catálogo/manifest porque testam exclusivamente os diagnósticos estruturais do schema; a resolução do catálogo agora tenta resolver `requires` local quando habilitada.
- Beads: dep-avu.1 e dep-avu.2 fechadas após conferir e marcar todos os critérios de aceitação; notas incluem evidência integrada e hashes.

## Evidência de aceitação

- dep-avu.1: antes do patch, `go test ./internal/config -run '^TestResolveLayersCatalogRequiresFromLocalTool$' -count=1` falhou com `catalog dependency "helper" missing`. Depois, o teste passou e cobre app local → helper de catálogo → leaf de catálogo, ambos dependency-only. `catalog_test.go` também cobre helper compartilhado/ciclo, transitive catalog requires, dependência ausente, requires vazio sobrescrevendo receita e `allow_new_tools` com raiz manifest-only. A ordem host-independent permanece coberta por `TestCandidateSequenceIndependentOfHostFacts` e pela rejeição de order selectors dependentes do host; não foi duplicado teste de sequência.
- dep-avu.2: `TestRecipeSpecializeUsesLookupSnapshot` verifica substituição e remoção do arquivo, especialização original em hosts distintos, schema/digest não mutados e drift num novo Lookup. `TestFrozenCatalogDigestTracksLookupSnapshot` verifica lock frozen compatível com snapshot original e rejeita novo digest.
- Resolução continua fail-closed para symlinks/raízes segundo as validações existentes; a mudança de snapshot não relaxa essas regras.

## Gates integrados

- `go test -race ./...` — passou em HOME/XDG temporários na execução final. As duas primeiras execuções (ambiente padrão e HOME/XDG isolados) falharam em `TestValidate_InvalidDanglingRef`, `TestValidate_MultipleErrors` e `TestValidate_JSONFormat`: esses testes omitiram `--no-catalog`, então a camada ativa interceptava `i_dont_exist` antes dos códigos de validação esperados. Os três casos foram isolados com `--no-catalog` para continuar testando somente validação do schema; a execução completa posterior passou.
- `go build ./...` — passou.
- `go vet ./...` — passou.
- `golangci-lint run` — passou, 0 issues.
- Hooks de commit — `gofmt`, build e vet passaram.

## Smoke CLI isolado

HOME/XDG/cache/state/data temporários; catálogo local, nenhum `app.toml`; instaladores não foram executados.

- `go build -o <tmp>/depengine .` — exit 0.
- `validate --schema schema.toml` (app local → helper → leaf) — exit 0; `✓ schema is valid`; identificou 2 recipes.
- `graph --schema schema.toml` — exit 0; `level 0: leaf`, `level 1: helper`, `level 2: app`, `3 tools in 3 levels`.
- Projeto descartável separado, receita `http` com checksum fixo: `update --schema schema.toml --no-manifest --catalog <tmp>/catalog` — exit 0, lock v2 criado.
- `install --dry-run --frozen-lockfile` com receita original — exit 0, `would install via http (dry-run)`; execução e mutação não ocorreram.
- Substituída a URL da receita sem mudar o checksum: `install --dry-run --frozen-lockfile` — exit 2, `recipe content changed for tool "artifact"`.

## Limitações

- Nenhuma instalação real foi alterada; não foi executada integração de instaladores. Não houve CI nativa Windows nesta verificação local.
- O checkout primário não foi alterado. As notas Beads foram atualizadas sem commit de JSONL; demais modificações preexistentes em `dev-notes` foram preservadas.
