# Matriz de observação dos adapters — 2026-11-08

Snapshot: worktree `/home/khorea/Projetos/depengine/.worktrees/fix-catalog-diagnostics-contracts`, branch `fix/catalog-diagnostics-contracts`. A matriz cruza os kinds canônicos (`internal/methodkind/methodkind.go:247-441`) com testes de adapter/executor observados. Ela não infere conformidade universal dos probes de `pipx`; em cada linha explicita reutilização, exclusão ou lacuna. `Present` é evidência do adapter; `Absent` exige evidência negativa completa segundo a ferramenta; `Unknown` representa consulta não disponível/ambígua; `Broken` representa consulta/inventário inválido quando o adapter distingue esse caso.

| Adapter(s) | Evidência específica de observação/identidade | Estados/falhas observados | Ciclo de execução/replay e limite |
|---|---|---|---|
| `native` | `internal/exec/native_adapter_v2_test.go`; `contracttest/runtime_coverage.go:40-46,67-71`; new executor replay `internal/contracttest/native_reconciliation_test.go:53-96` | Package query/identity; Debian-clan case controls `dpkg-query` target+sentinel inventory and requires installed status. | Native adapter Execute installs, observes, tracks and repeat Execute returns Already with one apt-get mutation. This is a Debian-clan probe, not evidence for every manager. No common native contract changed; other clans keep independent tests/gaps. |
| `winget` | `internal/exec/native_adapter_v2_test.go`, teste `TestNativeByManagerWingetV2VerifyFieldsChangeObservation`; runtime coverage `:69-71` | package/version/source e identidade observada para campos suportados. | Teste do adapter e policy de executor abaixo; sem alterações na implementação Windows. |
| `scoop`, `choco` | `internal/exec/win_test.go:532-584`; `internal/scoopruntime/runtime_test.go:13-41`; runtime coverage `runtime_coverage.go:40-46,67-71`; field support `internal/methodkind/methodkind.go:256-267` | Fixtures use manager-specific absent output (Scoop header `Name Version Source Updated`; Chocolatey exact-query empty result), process-failed/completed-nonzero Unknown, target-malformed Broken, and malformed unrelated rows (Scoop query Unknown, Chocolatey Broken). Scoop distinguishes absent header from malformed rows; Chocolatey complete no-match is Absent. | Controlled runner behavior per CLI, not real Windows host lifecycle. Chocolatey fallback and Scoop inventory semantics remain specific; no winget behavior is extrapolated. |
| `pip`, `pipx`, `uv`, `npm`, `pnpm`, `bun`, `gem`, `yarn`, `composer` | `internal/ecosystem/base_v2_test.go:263-429`; `base_probe_json_test.go`, `base_probe_text_test.go`, `base_probe_uv_test.go`, `base_probe_bun_test.go`, `base_probe_gem_test.go`, `base_probe_npm_test.go` | Cada família documenta formato por CLI; arrays/listas completas sem alvo dão Absent; item sem versão, documento truncado ou saída desconhecida pode dar Unknown; erro de processo/schema malformado dá Broken quando o parser pode afirmar corrupção. Parser e ausência são independentes por formato, não extrapolados entre comandos. | Executor post-install policy: `internal/exec/preparation_test.go:188-238` deixa commit pendente em absent/unknown/broken/drift/erro; ciclo real controlado de `pipx`: `internal/contracttest/reconciliation_contract_test.go:113-279`. Pipx não prova outros adapters. |
| `cargo` | `internal/ecosystem/cargo_v2_test.go`; package A/B em `internal/contracttest/verification_probe_test.go:107-122`; runtime mapping `runtime_coverage.go:30,50,67` | Lista cargo diferencia package/versão; testes cobrem item ausente e consulta falha no teste próprio. | Inventory/replay completo separado não adicionado: preparação de source é coberta por WAL/recovery `.6`; install rastreado apenas após observação do resolved plan pelo executor genérico. |
| `conda` | `internal/ecosystem/conda_test.go`; probes package/version/build/environment/prefix em `internal/contracttest/verification_probe_test.go:68-105,179-210` | JSON inválido → Broken; lista válida sem alvo → Absent; package/version/build são lidos do resultado; query com erro coberta no adapter. | Probe exercita adapter real e reconciliação de identity; sem replay separado de executor para conda neste ticket. |
| `go` | `internal/ecosystem/go_v2_test.go`; `internal/contracttest/specialized_verification_probe_test.go:18-45` | Executável e `go version -m` comprovam import path/version; package incompatível → Broken sem identity conhecida. | Binary probing requer filesystem/metadata real de teste; sem lifecycle repetido dedicado além do executor comum. |
| `sdkman` | `internal/ecosystem/sdkman_v2_test.go`; A/B package/version em `specialized_verification_probe_test.go:47-73` | Diretórios candidate/version locais determinam presence; versão é exata, não inferida de `current`. | Sem consulta de inventário externa; testes de filesystem com temp HOME. |
| `asdf` | `internal/ecosystem/asdf_v2_test.go`; probes package/version/backend `specialized_verification_probe_test.go:75-93` | Lista vazia → Absent; backend command failure → Broken; package/version/backend selecionam identidade. | Adequado para package manager com versões observáveis; sem transição de executor por subprocess separada. |
| `nix` | `internal/ecosystem/nix_test.go`; package/source A/B `specialized_verification_probe_test.go:95-112` | Profile válido sem elemento compatível → Absent; profile ambíguo → Broken; source/attribute são comparados. | Atividade de profile é específica; não usa pipx como proxy. |
| `aur` | `internal/ecosystem/aur_v2_test.go`; package A/B `specialized_verification_probe_test.go:114-118` | Package query success/exit e erro de invocação têm semânticas distintas (erro de processo é Unknown no adapter); ausência não se generaliza de erro de query. | Sem replay lifecycle separado. |
| `pacstall` | `internal/ecosystem/pacstall_v2_test.go`; package A/B `specialized_verification_probe_test.go:120-124` | Query por package e erro são específicos do comando Pacstall. | Sem replay lifecycle separado; não inferir formato de output de outro adapter. |
| `yarn-berry` | `internal/ecosystem/yarnberry_v2_test.go`; resolução de módulo package A/B `specialized_verification_probe_test.go:126-131` | `require.resolve` discrimina package no ambiente de resolução; erro de ausência não é inventário global. | Observação limitada ao ambiente local aplicável; sem versão global universal. |
| `snap` | `internal/contracttest/specialized_verification_probe_test.go:133-138`; base probe cases em `internal/ecosystem/base_v2_test.go:386+` | `snap list <package>` retorna package exato ou ausência; response/exit conforme tabela. | Não se promete replay nativo fora do lifecycle coberto por executor comum. |
| `steamcmd` | `internal/contracttest/specialized_verification_probe_test.go:140-149`; implementation `internal/ecosystem/steamcmd.go` | Sempre Unknown: não há query suportada para confirmar instalação. | Excluído deliberadamente de `Present`/`Absent`, identidade, track de sucesso e replay idempotente; não fabricamos observabilidade por name/path. |
| `apm` | `internal/ecosystem/base_v2_test.go:642-681`; registry `internal/ecosystem/registry.go:105-113` | `apm list --installed --bare` complete inventory; exact package/version row is Present, complete omission Absent, failed invocation Unknown, any malformed nonempty row Broken. Scoped package identity splits at the last `@`. | Atom is discontinued and removal remains manual; inventory is read-only. Controlled behavior checks do not claim a real Atom host lifecycle. |
| `vscode`, `vscodium` | registry `internal/ecosystem/registry.go:128-149`, exact-line output | Extension ID exacto usa `--list-extensions`; presença é baseada em linha exata, não substring. | Implementações de inventory semelhantes, mas executáveis distintos; testes de comandos não são prova de inventário/erro idênticos. Sem expansão por sistema operacional neste ticket. |
| `appman` | `internal/ecosystem/base.go:273-300`; `internal/ecosystem/base_v2_test.go:642-681`; registry `internal/ecosystem/registry.go:157-170` | Path lookup is positive evidence only. Successful missing-path lookup is Unknown, not Absent: AppMan exposes no complete package inventory and PATH cannot establish that an app is not installed under another entrypoint/scope. | Excluded from negative inventory claims by API capability; controlled CLI smoke confirmed `check` returns Unknown for an unavailable package, without invoking installation. |
| `mas` | `internal/ecosystem/mas.go`, `mas_test.go`; registry `:172-181` | Apple App Store id por inventory list; remove é specialized e exige tratamento próprio. | macOS-only; não se executou lifecycle numa máquina macOS. |
| `flatpak`, `cask` | `internal/ecosystem/base.go:273-378`; `internal/ecosystem/base_v2_test.go:121-169`; behavioral identity probes `internal/contracttest/verification_probe_test.go:247-291`; registry `internal/ecosystem/registry.go:114-127,150-156` | Flatpak parses a complete scope-filtered application inventory and retains observed package/source/installation/arch/branch identity. It selects the exact requested remote/branch independently of row order, reports one unmatched row as actual drift, rejects ambiguous matches, and treats complete omission as Absent; failed command is Unknown and malformed rows Broken. Cask uses `brew list --cask`; complete exact-name inventory distinguishes Present/Absent and command failure is Unknown. | Tests use controlled runners; no Flatpak engine/Homebrew host lifecycle is asserted where those platform CLIs are unavailable. |
| `git` | `internal/git/conformance_test.go`, `adapter_test.go`, `resolved_install_test.go`; `runtime_coverage.go:48-50,72,144` | Checkout/HEAD inválido, probe falho ou managed paths ausentes têm resultado Broken/Absent apropriado; identity inclui revision/owned paths observáveis. | Identity e remoção limitadas a caminhos gerenciados; build é arbitrary code e não se promete exactly-once após crash ambíguo. |
| `local` | `internal/localartifactadapter/adapter_v2_test.go`, `adapter_test.go`, `signature_test.go`; `runtime_coverage.go:51-55,73-74` | Checksum/path de destino observáveis; conteúdo divergente reporta ausência/drift conforme contrato; assinatura falha fechado. | Temp dirs permitem testar bytes e ownership sem host effects. |
| `container` | `internal/container/container_v2_test.go:21-208`; `internal/contracttest/container_reconciliation_test.go:53-158` | Failed digest inspection, including digest+platform, lists digests filtered by repository (`images --digests --format "{{.Digest}}" <repository>`) and compares the returned digest exactly. Failed execution/wait returns Unknown with the original error detail; only completed nonzero inspection falls back. Tag exit 1/WaitErr and digest/platform exit 1/WaitErr regression probes are covered. | Docker 29.9.3 and Podman 5.x real smoke: local Alpine digest inspect succeeded; repository digest filter matched for `alpine` and `docker.io/library/alpine`, absent repository emitted no digest. Real CLI smoke `go run . check alpine-present --schema <temp> --no-manifest --no-catalog --live --format=json` reported satisfied with exact local digest/platform; absent pinned digest reported absent via fallback (CLI expected exit 1). No pull/install was run. `images -q alpine@digest` was empty despite presence, so not used. |
| `http`, `github`, `appimage`, `android` | `internal/httpdownload/http_v2_test.go`, `github_v2_test.go`, `appimage_v2_test.go`, `android_v2_test.go`; referências `runtime_coverage.go:138-143` | Observação usa paths/configured payload/launcher; artifact checksum/signature é pré-instalação e não inventado como observação de estado. Missing destination é Absent; consulta de path error é propagada. | Wrappers reusam HTTP download/extract; prova de wrapper não é prova de Windows/mac installer. |
| `deb` | `internal/deb/adapter_test.go`; `runtime_coverage.go:120,141` | dpkg inventory compara package/version/architecture exatos; artifact integrity cobre antes da instalação. | Linux-only, executor comum só rastreia após identidade verificada. |
| `scoop`, `choco` | `internal/scoopruntime/runtime.go:118-255`; `internal/exec/win.go:24-29,80-127,174-203`; behavior tests `internal/scoopruntime/runtime_test.go:13-76`, `internal/exec/win_test.go:80-159,492-594,640-695`, and field probes `internal/contracttest/base_windows_verification_probe_test.go:44-65` | Scoop uses complete `scoop list` output, exact package matching, documented comma-separated flags, and the upstream `Global install` marker for observed scope; only its documented empty-inventory message with exit 1 proves absence. Chocolatey uses one explicit `--local-only --exact --limit-output` query, so v1 local inventory is not confused with its remote default and v2 valid empty output does not trigger fallback. | Controlled tests use the pinned official formats. No Scoop/Chocolatey real Windows-host CLI smoke is claimed. |
| `msi`, `exe`, `msix`, `appx` | `internal/msi/adapter_v2_test.go`, `internal/windowsinstaller/adapter_test.go`; `runtime_coverage.go:124-130,81-88` | Produto/publisher ou pacote/publisher são identidade específica; cada adapter usa seu inventário Windows. | Windows inventory não é inferido de `pipx`/Linux; lifecycle real de host Windows excluído, os testes unitários de adapter continuam. |
| `macpkg`, `dmg` | `internal/pkg/adapter_test.go`, `internal/dmg/adapter_test.go`; `runtime_coverage.go:132-135,89-91` | `package_id` receipt e bundle app/scope são identidades distintas. | macOS-only; não se afirmou replay por ferramenta nativa sem host apropriado. |

