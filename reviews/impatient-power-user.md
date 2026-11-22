# DX Audit: superfície atual da CLI do depengine

**Perspective**: Developer Experience Engineer
**Date**: 2026-11-22
**Plan**: não havia plano de feature anexado. Auditei a superfície CLI em HEAD, confrontando `docs/cli-reference.md`, `README.md` e o binário construído a partir do tree atual. Não é uma revisão exaustiva de todos os comandos.

## Plan Summary

A CLI já oferece um caminho de descoberta forte (`tutorial`, `explain`, `why`, `doctor`, `audit`), envelopes JSON e uma tabela pública de exit codes. A auditoria confronta essas promessas com a experiência real de primeiro uso, uso diário e automação. Os problemas graves não são de funcionalidade: são pontos em que a saída de máquina ou o exit code contradizem o contrato documentado.

## Files Reviewed

| File | DX Role | Risk |
|---|---|---|
| `internal/app/status.go` | Saída de `status`, incluindo estado vazio | Alto: `--json` sem estado não emite documento |
| `internal/app/validate_check.go` | Resolução e classificação de `check` | Alto: nome inexistente se confunde com estado não satisfeito |
| `internal/app/bundle.go` | Flags obrigatórias, erros e stdout de `bundle export` | Alto: validação tardia, erro cru e exit 1 |
| `internal/app/init.go` | Scaffold e onboarding | Médio: ferramentas fictícias parecem intenção pronta |
| `internal/app/helpers.go` | Semântica de `--only`, `--skip`, `--profile` | Médio: ajuda de `--profile` não corresponde à implementação |
| `internal/app/cli.go`, `main.go` | Erros de uso e tradução de exit codes | Médio: erros de aridade escapam do padrão |
| `docs/cli-reference.md` | Contrato público de JSON e exit codes | Alto: documenta uma promessa que a CLI não cumpre em todos os caminhos |
| `README.md`, `internal/app/tutorial.go` | Primeiro contato | Baixo: quick start e tutorial estão alinhados |
| `internal/app/import.go` | Preview e importação de receitas | Baixo: achados anteriores de `init`/`import` foram corrigidos |

## Verdict: APPROVE WITH CHANGES

O desenho geral é bom: o tutorial é seguro, `why` e `doctor` tornam a resolução inspecionável, `audit` agrega exit codes e o fluxo `init --add` funciona sem configuração. Mas três caminhos quebram o contrato de automação justamente em cenários de erro ou primeiro uso. Esses pontos precisam ser corrigidos antes de tratar JSON e exit codes como interface estável.

## Critical Issues (Must Fix)

| # | Issue | Impact on Developer | Fix |
|---|---|---|---|
| C1 | `depengine status --json` sem estado retorna 0, stdout vazio e só uma mensagem em stderr (`internal/app/status.go:143-155`). O retorno antecipado acontece antes de `renderStatusJSON` (`:329-335`). Issue: `dep-n8v`. | Um script recebe stdout vazio e não distingue estado vazio de falha de captura. É uma regressão do contrato unificado fechado em `dep-juk.9`. | Emitir `writeMachineOutput(os.Stdout, "status", []toolStatus{})` quando o formato for JSON; manter a mensagem humana em stderr. Testar stdout, stderr e exit 0. |
| C2 | `depengine check nope --json` retorna 1, stdout vazio e um log `tool not found` (`internal/app/validate_check.go:298-301`). Issue: `dep-kzn`. | O exit 1 é o mesmo de uma tool declarada mas `absent`, `drifted`, `unknown` ou `broken`. CI não distingue erro de digitação de estado real. | Validar o nome contra o schema antes de observar o host; retornar exit 2 com `E_TOOL_NOT_FOUND` e tools disponíveis. Emitir envelope de erro em `--json`. Manter exit 1 só para tool válida não satisfeita. |
| C3 | `depengine bundle export` valida `--output` depois de carregar o lock (`internal/app/bundle.go:43-56`). Sem a flag, imprime `--output is required`, sem `error:`, e retorna 1. Com `--json`, não há envelope. Falha de rede também retorna 1, embora a documentação reserve 3 para runtime. Issue: `dep-jji`. | O comando falha tarde, a mensagem não ensina o uso e automação não recebe o erro estruturado. O exit code viola a tabela pública. | Marcar `output` como obrigatório no Cobra ou validar antes do lock. Exit 2 para uso inválido, 3 para lock/rede. Emitir envelope de erro em `--json` e usar os writers do comando. Testar os quatro caminhos. |

