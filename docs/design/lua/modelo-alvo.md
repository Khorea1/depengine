# depengine — modelo alvo Lua

Destino formal para implementação, derivado do caso real (`depends.toml` de
186 linhas, `manifest.toml` de 717: 44 ferramentas simples, 65 nós declarados,
49 receitas, 56 condições, 22 candidatos GitHub). Não é exploração: é o
contrato que o spike deve provar viável. Conceito sem uso real nos dois
arquivos fica fora ou marcado **hipótese**.

Princípios herdados da RFC 001 e do protótipo consolidado:

- Adapter/candidato propõe; core valida, autoriza, executa e reconcilia.
- Simplicidade de uso máxima a custo de complexidade de desenvolvimento.
- Declaração explícita (depends), conhecimento denso (manifest).
- `needs` declarado, concessão do core; evidência externa registrada.
- Autor só escreve o que só ele sabe; o resto é derivação do core.

## 1. Os três papéis

| Arquivo | Pergunta | Dono de |
|---|---|---|
| `depends.lua` | o que o projeto precisa? | intenção: nós, arestas, política |
| `manifest.lua` | como esta máquina instala? | conhecimento: candidatos por ferramenta |
| core (Go) | o que pode executar, em que ordem? | plano, concessão, lock, estado, ownership |

Nenhum arquivo Lua executa efeito ao ser avaliado. Avaliação é pura, sem
`os`/`io`/rede/relógio; construtores retornam valores imutáveis de dado.
Funções locais do autor são permitidas como composição (helpers que retornam
candidatos/nós), desde que puras. O resultado expandido é materializado no
lock com proveniência (arquivo/linha) por nó, candidato e aresta; auditoria
não reexecuta código.

## 2. Conceitos

### 2.1 Nó: ferramenta e grupo

Um **nó** é uma identidade declarada no depends. Dois construtores:

```lua
d.tool("ripgrep")            -- ferramenta: espera candidato
d.group("marina")            -- grupo: seleção nomeada, sem candidato próprio
d.group("tailscale"):native("tailscale")  -- grupo que também se instala
d.group("nsxiv-build", { <nó>... })       -- grupo com membros declarados
```

- Ferramenta sem candidato após o merge é erro de plano (não silêncio),
  salvo se for grupo.
- Grupo pode declarar membros (`d.group(nome, { nó... })`): organização
  nomeada, membros continuam nós endereçáveis por nome (arestas e
  `requires` de candidato referenciam o membro, não o grupo). Selecionar o
  grupo seleciona os membros. Uso real: `nsxiv-build`.
- Grupo é raiz de seleção: `--only=<grupo>` inclui o próprio candidato, se
  houver, e atravessa suas arestas. Grupo sem arestas (agents, tridactyl,
  Documents, mimeapps) é marcador de configuração: selecionável, nada instala.
- Nome de nó não pode colidir com nome de kind/método (`git`): erro de
  validação com diagnóstico, como hoje.
- `:dependency_only()` — nó fora do conjunto-raiz padrão; entra só quando
  alcançado por aresta (de ferramenta ou de candidato). Seleção direta
  explícita (`--only=nsxiv`) continua permitida. Uso real: nsxiv e suas 16
  dependências de build.
- `:native("pkg")` no depends contribui um candidato nativo cujo nome de
  pacote padrão é `pkg` em todo gerenciador, salvo override do manifest
  (§5). `d.simple { "bat", ... }` é açúcar: cada nome vira
  `d.tool(nome):native(nome)`.

### 2.2 Aresta de requisito

Aresta é valor de primeira classe, não par de listas (`requires` +
`requires_when` morrem):

```lua
:requires("file", "sqlite3")                                  -- duras, incondicionais
:requires(d.edge("nsxiv", when.unix - when.android))          -- dura, condicional
:optional("bat", "lsd", "memy", "fzf")                        -- opcionais
```

- **Dura**: alvo entra no plano antes do pai; falha de resolução/execução do
  alvo falha o pai. Condição falsa remove a aresta (com registro no plano).
- **Opcional**: alvo só entra se já selecionado por outra via (raiz, grupo,
  aresta dura) ou por flag explícita de inclusão; falha do opcional não
  falha o pai. É integração, não dependência. Uso real: zsh → bat/lsd/memy/fzf.