## Guardas comuns do executor e transições

`internal/exec/preparation_test.go:188-238` injeta identity drift, Absent, Unknown, Broken, erro e deadline pós-install: não finaliza estado nem ownership antes de verificação satisfeita. `internal/exec/remove_phases_test.go:114-136` preserva tracking em Unknown/Broken durante remoção. `internal/contracttest/reconciliation_contract_test.go:113-279` cobre ciclo completo apenas para `pipx`; novos testes `native_reconciliation_test.go:53-96` (Debian, um clan) e `container_reconciliation_test.go:53-158` cobrem seu próprio adapter/runner, incluindo repetição sem segunda mutação. Esses controles são distintos, não prova universal para todos os métodos.

## Limites e lacunas mantidas explícitas

- This matrix enumerates evidence by adapter; it does not claim every adapter has dedicated tests for every reconciliation transition. Remaining lifecycle exclusions are per-platform or capability-specific (SteamCMD has no supported observation query; AppMan only exposes path lookup; Atom is discontinued/manual-removal; host-only Windows/macOS managers were not run on this Linux host).
- Controlled runner tests cover the listed output/failure behavior but do not establish a real manager’s host state. Read-only Docker/Podman digest-query smoke is documented in the `container` row; no image pull was part of this observation verification.
- Windows package-manager protocol regressions are exercised with complete documented Scoop table fixtures, exact observed global/user scope, arbitrary exit-1 rejection, and local-only Chocolatey argv/empty-output behavior. These are controlled `run.Runner` checks, not real Windows-host CLI smoke.
- On this Linux host `go run . check fd --schema .smoke-windows-observe.toml --no-manifest --no-catalog --live --json` (temporary schema with Scoop candidate active on Linux, no Scoop binary installed) returned JSON `unknown`/exit 1. A separate install smoke used a temporary executable wrapper and isolated `XDG_STATE_HOME`: `go run . install --schema .smoke-windows-observe.toml --no-manifest --no-catalog --only fd --json` returned `failed` because desired state was unknown/exit 1; `go run . status --schema .smoke-windows-observe.toml --no-manifest --no-catalog --format=json` returned `missing`. The wrapper log contained only `list` (no `install`); persisted `tools` was `{}`. Temporary schema, wrapper, and state were removed. This proves CLI fail-closed behavior with the command unavailable / completed failing query, not real Windows manager semantics.
- Actual AppMan CLI smoke: `go run . check obsidian --schema .smoke-appman.toml --no-manifest --no-catalog --live --json` emitted JSON status `unknown`, detail `appman path lookup cannot prove package absence`, exit 1; the temporary schema was removed.
- Actual container lifecycle smoke used Docker 29.9.3 with `DOCKER_HOST` and `CONTAINER_HOST` set to a temporary unavailable Unix socket, isolated `XDG_STATE_HOME`, and a temporary logging wrapper that delegated to `/usr/bin/docker`. `go run . check smoke-image --schema .smoke-container.toml --no-manifest --no-catalog --live --json` exited 1 with status `unknown`; `go run . install --schema .smoke-container.toml --only smoke-image --no-manifest --no-catalog --json` exited 1 (`desired state unknown`). Recorded Docker calls were exactly `images -q alpine:3.19`, `image inspect alpine@sha256:6baf43584bcb78f2e5847d1de515f23499913ac9f12bdf834811a3145eb11ca1`, and `images --digests --format {{.Digest}} alpine`—no `pull`. `status --schema .smoke-container.toml --no-manifest --no-catalog --format=json` reported `missing`; isolated state contained no tracked tool. Both throwaway schemas/state and wrapper were removed; host package managers were untouched.
- Disposable CI integration run: `docker compose -f tests/integration/docker-compose.yml build && for distro in debian arch fedora alpine; do docker compose -f tests/integration/docker-compose.yml run --rm "$distro"; done` — all four compose runs completed; each image’s configured `depengine install --dry-run` reported planning-only results. Docker fell back to the classic builder because buildx was unavailable. Package-manager queries ran only inside disposable containers; no host package manager was mutated.