## Recommendations

| # | Issue | Why | Fix |
|---|---|---|---|
| R1 | `depengine init` sem `--add` grava `simple = ["tool1", "tool2"]` (`internal/app/init.go:120`). `validate` passa, `install --dry-run` sai 0 com `2 skipped` e `why --all` mostra `package_not_found`. Issue: `dep-17p`. | O primeiro uso recebe sinais de sucesso para um schema que não instala nada; as ferramentas fictícias podem ser commitadas. | Gerar schema vazio com exemplos comentados, ou avisar explicitamente que os placeholders precisam ser trocados. Não deixar `install --dry-run` parecer sucesso silencioso. |
| R2 | A ajuda de `--profile` mostra `(e.g. minimal,desktop,server)`, mas `filterTools` compara o valor inteiro com cada tag (`internal/app/helpers.go:320-330`). `--profile cli,dev` falha com exit 2. Issue: `dep-96m`. | `--skip` e `--add` aceitam listas, então a vírgula na ajuda cria uma expectativa que o comando rejeita. | Aceitar lista por vírgula como união de tags, ou reescrever a ajuda para deixar claro que é uma única tag. Testar espaços e duplicatas. |
| R3 | Erros de aridade do Cobra aparecem como `accepts 1 arg(s), received 0`, sem `error:`, uso ou exemplo, com exit 1 (`internal/app/cli.go:50-51`, `main.go:43-47`). Issue: `dep-8vh`. | O desenvolvedor descobre a sintaxe só abrindo `--help`; o exit code não segue a convenção de erro de uso. | Formatar erros de `Args`/flags com `error:`, linha `Usage:` do comando e exit 2. Cobrir falta e excesso de argumentos. |
| R4 | `bundle export` não mostra progresso durante downloads longos. | O comando fica em silêncio até terminar; combinado com a ausência de deadline (`dep-dpm`), parece travado. | Mostrar progresso proporcional ao tempo esperado (nível de artefato ou contagem), com `--quiet` para silenciar. Não duplicar `dep-dpm`; o timeout continua naquela issue. |

## Nice-to-Haves

| # | Suggestion | Rationale |
|---|---|---|
| N1 | Trocar `remove --only nope` de `tool not installed` para `tool not tracked` e listar tools rastreadas. | Hoje o texto sugere que a ferramenta existe no host mas não está instalada, quando o nome pode ser um typo. |
| N2 | Acrescentar `Next:` aos erros de `bundle export` e `check`. | O restante da CLI já usa esse padrão; `install` e `init` mostram que funciona. |
| N3 | Incluir um exemplo de `status --json` vazio na documentação de contrato de máquina. | Torna o caso de primeiro uso explícito para quem escreve parsers. |

## Error Message Audit

