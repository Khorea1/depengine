# Matriz de recovery e ownership — 2026-11-08

Snapshot: worktree `/home/khorea/Projetos/depengine/.worktrees/fix-catalog-diagnostics-contracts`, branch `fix/catalog-diagnostics-contracts`, base HEAD `f7f86242529dfb71177145a62b5e4b3f17ccfc4c`; current uncommitted recovery tests are in `internal/state/preparation_transaction_test.go:704-780` and `internal/exec/preparation_test.go:1281-1401`.

| Transição | Falha/estado persistido | Resultado após restart | Evidência |
|---|---|---|---|
| Preparation source-add WAL e install interrompido | `PreparationApplying` deixa o resultado source ambíguo; crash durante install deixa commit de preparação em andamento | State-only subprocess confirma persistência do WAL e `PreparationRecovery` bloqueia. Teste separado interrompe executor após install controlado e reinicia outro executor; observação controlada lê identidade `demo` do artefato temporário, recovery reconcilia commit e não reproduz install (contador append-only permanece uma entrada) | `internal/state/preparation_transaction_test.go:438-484,704-780`; `internal/exec/preparation_test.go:240-294` existente e `TestExecutorInstallCrashSubprocessRecoveryDoesNotReplayInstall`, linhas 1281-1401 |
| Preparation rollback: compensação pode ter começado sem confirmação | rollback WAL contém operação em voo | Bloqueia até evidência explícita; não finaliza por inferência | `internal/state/preparation_transaction_test.go:330-420` |
| Replacement antes/durante remoção | WAL `Removing`; remoção pode não ter ocorrido ou estar ambígua | Mantém estado anterior e transação; só retoma remoção com identidade/credenciais/observação válidas | `internal/exec/replacement_recovery_test.go:718-829`; boundaries de persistência em `internal/exec/replacement_save_boundaries_test.go:70-210` |
| Replacement após instalar, antes de hook pós-instalação | WAL guarda fase e estado verificado; hook tem resultado potencialmente ambíguo | Recupera hook sem reinstalar quando identidade confirmada; se hook consta Running, bloqueia replay | `internal/exec/replacement_recovery_test.go:663-715,994-1045` |
| Replacement WAL legado sem identidade de recurso ou drift da intent | identidade/ownership ausentes ou intent atual diverge | Falha fechado antes da mutação; não remove nem instala por suposição | `internal/exec/replacement_recovery_test.go:310-453`; WAL inválido/checksum: `internal/state/replacement_test.go:220-236` |
| Recursos compartilhados/ownership persistido | recovery precisa reconciliar recurso com estado de ferramentas | Claim de ownership usa recursos persistidos; remoção deve preservar dependentes/outros proprietários | `internal/exec/replacement_recovery_test.go:345-394`; propriedade de arquivo compactado: `internal/exec/archive_ownership_state_test.go:11-30`, `internal/state/archive_ownership_test.go` |

O state-only subprocess prova somente persistência do WAL `Applying` e decisão `RecoveryBlocked`, não que uma mutação externa ocorreu uma única vez. A recuperação de executor pode resolver alguns source-add com probe autoritativo do source manager (`internal/exec/preparation.go:709-736`); não generalizar isso para hooks nem outros efeitos sem verificação autoritativa. No teste de executor, adapter controlado lê o valor `demo` do artefato temporário e o reporta como identidade de pacote conhecida; processo #1 verifica estado `Committing` durável sem tool registrada e sai no callback de install após append; processo #2 observa essa identidade, finaliza a transação e não chama install novamente. Isto prova ausência de replay nesse limite de adapter controlado, não autoridade de inventário real nem exactly-once geral de efeitos externos.