Focused tests: `go test ./internal/scoopruntime ./internal/exec ./internal/ecosystem ./internal/contracttest ./internal/container ./scripts` and, after the final allocation/lint corrections, `go test ./internal/ecosystem ./internal/exec ./scripts` — PASS. Canonical authoring smoke `go run ./scripts` — exit 0; verified 7 source files/267 lines, 3 separate license texts/70 lines, same 6 candidates/6 `when` across enumerated and catalog projections. Integrated final gates on branch `fix/catalog-diagnostics-contracts` at `69aa394`: `go build ./...`, `go vet ./...`, `go test -race ./...`, `golangci-lint run` — all PASS (lint 0 issues). Prior failed lint attempts were followed by path confinement, checked root-close handling, and test-local path annotations; only this final run is acceptance evidence.

## Atualização incremental — 2026-11-17 (entregas 002–007)

O quadro acima permanece como snapshot da investigação de 2026-11-08. As
verificações abaixo são posteriores e complementam os limites originais; não
representam execução dos gerenciadores em hosts reais.

| Adapter | Novo contrato verificado em testes | Evidência e limite |
|---|---|---|
| `nix` | `nix profile list --json`: `elements` ausente ou `null` deixa de significar perfil vazio; `{}` e `[]` são vazios legítimos. `Observe` e `Remove` não confiam em inventário inválido. | `internal/ecosystem/nix.go`, `nix_test.go` (entrega 002); runner simulado. |
| `conda` | `conda list --json`: documento nulo, linhas nulas, pacotes sem nome e inventários parcialmente inválidos não provam ausência. `[]` continua válido. | `internal/ecosystem/conda_adapter.go`, `conda_test.go` (entrega 003); runner simulado. |
| `cargo` | Falhas/saídas incompletas de `cargo install --list` não provam ausência; a listagem é validada integralmente antes da decisão (cabeçalhos, versões, binários, duplicatas). | `internal/ecosystem/cargo.go`, `cargo_v2_test.go` (entregas 004–005); runner simulado. |
| `go` | Presença e `Check` exigem `go version -m` com `path` compatível, não apenas binário homônimo em GOBIN/PATH. Falha na consulta → `Unknown`; metadados inválidos ou de outro pacote → `Broken`, sem identidade verificada. `mod (devel)` com `path` correto mantém presença sem versão comprovada. | `internal/ecosystem/go.go`, `go_v2_test.go`, `go_test.go`, `internal/contracttest/specialized_verification_probe_test.go` (entrega 006); binários de fixture compilados e runner simulado, sem instalar pacote real. |
| `cask` | `brew list --cask -1` exige inventário completo de tokens por linha; linha inválida, duplicada ou saída em colunas → `Broken`, inclusive depois do alvo. Lista vazia ou sem alvo → `Absent`; comando falho → `Unknown`. | `internal/ecosystem/base.go`, `base_v2_test.go`, `internal/contracttest/base_windows_verification_probe_test.go` (entrega 006); runner simulado, sem host macOS. |
| `asdf`/`mise` | Inventários inválidos e capturas incompletas não provam ausência nem drift; a versão exata solicitada é procurada em ambos os backends. Remoção verifica todo o inventário disponível, identifica o backend que realmente possui a versão e bloqueia ausência, consulta falha, múltiplas versões não pinadas ou propriedade duplicada, antes de emitir `uninstall`. | `internal/ecosystem/asdf_adapter.go`, `asdf_inventory_safety_test.go`, `asdf_v2_test.go`, `internal/contracttest/specialized_verification_probe_test.go` (entrega 007); runners simulados, sem smoke com asdf/mise reais. |