- **Aresta de candidato** (§2.4): `requires = { ... }` dentro do candidato;
  só vale se aquele candidato for o escolhido. Uso real: builds git do
  nsxiv exigem gcc/make/pkgconfig/libs; o candidato nativo não.
- Ciclo de arestas duras é erro de validação. Alvo inexistente é erro,
  exceto receita de manifest para nó inexistente (§5).

### 2.3 Condição de host: predicado-valor

Condição é predicado sobre fatos do host, como **valor** com sintaxe
natural, não chamada de função nem `if` sobre variáveis do ambiente:

```lua
when.linux  when.darwin  when.windows        -- os / família
when.unix   when.android
when.arch   when.fedora  when.suse  when.void  when.openwrt   -- família de distro
when.ubuntu  when.linuxmint  when.opensuse_leap  when.opensuse_tumbleweed  -- distro
when.ubuntu("22.04")  when.opensuse_leap("15.6")   -- distro + versão (chamável)
when.cpu.x86_64  when.cpu.aarch64           -- dimensões sem nome plano seguro
when.libc.glibc  when.libc.musl

when.linux + when.darwin                    -- ou
when.linux * when.cpu.x86_64 * when.libc.glibc   -- e
when.unix - when.android - when.openwrt     -- e-não (exclusão)
-when.android                               -- negação
```

Álgebra: `+` disjunção, `*` conjunção, `-` diferença (a e não b), `-a`
negação. Precedência é a do Lua (`*` antes de `+`/`-`); parênteses quando
a leitura pedir. Operadores são metatables sobre valor imutável que carrega
a árvore do predicado: continua sendo dado inspecionável. O core lista as
condições do plano, explica inclusão/exclusão de cada nó/candidato,
detecta condição impossível (ex.: `when.linux * when.windows`, versão
contraditória da mesma distro) como erro de validação, e responde "o que
muda neste host?" sem reexecutar o arquivo.

Nomes planos são vocabulário fechado e curado (os, família, família de
distro, distro); dimensões cujos valores colidiriam ou não têm nome plano
seguro ficam qualificadas (`when.cpu.*`, `when.libc.*`). Hífen vira
underscore (`opensuse-leap` → `when.opensuse_leap`); o valor canônico no
plano/lock é o id original. Nome desconhecido é erro de avaliação
fail-closed com arquivo/linha e sugestão do nome próximo — `when.lnux`
nunca vira `nil` silencioso. Predicado de distro é chamável com versão
exata; sem chamada, qualquer versão.

Semântica: fato desconhecido torna o predicado falso e gera diagnóstico
no plano (fail-closed para candidato; aresta condicional é omitida com
registro). Condição aparece em três lugares, sempre com a mesma
semântica: aresta, candidato (`when = ...`) e hook.

Vocabulário fechado: os, cpu, libc, família, família de distro, distro,
versão de distro, android. Nome/dimensão nova exige caso real (regra de
contenção da RFC). `arch` plano é a família Arch; arquitetura de CPU é
`when.cpu.*`, sem colisão.

### 2.4 Candidato

Candidato é uma forma concreta de instalar uma ferramenta, construída pelo
construtor do seu kind. Identidade do candidato é `(kind, label)`; label é
obrigatório quando há mais de um candidato do mesmo kind na receita e é o
que o plano/lock referencia.

```lua
cand.aur("ctpv-fork", { when = arch })
cand.github("can1357/oh-my-pi", "omp-linux-{arch_any}", {
  label = "linux", checksum = ..., scope = "user", when = ...,
})
cand.git("https://github.com/nsxiv/nsxiv.git", {
  label = "leap", rev = "...", build = { ... }, requires = { ... }, when = ...,
})
```

Campos comuns a todo candidato: `label`, `when`, `requires` (arestas de
candidato), `scope` onde aplicável. O restante é vocabulário do kind (§3),
validado pelo contrato do adapter daquele kind: campo desconhecido é erro,
não é ignorado. Candidato nunca retorna plano autorizado; ele propõe, o
core concede (§6).