Focos: `go test ./internal/state ./internal/exec -run 'TestPreparationCrashSubprocessPersistsAmbiguousMutation|TestExecutorInstallCrashSubprocessRecoveryDoesNotReplayInstall' -count=1` — PASS. Smoke executável throwaway: `go test -c -o /tmp/depengine-avu6-harness-ZnpZa2/exec.test ./internal/exec`; executado o binário diretamente uma vez com `DEPENGINE_EXEC_CRASH_MODE=interrupt`, outra com `...=restart` (dois processos separados, `XDG_STATE_HOME` e efeito sob `/tmp/depengine-avu6-harness-ZnpZa2`); resultado do efeito antes/depois: `demo\\n` / `demo\\n`, e a fase restart verificou estado reconciliado. Harness temporário removido após a prova. Não foram executados gates race/full; critérios da issue permanecem em progresso até revisão e gates integrados.

## Atualização incremental — 2026-11-17 (entrega 011)

A recuperação da substituição de uma versão **imóvel/pinada** tinha um bloqueio
nos estados `removal_planned` e `removing`: quando a versão anterior ainda
estava instalada, `Reconcile(old)` era `Satisfied`, mas
`Reconcile(desired)` era `Drifted`, não `Absent`. A ação pura
`ReplacementRecoveryFor` recusava retomar mesmo quando os dois probes
identificavam o mesmo pacote instalado. Agora o retry de remoção aceita o
`Drifted` desejado somente com pacote conhecido nas duas observações e
igualdade de todas as dimensões que ambas conhecem. `Unknown`, `Broken`,
inventários contraditórios, pacote sem identidade autoritativa e mudança
inesperada da versão anterior continuam a bloquear antes de qualquer mutação.

Cobertura nova: `internal/plan/replacement_test.go`
(`TestReplacementRecoveryFromDriftedDesired`) e
`internal/exec/replacement_drifted_recovery_test.go`
(`TestVersionedReplacementRecoveryAfterInterruption`) exercitam as fases
`planned`, `removing`, `removed`, `installing` e `installed`, incluindo
interrupção com remoção ainda não aplicada, remoção já aplicada, destino
já instalado e estado antigo sem versão concreta. Os testes usam adapter
controlado e estado/WAL em armazenamento temporário; não reproduzem
interrupção real de processos de package managers.

**Limite Snap identificado:** detectar `channel` como `Drifted` (entrega 010)
não significa que a transição seja executável. `ProjectLock` não consegue
produzir um destino imutável a partir de um canal Snap mutável;
`state.BeginReplacement` recusa o WAL antes de remover. Isso está coberto
por `TestSnapChannelReplacementRequiresImmutableTarget`. O fluxo real de
mudança de canal requer uma semântica operacional e de recovery própria,
por exemplo uma operação de `snap refresh --channel` com evidência de
estado observável; nenhuma implementação desse fluxo é afirmada aqui.

## Atualização incremental — 2026-11-17 (entrega 012)

O bloqueio de substituição com destino mutável ocorria tarde: hooks e
`method.requires` podiam executar antes de `BeginReplacement` rejeitar um
`ProjectLock` não imutável. A fase `gateUnpinnableReplacement` agora lê o
estado solicitado para intenções de canal antes de preparar fontes ou executar
hooks. Estados satisfeitos terminam cedo; divergência comprovada falha sem
iniciar substituição; inventário incerto não autoriza mutação. O mesmo
`RequireImmutable` é aplicado ao `TransitionUpgrade` genérico antes dos
hooks/pré-requisitos. Se a segunda observação detectar divergência após uma
preparação de fonte, a preparação é compensada antes do erro; falha de rollback
permanece explícita no diagnóstico.

Evidência: `internal/exec/replacement_preflight_test.go` e
`internal/ecosystem/snap_channel_verification_test.go`
(`TestSnapChannelDriftStopsBeforeAnyHostMutation`), mais a expectativa de
pré-requisito em `internal/exec/session_reuse_test.go`. São testes com runners
e adapters simulados. Essa mudança **não** implementa `snap switch` ou
`snap refresh`; o WAL de substituição continua exigindo destino imutável.