A distinção entre o método legado `Check` de um BaseAdapter e `Observe` V2
permanece importante: os novos guardas de inventário Cask exercitam `Observe`,
não constituem validação de instalação/remoção real via Homebrew.

## Atualização incremental — 2026-11-17 (entrega 008)

A observação **sem `version` explícita** dos nove kinds base com
`CapabilityExactVersion` (`pip`, `pipx`, `uv`, `gem`, `composer`, `npm`,
`pnpm`, `bun`, `yarn`) foi reconciliada com a leitura de versão já usada
para intents exatos. Antes, o fallback booleano de `Check` podia converter
falha de consulta em `Absent`, autorizando instalação apesar de inventário
indeterminado. `Observe` agora preserva `Absent` apenas diante de evidência
negativa reconhecida, retorna `Broken` com erro em falhas de execução ou
captura incompleta, `Unknown` para versões não determináveis e `Present`
com a versão observada quando disponível. Consultas estruturadas são guardadas
por `run.CheckResultCompleteOutput` antes de interpretar os registros, inclusive
os diagnósticos de ausência de pip, Composer e npm.

Evidência: `internal/ecosystem/base.go`,
`base_unversioned_observation_test.go` (validação de nove kinds; presença,
ausência, erro, captura incompleta, versão exata e bloqueio da transição
incerta); fixtures diferenciais em `internal/contracttest/`. Testes usam
`run.FakeRunner` e runners determinísticos; não foi executado lifecycle de
gerenciadores reais nem inferida cobertura dos kinds sem query de versão.

