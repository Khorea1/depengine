# Corpus licenciado e métrica de autoria — 2026-11-08

## Amostra e proveniência

A amostra versionada em `testdata/recipe-corpus/dep-ixd-13/` contém sete arquivos de receita/metadados públicos (267 linhas): Homebrew `ripgrep` e `fd`, Scoop `ripgrep` e `fd`, e o conjunto de três manifests WinGet para ripgrep 15.2.0. `sources.json` é a fonte única de origem/revisão/path/URL/hash por arquivo. Revisões fixadas: Homebrew `defe58540d9ea8f9bd6a41c8478b855e287a8911`, Scoop `776adcdfe819887acf6df9bf7f4a57166189d671`, WinGet `dbc5bce24d2394b01b34077ed4d75365f6add71c`. Os hashes SHA-256 dos arquivos são verificados pelo script. URLs indicam paths upstream reais; Scoop ripgrep é `bucket/ripgrep.json` (nome local `manifest.json`).

Textos LICENSE preservados em `licenses/`: [Homebrew/homebrew-core LICENSE](https://raw.githubusercontent.com/Homebrew/homebrew-core/defe58540d9ea8f9bd6a41c8478b855e287a8911/LICENSE.txt) (BSD-2-Clause, 25 linhas), [ScoopInstaller/Main LICENSE](https://raw.githubusercontent.com/ScoopInstaller/Main/776adcdfe819887acf6df9bf7f4a57166189d671/LICENSE) (Unlicense, 24), [microsoft/winget-pkgs LICENSE](https://raw.githubusercontent.com/microsoft/winget-pkgs/dbc5bce24d2394b01b34077ed4d75365f6add71c/LICENSE) (MIT, 21), cada qual com URL, revisão e SHA-256 em `sources.json`. Total de licenças: três arquivos/70 linhas, contabilizados separadamente dos sete arquivos/267 linhas de receitas. São licenças dos repositórios/receitas, não licenças do software instalado. Nenhum dotfile privado, build ou hook foi coletado/executado.

Receitas e paths upstream fixados: [Homebrew ripgrep](https://github.com/Homebrew/homebrew-core/blob/defe58540d9ea8f9bd6a41c8478b855e287a8911/Formula/r/ripgrep.rb), [Homebrew fd](https://github.com/Homebrew/homebrew-core/blob/defe58540d9ea8f9bd6a41c8478b855e287a8911/Formula/f/fd.rb), [Scoop ripgrep](https://github.com/ScoopInstaller/Main/blob/776adcdfe819887acf6df9bf7f4a57166189d671/bucket/ripgrep.json), [Scoop fd](https://github.com/ScoopInstaller/Main/blob/776adcdfe819887acf6df9bf7f4a57166189d671/bucket/fd.json), [WinGet GNU ripgrep 15.2.0 manifest directory](https://github.com/microsoft/winget-pkgs/tree/dbc5bce24d2394b01b34077ed4d75365f6add71c/manifests/b/BurntSushi/ripgrep/GNU/15.2.0). Each pinned source path and SHA-256 is encoded in `sources.json`, checked by the script, and URLs are emitted in its output. Scoop ripgrep's upstream path is `bucket/ripgrep.json` (local filename `manifest.json`).

## Projeção comparada e autoria canônica

O gerador usa os três registros de arquitetura reais dos manifests Scoop (`64bit`, `32bit`, `arm64`) para cada uma das duas ferramentas. Traduz os registros em candidatos HTTP Windows condicionados por `x86_64`, `x86` e `aarch64`, respectivamente; preserva URL/hash e deriva a localização de arquivos do `extract_dir` sem confundi-lo com destino de instalação. `bin` fornece os entrypoints explícitos (`rg.exe`/`fd.exe`), e o destino é o contrato `scope=user`, não um caminho inventado. WinGet/Homebrew permanecem como fontes originais verificadas, não como métodos gerados: seus layouts de installer/bottle exigem semântica adicional, não tratada como se fosse equivalente à extração Scoop.

`enumerated.toml`: 55 linhas, 2 ferramentas, 6 candidatos, 6 condições `when` (3 candidatos por ferramenta). `intent.toml`: 4 linhas de projeto, 2 ferramentas; `catalog/fd.toml` e `catalog/ripgrep.toml`: 31 linhas cada, totalizando os mesmos 6 candidatos/6 condições após resolução. Cada ferramenta tem uma variante x64, x86 e arm64; a amostra demonstra repetição concreta, não distribuição estatística. Resultado: a intenção do projeto é 51 linhas menor (4 vs 55), mas a forma fatorada completa tem 66 linhas (intenção+receitas) contra 55 enumeradas; não há redução do total de bytes/linhas neste recorte.

O authoring tool `scripts/recipe-corpus-author.go` gera projeções canônicas dos registros originais: provenance link/revision/hash, ordem estável de variantes, entrypoints e checksums. Valida chaves de arquitetura duplicadas no JSON em streaming (inclui objetos/variantes repetidos, que `json.Unmarshal` map descartaria) e rejeita ambiguidades antes de gerar. Golden `scripts/recipe-corpus-author_test.go:5-28` compara os bytes gerados com projeções reais preservadas. Além da paridade via `config.ResolveLayers`, o pipeline aplica `config.ValidateEffectiveIntegrity`, o declarative-recipe gate do catálogo e `validate.ValidateSchema` com os adapters iniciais da composição real da aplicação; depois compara cada candidato e applicability sob fatos Windows x86_64/x86/aarch64.

Comandos reprodutíveis na raiz:

```sh
go run ./scripts -write
go run ./scripts
go run . validate --schema testdata/recipe-corpus/dep-ixd-13/enumerated.toml --no-manifest --no-catalog
go run . validate --schema testdata/recipe-corpus/dep-ixd-13/intent.toml --no-manifest --catalog "$PWD/testdata/recipe-corpus/dep-ixd-13/catalog"
```

Observado: os dois `validate` saíram 0; `go run ./scripts` verificou hashes/licenças e paridade de todos os candidatos e condições sob as três arquiteturas Windows. `time -p go run ./scripts -write` mediu `real 0.03s` nesta máquina/árvore já compilada; é duração de geração/verificação do script, não estimativa de autoria humana. O gerador é uma ferramenta de pesquisa do corpus, sem alteração do formato público/import.
O critério de tempo antes/depois de autoria humana permanece aberto: não há baseline emparelhado ou registro observável comparável de edição humana deste corpus. Os 0.03s acima são somente geração+verificação automatizada; não são tempo humano nem evidência de ganho de produtividade.

## Conclusão e limites

A amostra evidencia três variantes reais repetidas para duas ferramentas e autoria canônica útil de metadados/proveniência. Não mede representatividade universal, milhares de receitas, métodos Homebrew/WinGet convertidos, custo de manutenção humano ou redução total de conteúdo. A projeção usa somente os metadados de arquivo Scoop com um destino/contrato HTTP; não executa downloads, fórmulas, installers, builds, hooks nem package managers. Não justifica presets ou cap global novo; critérios de generalização além deste padrão permanecem não comprovados.