Placeholders em templates (`asset`, `url`): `{version}`, `{arch}` (cpu
canônica: x86_64/aarch64), `{arch_any}` e `{os_any}` (grafias que o
upstream usa, resolvidas pelo core a partir dos fatos do host). Placeholder
desconhecido é erro de validação. Placeholder não evolui para expressão.

### 2.5 Receita: extend, only, ordered

Receita é a contribuição do manifest para uma ferramenta. Três formas, e a
distinção substitui `method_only` + `candidate_order`:

```lua
d.extend("jq", { cand.asdf(...) })     -- soma aos candidatos do depends
d.only("usql", { cand.aur(...), ... }) -- conjunto fechado: exatamente estes
d.ordered("nsxiv", { ..., cand.native() }) -- fechado e ordem é a da lista
d.native_names("hypr", { pacman = "hyprland" }) -- altera o candidato nativo
```

- `extend`: candidatos somam aos contribuídos pelo depends (`simple`/
  `:native`). Uso real: bat/lsd/zoxide/starship/just ganham cargo sem perder
  o nativo; jq ganha asdf.
- `only`: conjunto fechado. Nada é sintetizado — nem fallback nativo
  escondido. É o `method_only` estrutural: a lista *é* o conjunto, não uma
  segunda declaração que pode divergir dele. 24 usos reais de `method_only`
  viram `only`; receitas explícitas sem `method_only` (br, omp, matugen)
  também são `only`, porque lista explícita nunca sintetizou fallback.
- `ordered`: como `only`, mas a ordem da lista é autoritativa e vence a
  política de preferência. Único uso real: nsxiv, builds git rotulados antes
  do nativo. `cand.native()` sem argumentos referencia o candidato nativo
  contribuído pelo depends.
- `native_names`: cria o candidato nativo se o depends não contribuiu um
  (hypr, fd, taskwarrior) ou altera nomes por gerenciador do existente
  (sqlite3, python3, nodejs, nsxiv-build-*). Gerenciador não citado usa o
  nome do depends, ou o da ferramenta. Substitui as chaves soltas
  `pacman =`/`apt =`/`brew =` no topo da receita e `pkg_overrides` dentro do
  candidato nativo — um só lugar, um só nome. Dentro de `only`/`ordered`,
  `cand.native { pacman = "...", ... }` é o mesmo conceito como candidato.
- Receita pode carregar metadados: `tags = { "aur-helper" }` (rótulo de
  seleção/política, sem semântica de instalação) e `post_install` (§2.7).
- Bundle de ecossistema é açúcar que expande para candidatos na avaliação:
  `d.python("organize-tool")` → pipx/uv/pip com o mesmo pacote (sem nome:
  pacote = ferramenta, caso buku); `d.node { package = "...", bin = "omp" }`
  → npm/pnpm/bun com alias de binário. Bundle é lista achatada dentro da
  receita. Morrem os buckets `python =`/`node =` e a string
  `"omp@npm:..."`: o que era conhecimento escondido do core vira expansão
  visível no plano materializado.

### 2.6 Política e ordem de candidatos

```lua
policy = d.policy {
  default_manager = "native",
  aur_helper = "paru",
  prefer = { "native", "aur", "cargo", ... },
}
```

- `prefer` é prefixo de preferência, não allow-list: kinds omitidos seguem
  na ordem canônica do core, que cobre **todos** os kinds — morre a verruga
  de `nix` sem slot canônico que obrigava listá-lo.
- Ordem de tentativa de uma receita: candidatos elegíveis (condição
  verdadeira) ordenados por (1) posição em `prefer`/canônica do kind,
  (2) ordem de declaração como desempate dentro do kind. `ordered` ignora
  (1). `only`/`extend` não ordenam: quem ordena é a política do depends,
  porque preferência é decisão de quem declara, não de quem conhece.
- Fallback entre candidatos só ocorre com prova de ausência de mutação,
  como hoje (RFC §6). Candidato que mutou e falhou exige reconciliação,
  não tentativa do próximo.

### 2.7 Hook, build e código arbitrário

Três conceitos distintos, todos dado (argv), nenhum executa na avaliação:

```lua
d.hook({ "wt", "config", "shell", "install" }, when.unix)  -- post_install
d.step { "make", "CC=gcc" }                                          -- passo de build
d.step({ "make", "install" }, { privilege = "sudo" })                -- elevação declarada
d.shell('GOROOT_BOOTSTRAP="$(go env GOROOT)" ./src/make.bash')       -- shell explícito
```