## Atualização incremental — 2026-11-17 (entrega 009)

A observação V2 de `snap`, `vscode` e `vscodium` deixa de usar um
`Check` booleano para decidir ausência. O Snap consulta a lista completa com
saída estável (`--color=never --unicode=never`), valida o cabeçalho e todas
as linhas antes de aceitar presença/ausência, e expõe versão e revisão do pacote.
Uma mudança de canal solicitado retorna `Unknown`, não `Absent` ou sucesso,
porque `VersionChannel` ainda não é dimensão comparável em
`ResolvedIdentity`/`ObservedIdentity`. Falha de execução ou captura parcial
também produz `Unknown`; inventário malformado ou duplicado produz `Broken`.

Para extensões `vscode`/`vscodium`, `--list-extensions` é interpretado como
um inventário completo de IDs `publisher.name`, com comparação de identidade
sem distinguir maiúsculas/minúsculas. Linhas inválidas, duplicatas e registros
malformados após um alvo impedem uma resposta de presença/ausência. A lista
vazia retornada com sucesso continua sendo ausência válida.

Evidência: `internal/ecosystem/base_unversioned_inventory.go`,
`base_unversioned_manager_inventory_test.go` e fixtures em
`internal/contracttest/{specialized_verification_probe_test.go,verification_probe_test.go}`.
Testes com runners simulados, não smoke com snapd nem editores reais.

