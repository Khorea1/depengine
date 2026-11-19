# Verificação de integração do checkpoint consolidado — 2026-11-18

**Escopo:** revisão dos contratos mais recentes antes de avançar a ADR-010. Base: snapshot `7816f69` + aplicação cumulativa do project pack de consolidação `changes-009.tar.gz`. Nenhuma mudança de formato de estado, lock ou contrato `AdapterV2` nesta revisão.

## Fontes e método

- Instruções: `AGENTS.md` e `.project-pack/AGENT-RUNTIME.md`.
- Navegação estrutural: `tilth DescribeProspectiveEffects --scope internal/`, AST search de chamadas de `DescribeProspectiveEffects` e `PlanInstallationClaim` com `ast-grep`, além de inspeção direta das implementações.
- Código: `internal/plan/effects.go`, `internal/httpdownload/prospective_effects.go`, `internal/state/claims.go`, `internal/exec/{execute,attempt,batch}.go`, `internal/app/{remove,undo,install}.go`, `internal/lock/transaction.go`.
- Contratos: `docs/design/adr-010-global-resource-effects-and-claims.md`, `.dev/plans/plan-global-resource-effects-and-claims.md`, ADR-002/005/007.

## Matriz de integração verificada

| Fronteira | Evidência | Conclusão |
| --- | --- | --- |
| Segurança de import/catálogo | Testes de `--expected-digest` e bloqueio de referências de credenciais no catálogo | Controles presentes e regressões focadas verdes; não prova autenticidade do publicador. |
| Locks de schemas | `internal/lock/transaction.go`, testes de locks independentes e frozen | Cada arquivo de lock tem transação própria; **não** existe transação host-global entre schemas. |
| Observação HTTP | `observe_integrity.go`, testes de identidade e destinos inacessíveis | Há verificações para bytes brutos conhecidos; arquivos compactados/instaladores e localização via PATH continuam com limites. |
| Efeitos prospectivos | `plan.DescribeProspectiveEffects`, `HTTPAdapter.DescribeProspectiveEffects` | São dados **não executáveis**, não autorizações; `unknown` é preservado mesmo com alvo parcial conhecido. |
| Claims | `state.PlanInstallationClaim`; buscas AST de chamados | Protótipo puro, ainda sem chamadas no executor/CLI, sem estado persistido ou ownership concedido. |
| Execução | `attemptMethod` e `batchNativeInstall` usam caminhos distintos | Futuro gate precisa proteger **ambos**, fallback, preinstall, upgrade, remoção, undo e recuperação. |
| Remoção global | `app/remove.go` e `app/undo.go` | Bloqueios recentes em `undo` são mitigações; persistência v5 não representa reivindicações independentes por projeto. |

## Desvio reproduzido e corrigido nesta revisão

`DescribeProspectiveEffects(plan, TransitionRemove)` enumerava fases próprias da instalação (pré-requisitos, fontes, downloads, preparação, operações) quando o plano continha esses campos. Isso não modificava o host, mas produziria um envelope enganoso para futuros consumidores.

O teste `TestEffectEnvelopeRemoveDoesNotInheritInstallPhases` falhou **antes** da correção (11 etapas em vez das duas esperadas). Depois da correção, a enumeração de `remove` inclui apenas seus hooks declarados e `primary_remove`, mantendo classificação `unknown`. A ação opaca representa efeitos que ainda não foram modelados, inclusive limpeza de recursos, e **não** significa que o fluxo real de `remove` esteja completo nesse inventário.

**Atenção:** o uso de hooks declarados no envelope de `remove` é uma hipótese de modelagem do protótipo e não uma comprovação de que todos os caminhos de remoção da CLI executem esses hooks. Essa equivalência deve ser comprovada por testes de contrato antes de qualquer enforcement.

## Verificações executadas

- `go build ./...`: passou.
- `go vet ./...`: passou.
- `go test -race ./internal/plan ./internal/state ./internal/lock -count=1`: passou.
- `go test -race ./internal/app -run 'Test(NamedSchemasKeepIndependentFrozenLocks|ExplicitUpdateLockConsumedByFrozenInstall|FrozenMultiSchemaHTTPDoesNotRelabelWrongInstalledArtifact|FrozenHTTPOccupiedBinaryDoesNotDownload|FrozenHTTPUnknownDestinationDoesNotDownload|RunUndoRejectsExternalSchemaBeforeRemovalAndKeepsState|ImportRejectsCredentialReferencesInUntrustedRecipe|ImportExpectedDigestRequiresTrustedMatch)' -count=1`: passou.
- `go test -race ./internal/httpdownload -run 'TestHTTPProspectiveEffects|TestHTTPObserve' -count=1`: passou.
- Uma tentativa de suíte **completa** de `internal/httpdownload` com `-race` não terminou no limite do ambiente. Não é aprovação nem regressão demonstrada. Testes com gerenciadores reais/Docker não executados nesta revisão.

## Pendências / gate para próxima etapa

1. **Não ligar** a decisão de claims ao executor enquanto não existirem identidade host/namespace, sobreposição entre provedores e regra explícita para `unknown`/`bounded`.
2. Exigir testes de equivalência da enumeração de fases com execução real por transição. Em particular, efeitos de `remove`/`undo` sobre fontes e recursos persistidos não estão enumerados individualmente.
3. Implementar primeiro comparador puro de sobreposição com três resultados (`same`, `disjoint`, `unknown`), retornando `unknown` para tipos distintos sem evidência de não interseção. Não interpretar `ProspectiveTarget` como propriedade física ou prova de disjunção.
4. Cobrir lote nativo, fallback, preinstall, replacement-WAL e concorrência entre **locks diferentes** antes de criar bloqueios no caminho de mutação.
5. Manter `dep-vd0`, `dep-xfg` e `dep-1xv` abertos; esta etapa não entrega reivindicações globais operacionais.

**Veredito:** consolidação estrutural consistente nos testes direcionados. Uma incongruência de metadados entre transições foi corrigida; a fronteira principal de segurança (arbitragem global operacional) permanece intencionalmente **não implementada**.