| Error Scenario | Current Message | What Developer Needs | Suggested Message |
|---|---|---|---|
| `status --json` sem estado | stderr: `No tools in state (nothing installed yet). Use --schema to compare against a schema.`; stdout vazio | Documento JSON válido com `data: []` e a mensagem humana separada | `{"version":1,"command":"status","data":[]}` em stdout; mensagem atual em stderr |
| `check nope --json` | stderr: `ERROR tool not found tool=nope`; exit 1 | Código de erro, lista de tools disponíveis e distinção de estado não satisfeito | `error: tool "nope" is not declared in schema.toml (available: fd). Run 'depengine why --all' to inspect tools.`; JSON equivalente; exit 2 |
| `bundle export` sem `--output` | stderr: `--output is required`; exit 1 | Uso, exemplo e exit 2 antes de ler o lock | `error: --output is required. Example: depengine bundle export --output ./offline-bundle`; exit 2 |
| `bundle export` com falha de rede | stderr: `bundle: download demo/http: Get ...`; exit 1 | Classificação de runtime e exit 3 | `error: bundle download failed for demo/http: <causa>. Retry or check network access.`; exit 3 |
| `import` sem argumento | stderr: `accepts 1 arg(s), received 0`; exit 1 | Uso e exemplo do comando | `error: import requires a recipe path. Usage: depengine import <recipe.toml> [--dry-run]`; exit 2 |
| `init` padrão | `✓ schema.toml created`; `Next: run 'depengine validate'... or 'depengine install'` | Aviso de que `tool1` e `tool2` são placeholders e não instalam | `created with placeholder tools; edit schema.toml before install` |
| `--profile cli,dev` | `ERROR --profile matched no tool value=cli,dev available="cli, dev, ops"` | Saber se listas são aceitas e como selecionar mais de uma tag | Ou aceitar a lista como união, ou `error: --profile accepts one tag; valid: cli, dev, ops` |

## Developer Journey

**First use:** `depengine tutorial` é o melhor ponto de entrada: mostra schema, validate, why, update e install dry-run sem tocar no host. `init --add "zsh,bat,nvim"` também funciona e o preview é honesto. O problema aparece no `init` sem `--add`: o arquivo gerado parece pronto, `validate` passa e o dry-run termina com exit 0, mas as duas tools são fictícias. O iniciante precisa saber que placeholders não são intenção.

**Daily use:** `status`, `check`, `why` e `doctor` respondem bem no terminal e mantêm o texto humano em stderr. A automação quebra nos casos de borda: `status --json` vazio não produz JSON, `check` de nome inexistente se confunde com estado não satisfeito e `bundle export` retorna erro cru. São justamente os caminhos que um script de CI encontra primeiro.

**Power use:** os seletores validam nomes e listam alternativas, e os envelopes JSON existem para quase todos os comandos. O atrito restante está na consistência: `--profile` parece aceitar lista e não aceita, `--output` não é marcado obrigatório na ajuda, e erros de aridade do Cobra não mostram uso. Um usuário experiente perde tempo descobrindo qual convenção se aplica a cada comando.

## Verdict Details

- **Error Quality: CONCERNS** - boas mensagens de schema e de seletores, mas `check`, `bundle export` e erros de aridade não seguem o mesmo padrão.
- **Defaults & Config: CONCERNS** - `init --add` e `tutorial` têm bons defaults; o scaffold sem `--add` cria placeholders que parecem instaláveis.
- **Keyboard Experience: PASS** - a CLI é inteiramente operável pelo teclado e `init --interactive` trata EOF sem gravar arquivo.
- **Discoverability: PASS** - `tutorial`, `explain`, `--help` com exemplos e o README cobrem o caminho principal.
- **Workflow Integration: CONCERNS** - JSON e exit codes ainda têm lacunas em estado vazio, tool inexistente e falhas de bundle.

## Verification and limits

- Binário construído do tree atual com `go build -o /tmp/depengine-dx .`.
- Execuções feitas em diretórios temporários com `HOME`, `XDG_CONFIG_HOME`, `XDG_CACHE_HOME`, `XDG_STATE_HOME` e `XDG_DATA_HOME` isolados. Nenhuma instalação, remoção ou mutação do host foi executada.
- Caminhos exercitados: `init` (padrão, `--add`, `--dry-run`, `--interactive` com EOF), `validate`, `status`, `check`, `install --dry-run`, `why`, `graph`, `update`, `bundle export`, `import` (preview, escrita e colisão), `journal`, `doctor`, `audit` e `tutorial`.
- O bundle de sucesso foi testado contra um `http.server` local com checksum real; o caso de falha usou host inexistente.
- Não rodei a suíte completa nem instalações reais. Os achados são de interface e foram reproduzidos pelo binário, não inferidos apenas do código.
- `br lint dep-n8v dep-kzn dep-jji dep-17p dep-96m dep-8vh` passou sem avisos de template. Nenhum código funcional foi alterado por esta auditoria.