- **Hook** (`post_install` da receita): roda após instalação bem-sucedida de
  qualquer candidato da receita; condição própria por hook resolve o caso
  wt unix/windows. Falha de hook é registrada e reportada; não desfaz a
  instalação nem apaga ownership.
- **Passo de build** (dentro de candidato git): argv estruturado, executado
  no diretório do clone, em sequência. `sudo` nunca aparece dentro do argv:
  elevação é `privilege = "sudo"`, concedida ou negada pelo core e visível
  no plano. Uso real: ctpv, nvim, golang.
- **Shell**: `d.shell("...")` é o único lugar onde string de shell existe, e
  é nomeado como tal. Único uso real: bootstrap do Go, que precisa de
  command substitution. Build, hook e shell são código arbitrário: exigem o
  gate existente (`--allow-arbitrary-code`) e aparecem no plano como
  necessidade `arbitrary_code`. Sem gate, candidato que os exige é
  inelegível com diagnóstico — não falha silenciosa nem execução escondida.

### 2.8 Integridade: checksum e assinatura

```lua
checksum = d.checksum.sidecar()                          -- sha256:auto de hoje
checksum = d.checksum.index(url, { format = "sha256sum" }) -- arquivo agregado
-- ausência de checksum: permitido, digest do artefato vai para o lock
```

- `sidecar`: core busca o arquivo de somas publicado junto ao asset e
  verifica. `index`: busca o arquivo agregado na URL declarada e procura a
  entrada do asset. Verificação é do core; candidato só declara onde.
- Ambos são TOFU (mesma origem do artefato): plano e `validate --strict`
  reportam `W_AUTO_CHECKSUM`, como hoje. Ausência de checksum (nvim, fzf,
  zellij — releases sem somas aproveitáveis) é estado explícito e
  diagnosticado, com digest registrado no lock na primeira instalação.
- **Assinatura (hipótese, sem uso real nos arquivos)**: declaração pode
  exigir verificação mais forte (`:sign(d.slsa { identity = ..., issuer = ... })`);
  nunca mais fraca que o default. Se o kind não verifica, plano falha
  fechado. Fica fora da conversão até haver caso real.

### 2.9 Ownership e footprint

Ownership é do core (RFC §6); candidato declara footprint esperado:

- Gerenciador de pacotes (native, aur, cargo, ...): remoção delegada ao
  gerenciador com identidade normalizada registrada. Footprint é auditoria.
- Artefato (github/http/appimage): `entrypoints = { cmd = "path/no/arquivo" }`
  declara comandos expostos; `strip_components` e `scope`
  (`"user"`/`"system"`) declaram onde pousa. Entrypoints são possuídos.
- Build git com instalação manual: `owns = { "/usr/local/bin/ctpv", ... }`
  lista exata do que a remoção pode apagar — nunca diretório compartilhado
  amplo. Alternativa de arquivo único: `artifact` + `extract_to` + `binary`
  (nsxiv).
- `ownership = d.ownership.delegated("pacman")`: outro gerenciador é dono
  (paru via makepkg). Depengine não apaga nada; remoção é do delegado.
  Ausência de `owns` num build que instala fora do prefixo é erro de
  validação, não permissão implícita.

## 3. Vocabulário por kind

Kinds com uso real. Assinatura é posicional para o essencial, tabela de
opções nomeadas para o resto. Todo kind aceita `label`/`when`/`requires`.