## Atualização incremental — 2026-11-17 (entrega 010)

A identidade V2 passa a reconhecer `channel` como dimensão comparável no
`ResolvedIdentity`, no `ObservedIdentity` e no `VerificationResult`. Para Snap,
o planner converte o seletor declarado em canal canônico
(`latest/<risk>` ou `track/risk[/branch]`), sem perder `branch` quando há
`track`/`risk`; a projeção do executor preserva essa dimensão porque os
campos Snap declaram `EffectVerify`. `Observe` obtém `Tracking` da listagem
completa e só a reconciliação decide se o canal instalado corresponde ao
solicitado. Quando há divergência comprovada, o resultado é `Drifted`, com
`IdentityDrift{Field: channel}` e transição de upgrade; falha de consulta ou
registro inválido permanece `Unknown`/`Broken`.

Evidência: `internal/plan/verification_channel_test.go`,
`internal/planner/snap_channel_test.go`,
`internal/ecosystem/snap_channel_verification_test.go`,
`internal/exec/verification_identity_test.go`,
`internal/exec/verification_test.go` e
`internal/ecosystem/base_unversioned_manager_inventory_test.go`.
Testes de integração com runner simulado, sem snapd real; a semântica
operacional de atualização é delegada à substituição transacional do executor.

## Ressalva operacional — 2026-11-17 (entrega 011)

