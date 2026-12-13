# Conversão TOML → Lua: como escala

Conversão fiel de `depends.toml` (186 linhas) e `manifest.toml` (717 linhas) reais para o formato do protótipo consolidado.

## Números

| Arquivo | TOML | Lua | Observação |
|---|---|---|---|
| depends | 186 | 132 | 44 simple, 65 tools, 9 grupos |
| manifest | 717 | 647 | 49 packages, 22 candidatos github, 56 condições `when` |
| total | 903 | 779 | −14% em linhas, com comentários enxutados |

Linha não é a métrica principal: boa parte do TOML é comentário explicando por que cada candidato existe, e isso deve sobreviver em qualquer formato. O ganho real está abaixo.

## Onde o formato ganhou

1. **Composição elimina repetição estrutural.** 16 ferramentas eram `{ dependency_only = true, native = "X" }`; viraram uma função local `dep_only(name, pkg)` e 16 linhas curtas. No TOML, esse padrão não tem nome.
2. **Declaração vira frase.** `d.tool("ctpv"):requires("file", "sqlite3", ...)` lê melhor que tabela inline com chaves repetidas, e `d.group("marina")` nomeia o que no TOML era tabela vazia com comentário explicando a convenção.
3. **Candidatos repetitivos têm onde morar.** 22 candidatos `kind = "github"` com repo/asset/when/checksum/scope/entrypoints: no protótipo, um helper `gh(repo, asset, when, extra)` absorve a forma comum. No TOML cada um repete 6–8 linhas de chaves.
4. **Condições compõem.** `requires_when` com `distro_id`+`distro_version`, `distro_family_not`, `is_android`: em Lua isso pode virar predicado nomeado reutilizável (`d.when.distro("ubuntu", "22.04")`) em vez de tabela aninhada repetida por aresta.

## Onde perdeu ou não coube

Conceitos do TOML real sem equivalente no protótipo, representados com escape explícito (tabela completa) e marcados no código:

1. **`requires_when` por aresta** (lf→nsxiv só unix não-Android não-OpenWrt; nsxiv→build deps por distro/versão). O protótipo tem `:only(os)` na ferramenta, não condição na aresta de dependência. 3 escapes no depends.lua.
2. **`optional_requires`** (zsh: bat/lsd/memy/fzf opcionais). Sem equivalente; escape.
3. **`method_only` + `method_prefer` + `candidate_order`** (24 packages com method_only; nsxiv com ordem explícita de candidatos rotulados). O protótipo não modela preferência/ordem de métodos nem candidato rotulado do mesmo kind. Escape em tabela.
4. **Buckets de ecossistema** (`python = "organize-tool"` implicando pipx/uv/pip; `node = "omp@npm:..."`). Conhecimento de bucket é do core hoje; o protótipo não o expõe.
5. **Candidatos com campos específicos de kind**: `checksum_url`+`checksum_file_format`, `strip_components`, `entrypoints`, `managed_paths`, `sources` (brew-tap), `confinement` (snap), `remote` (flatpak), `product_name` (msi), `desktop` (appimage), `channels` (conda), `rev`+`extract_to`+`binary` (git). Cada kind tem vocabulário próprio; o protótipo só desenhou github/http/npm.
6. **Build arbitrário** (`build = [{run=[...]}]`, inclusive `bash -c` com command substitution no golang e `sudo make install` no ctpv/nvim). O protótipo proíbe string de shell; o caso real tem um `bash -c` legítimo que precisaria de escape visível e gate.
7. **`post_install` condicional** (wt: comando diferente unix/windows). O protótipo tem `:after(run)` sem condição.
8. **Tags** (`tags = ["aur-helper"]`) e **grupos Tuckr-only** (agents/tridactyl/Documents/mimeapps sem método): grupo coube como `d.group`, tag não tem papel no protótipo.
9. **Comentários como documentação de decisão.** O manifest real é metade comentário explicando por que checksum falta, por que candidato foi excluído, por que versão está pinada. Nenhum formato resolve isso; Lua só não atrapalha.

## Decisões de tradução

- `simple = [...]` virou `d.simple { ... }` mantendo a lista plana; alternativa seria 44 `d.tool` — pior.
- Ferramenta vazia `{}` virou `d.tool("nome")`; grupo vazio virou `d.group("nome")`. A distinção existia só em comentário no TOML; Lua a torna explícita. Risco: quem converte precisa saber qual é qual — o conversor automático não sabe sem heurística.
- Manifest como módulo único com `d.package(name, {...})`, não 49 arquivos: os candidatos são conhecimento local do dotfiles, não adapters distribuíveis. Adapter de verdade (npm) continua arquivo próprio.
- Escape = tabela Lua completa com os mesmos campos do TOML, marcada `-- escape`. Fidelidade garantida; elegância, não.

## O que o protótipo precisa ganhar para o caso real

1. Condição em aresta de dependência e `optional_requires`.
2. Modelo de preferência/ordem de métodos e candidatos rotulados do mesmo kind.
3. Vocabulário por kind de candidato (github/http/git/msi/dmg/appimage/flatpak/snap/conda/nix/asdf/aqua) — é a maior superfície, e cada kind precisa de forma densa própria, como `github.asset`.
4. Escape de build arbitrário visível e gated, incluindo o caso `bash -c`.
5. Hook condicional (`post_install` por plataforma).
6. Buckets de ecossistema expostos ou removidos conscientemente.

## Veredito de escala

Escala bem onde há repetição estrutural (depends: −29% e mais legível) e mal onde há vocabulário específico acumulado (manifest: −10%, e o ganho depende de helpers por kind que o protótipo ainda não tem). O formato não é o gargalo; a superfície de kinds e condições é. Isso confirma a RFC: o spike precisa exercitar npm, Go e apt — e, pelo caso real, também github-release com checksum sidecar, git build e native com pkg_overrides, que são os kinds que dominam o uso.