| Kind | Construtor | Opções próprias |
|---|---|---|
| native | `cand.native({ pacman = "x", ... }, opts?)` | `sources` (ex.: `d.source.brew_tap(nome, url)`) |
| aur | `cand.aur(pkg, opts?)` | — |
| cargo | `cand.cargo(pkg)` / `cand.cargo_git(url)` | — |
| go | `cand.go(pkg)` | — |
| npm / pnpm | `cand.npm(pkg)` / `cand.pnpm(pkg)` | — |
| asdf | `cand.asdf(pkg, { backend = "aqua" })` | `backend` |
| conda | `cand.conda(pkg, { channels = {...} })` | `channels` |
| nix | `cand.nix(pkg, { source = "github:..." })` | `source` |
| choco / scoop / cask | `cand.choco(pkg)` etc. | — |
| flatpak | `cand.flatpak(pkg, { remote = "flathub" })` | `remote` |
| snap | `cand.snap(pkg, { confinement = "classic" })` | `confinement` |
| github | `cand.github(repo, asset, opts)` | `checksum`, `scope`, `entrypoints`, `strip_components` |
| http | `cand.http(url, opts)` | idem github |
| appimage | `cand.appimage(repo, asset, opts)` | `binary`, `scope`, `desktop` |
| msi | `cand.msi(repo, asset, opts)` | `product_name` |
| dmg | `cand.dmg(repo, asset, opts)` | `app` |
| git | `cand.git(url, opts)` | `rev`, `build`, `owns`, `artifact`/`extract_to`/`binary`, `ownership` |

Bundles (açúcar, expandem na avaliação): `d.python(pkg?)`,
`d.node { package = ..., bin = ... }`.

**Hipóteses** (sem uso real; não entram na conversão): versão/faixa na
declaração (`d.tool("python", "3.14.8")`, prefixo), opções de ecossistema
(features de cargo, scripts de npm), definição de adapter/manager novo em
Lua (o `manager { ... }` do protótipo npm), segredos escopados por host.
Cada uma entra quando um caso real a exigir, pela regra de contenção.

## 4. API completa (superfície)

```lua
local d = require("depengine")

-- depends.lua
d.depends { policy = ..., <nó>... }
d.policy { default_manager = ..., aur_helper = ..., prefer = {...} }
d.simple { "nome", ... }
d.tool(nome)  d.group(nome, { nó... }?)
  :native(pkg)  :dependency_only()
  :requires(nome | d.edge(nome, condição), ...)
  :optional(nome, ...)
d.edge(nome, condição)

-- condições: predicados-valor (§2.3)
d.when.linux/.darwin/.windows/.unix/.android
d.when.<família-de-distro>  d.when.<distro>  d.when.<distro>("versão")
d.when.cpu.<arch>  d.when.libc.<libc>
-- operadores: a + b (ou)   a * b (e)   a - b (e-não)   -a (não)

-- manifest.lua
d.manifest { allow_new_tools = false, <receita>... }
d.extend(nome, { candidato|bundle... }, metadados?)
d.only(nome, { candidato|bundle... } | bundle, metadados?)
d.ordered(nome, { candidato... }, metadados?)
d.native_names(nome, { gerenciador = "pacote", ... })
d.python(pkg?)  d.node { package = ..., bin = ... }
metadados = { tags = {...}, post_install = { d.hook(argv, condição?), ... } }

-- candidatos
d.candidate.<kind>(...)            -- tabela do §3
d.checksum.sidecar()  d.checksum.index(url, { format = ... })
d.source.brew_tap(nome, url)
d.step { argv... }  d.step({ argv... }, { privilege = "sudo" })
d.shell("comando")
d.hook({ argv... }, condição?)
d.ownership.delegated(gerenciador)
```

Métodos de nó retornam o nó (encadeáveis) e são imutáveis: cada chamada
produz valor novo. Construtor com campo desconhecido, tipo errado ou
placeholder inválido é erro de avaliação com arquivo/linha.

## 5. Merge depends × manifest

1. Depends é dono da intenção: nó que só existe no manifest é ignorado com
   diagnóstico (`allow_new_tools = false`, padrão). Com `true`, vira nó
   implícito selecionável. Uso real: usql-bin/gomi-bin ignorados até a
   identidade ser trocada no depends.
2. Candidatos do depends (`simple`, `:native`) e do manifest se combinam
   conforme a forma da receita: `extend` soma, `only`/`ordered` substituem
   o conjunto (arestas e metadados do nó permanecem), `native_names` altera
   o candidato nativo por gerenciador (manifest vence por gerenciador;
   gerenciador não citado mantém o nome do depends).
3. Duas receitas para a mesma ferramenta, ou candidato duplicado
   `(kind, label)` no conjunto final, é erro — exceto o nativo alterado por
   `native_names`, que é o mesmo candidato.
4. Arestas são só do depends e dos candidatos; manifest não cria aresta de
   ferramenta. Tags e hooks são só do manifest.