A entrega 010 comprovou a **classificação** de canal Snap divergente como
`Drifted`, mas a frase anterior sobre delegação de upgrade ao executor não
comprova execução real desse upgrade. A substituição transacional exige
projeção de lock imutável e recusa um destino que contenha apenas canal Snap
mutável. A entrega 011 acrescenta regressão de recusa antes de qualquer
mutação em `internal/exec/replacement_drifted_recovery_test.go`. O lifecycle
de mudança de canal e seu recovery permanecem pendentes de contrato e teste
em snapd nativo.

## Atualização incremental — 2026-11-17 (entrega 012)

A observação de canal Snap passa a ser consultada também antes de preparar
fontes, hooks e pré-requisitos de um candidato que não pode fornecer lock
imutável. Um canal já correspondente não exige preparação; divergência
comprovada é rejeitada antes de efeitos externos; ausência legítima ainda
pode seguir o fluxo de instalação inicial. A observação continua sendo de
identidade, **não** prova de mutabilidade segura de upgrade. Testes com
`run.FakeRunner` em `internal/ecosystem/snap_channel_verification_test.go`;
sem smoke test em snapd nativo.

## Atualização incremental — 2026-11-17 (correção dos findings Snap)

Esta atualização corrige o alcance das afirmações das entregas 009/010: `snap
list` completo continua sendo evidência de presença/ausência do pacote, mas a
coluna `Tracking` não é prova do canal completo quando há branch. No snapd
2.63, `cmd_list.go` formata `track/risk/branch` como `track/risk/…`; a elipse é
abreviação, não identidade. Para esse caso, a observação consulta `snap info
<package>` e só aceita `tracking` quando nome/identidade correspondem e o
prefixo `track/risk` coincide com a listagem. A listagem é reconsultada para
conferir pacote, versão, revisão e tracking abreviado após a consulta. Prefixo
inconsistente, resposta incompleta ou identidade alterada resulta em `Unknown`,
nunca em drift inventado.

Essa checagem não é atômica: uma troca de branch sob o mesmo prefixo
`track/risk` e a mesma revisão entre as consultas não pode ser detectada pela
listagem abreviada. Portanto, `snap info` melhora a evidência do canal, mas não
constitui lock nem garantia contra essa corrida. Tracking `-` representa Snap
local sem canal reportado; não marca `FieldChannel` como conhecido e não
autoriza drift. `snap list` vazio com sucesso só prova ausência quando stdout
está vazio e stderr contém a mensagem documentada `No snaps are installed
yet. Try 'snap install hello-world'.`; demais saídas vazias não são prova
negativa.

Evidência do formato CLI: [snapd 2.63 `cmd_list.go`](https://raw.githubusercontent.com/canonical/snapd/2.63/cmd/snap/cmd_list.go)
e [`cmd_info.go`](https://raw.githubusercontent.com/canonical/snapd/2.63/cmd/snap/cmd_info.go).
Regressões de runner simulado em
`internal/ecosystem/base_unversioned_manager_inventory_test.go` cobrem a
resposta `22/candidate/…` seguida por `snap info`, prefixo divergente,
revisão alterada, alvo local e snap local não relacionado. Verificação focada:
`go test ./internal/ecosystem -run 'TestSnap|TestBaseAdapterSnap'` e
`go test ./internal/contracttest -run 'TestVerificationPhaseAdapterFieldProbes/snap_selectors|TestSpecializedVerificationFieldProbes/snap_package'` — ambas PASS.
A execução mais ampla `go test ./internal/ecosystem ./internal/contracttest`
falhou em testes Go (`TestGoPkgFieldControlsInstallAndCheck`,
`TestGoAdapterV2ObserveReportsDriftedVersion`,
`TestGoAdapterCheckNeverChecksImportPath`,
`TestGoAdapterCheckUsesDerivedBinaryName`,
`TestSpecializedVerificationFieldProbes/go_package_and_exact_version`); não
foi tratada como evidência Snap. A ressalva da entrega 011 acima continua
vigente: classificação de canal divergente não prova lifecycle de
upgrade/recovery, e não foi executado smoke com snapd nativo.