5. Proveniência de cada valor final aponta para o arquivo que o declarou;
   plano mostra origem quando depends e manifest contribuem para o mesmo nó.

## 6. Necessidades e concessão

Candidato não declara `needs` à mão quando é derivável: rede a partir de
repo/URL, escrita a partir de scope/entrypoints/owns/extract_to, elevação a
partir de `privilege`/scope system, código arbitrário a partir de
build/hook/shell. O plano mostra solicitado × concedido × imponível ×
efetivo (RFC §5); restrição obrigatória não imponível bloqueia. Segredo
nunca vai em env de processo filho (**hipótese**: escopo por host, sem uso
real). `delegates_execution` de gerenciadores que executam código de pacote
(aur, cargo, npm) é fato do adapter do kind, não declaração da receita.

## 7. Escapes do relatório anterior: destino de cada um

| Escape | Destino no modelo |
|---|---|
| `requires_when` por aresta | `d.edge(nome, condição)` (§2.2) |
| `optional_requires` | `:optional(...)` com semântica definida (§2.2) |
| `method_only` | aposentado: `only` é o conjunto fechado (§2.5) |
| `candidate_order` + labels | aposentado: `ordered` + `label` no candidato (§2.5) |
| `method_prefer` | `policy.prefer`, prefixo; ordem canônica cobre todos os kinds (§2.6) |
| buckets `python =`/`node =` | bundles `d.python`/`d.node` que expandem visível (§2.5) |
| chaves `pacman =`/`apt =` soltas, `pkg_overrides` | `d.native_names` / `cand.native { ... }` (§2.5) |
| vocabulário por kind (checksum_url, entrypoints, managed_paths, confinement, remote, product_name, desktop, channels, rev, extract_to, binary, sources, source) | opções nomeadas do construtor do kind (§3); `managed_paths` vira `owns`, `checksum_url`+formato vira `checksum.index` |
| build arbitrário e `bash -c` | `d.step` argv, `privilege` fora do argv, `d.shell` nomeado e gated (§2.7) |
| `post_install` condicional | `d.hook(argv, condição)` (§2.7) |
| tags | metadado de receita, sem semântica de instalação (§2.5) |
| grupos Tuckr-only | `d.group` sem candidato; grupo pode se instalar (§2.1) |
| `sha256:auto` | `checksum.sidecar()`/`index()`, TOFU diagnosticado (§2.8) |
| `allow_new_tools` ausente | padrão `false` explícito no manifest (§5) |
| comentários de decisão | sobrevivem como comentário; formato não os substitui |

Nenhum conceito do caso real ficou sem forma nomeada; nenhum escape genérico
(tabela livre) é necessário na conversão.

## 8. O que o spike precisa provar

Viabilidade do destino, não desenho novo. Critérios de aceitação do modelo:

1. **Equivalência**: avaliar `depends.lua`+`manifest.lua` deste modelo
   produz o mesmo plano normalizado que os TOML atuais, para um conjunto de
   hosts representativo (Arch, Ubuntu 22.04, Fedora, openSUSE Leap 15.6,
   Void, macOS, Windows, musl) — incluindo seleção por grupo, arestas
   condicionais/opcionais e ordem de candidatos.
2. **Pureza e limites**: avaliação sem IO, com limite de tempo/memória;
   helper recursivo ou tabela abusiva é interrompido com diagnóstico.
3. **Determinismo e proveniência**: mesma entrada, mesmo plano materializado;
   cada valor rastreável a arquivo/linha; replay offline a partir do lock.
4. **Concessão**: plano mostra necessidades derivadas e concessão; shell,
   sudo e build sem gate tornam o candidato inelegível, nunca executam.
5. **Ergonomia eliminatória**: autor real escreve uma receita nova (github
   com sidecar, git com build) neste modelo sem consultar o TOML; se for
   mais difícil que hoje, o modelo falhou mesmo com equivalência.
6. **N = 0**: nenhum conceito específico de ecossistema novo no core além
   dos construtores de kind já existentes como adapters.

Fora do spike: distribuição de adapters, sandbox multiplataforma completo,
assinatura, versões/faixas e definição de manager novo — hipóteses até um
caso real as exigir.
