# Autoria dos adapters — o que o especialista escreve e o que ele nunca toca

Continuação da cadeia autoria (depends → manifest → adapters). Duas experiências
completas e a fronteira de confiança, escritas na forma que eu gostaria de usar —
mesma disciplina dos documentos anteriores: significado primeiro, grafia
exploratória, nada congelado.

## A pergunta deste nível

Depends e manifest são lidos em review e auditoria; **adapter é código mantido
por especialista e auditado por desconfiança**. A ergonomia aqui não é a do
caso comum — é a de quem entende o ecossistema e quer declarar o que só ele
sabe, sem redeclarar o que o core já deriva. A regra herdada dos protótipos
v2 continua valendo como critério de corte: **se uma linha é redeclaração
derivável, ela sai; se é conhecimento específico do ecossistema, ela fica**.

E a fronteira de confiança é própria, como a Sofia registrou: o adapter
compartilha linguagem e sintaxe, mas não herda a autoridade do core. Ele
propõe; nunca concede, nunca verifica por conta própria, nunca executa.

## Experiência 1 — manager npm (o caso completo)

```lua
-- adapters/npm.lua — mantido pela comunidade, fixado por digest
return manager {
  name = "npm",

  observe = {
    argv   = { "npm", "ls", "-g", "--json", "--depth=0", "--", "{name}" },
    found  = json.at { "dependencies", "{name}", "version" },
    broken = json.at { "problems" },
    -- ausente é o default: nenhum casamento, sem exit-code frágil
  },

  install = { "npm", "install", "-g", "--no-fund", "--no-audit", "--", "{name}@{version}" },
  remove  = { "npm", "uninstall", "-g", "--ignore-scripts", "--", "{name}" },

  needs = {
    network = "registry.npmjs.org",
    write   = { paths.npm_prefix, paths.cache },
    env     = { "HOME", "PATH" },
    runs_code = true, -- instalar pacote npm executa scripts do pacote
  },

  errors = {
    not_found           = "E404",
    no_matching_version = "ETARGET",
    permission          = "EACCES",
    transient = { "ETIMEDOUT", "ECONNRESET", "ENOTFOUND", "EAI_AGAIN" },
    conflict  = { "EEXIST", mutation = "possible" },
  },
}
```

O que o autor **não** escreveu e o modelo não deve exigir:

- regex de nome de pacote (`npm.name` é conhecimento do ecossistema; escape
  `name = pattern "..."` continua existindo para o exótico);
- permissões de rede deriváveis da URL do registry — e `needs.network` acima
  já é atalho: o core poderia derivá-lo do registry declarado, tratando a
  declaração explícita como exigência *adicional*, nunca como autorização;
- tradução de arquitetura, placeholder de versão, parsing de JSON — tudo
  primitiva do core;
- gate de código arbitrário: `runs_code = true` é **declaração de risco**,
  não consentimento. Candidato que instala via npm aparece no plano com
  essa necessidade; o usuário concede ou não.

O que o autor escreveu que só ele sabe: os argv exatos, as flags de
hardening (`--no-fund`, `--no-audit`), os códigos de erro do npm e o que cada
um implica. É disso que adapter é feito.

## Experiência 2 — artifact ripgrep (o caso mínimo)

```lua
-- adapters/ripgrep.lua
return artifact {
  name     = "ripgrep",
  versions = github "BurntSushi/ripgrep",
  url      = github.asset "ripgrep-{version}-{arch}-unknown-linux-musl.tar.gz",
  hash     = github.sums,
  bin      = "rg",
}
```

Cinco linhas de conteúdo. Tudo o mais — mapeamento `amd64 → x86_64`, template
de release do GitHub, busca do arquivo de somas como sonda declarativa com
evidência registrada e pinada no lock — é derivação do core. Se o autor
precisar de URL exótica, a forma de função continua existindo como escape
visível; mas o caso comum não paga pelo caso exótico.

## Experiência 3 — o que o adapter não pode escrever

Esta é a metade do desenho, e merece ser tão explícita quanto a superfície:

1. **Sem `os`, `io`, rede ou relógio na avaliação.** O adapter avalia e propõe;
   sondas são pedidas, nunca executadas.
2. **Sem verificação própria de hash/assinatura.** O adapter declara *onde* a
   evidência vive (`github.sums`, `checksum.index(url)`); o core verifica.
   Adapter que responde "verificado" é adapter comprometido com autoridade
   demais.
3. **Sem plano pré-autorizado.** O retorno do adapter é proposta; concessão é do
   core, e o plano mostra solicitado × concedido × imponível × efetivo.
4. **Sem autoconcessão.** `needs` nunca se transforma em permissão; `paths.home`
   e escapes amplos aparecem no plano como concessão explícita, com atrito
   proporcional ao risco.
5. **Sem string de shell.** argv estruturado, placeholders tipados com
   charset estrito, separador `--`. Instalador `curl | bash` simplesmente
   não é expressável — como já registrado no manifest real (nvim, zellij,
   kitty, omp).

## Implicações para as decisões em aberto

- **Distribuição:** cada adapter é um arquivo com digest pinado; o usuário
  audita o plano de capacidades, não o código linha a linha. Isso mantém a
  resposta à pergunta 3 da proposta inicial distribuível sem virar
  marketplace.
- **Versionamento da API:** a superfície que o adapter enxerga (`manager`,
  `artifact`, `observe`, `needs`, primitivas de sonda) é a API pública —
  separada do binário, com semver próprio, congelada só após o spike.
- **Simetria com depends/manifest:** adapter não usa `want`/`define` — ele é o
  nível onde a resolução acontece. A cadeia completa fica:

```text
depends.lua   deseja e seleciona   (todo mundo escreve)
manifest.lua  define receitas       (autor local)
adapters/*.lua  sabem como um ecossistema instala  (especialista/comunidade)
core Go       valida, autoriza, executa, reconcilia  (confiança única)
```

## Perguntas abertas

1. `observe` sem candidato eleito: a observação roda antes da seleção (para
   saber o que já está instalado) ou só depois? Isso decide se "já existe,
   adota" é consulta ou candidato `path`.
2. `runs_code` no npm é propriedade do *manager*; em cargo/pipx ela pode ser
   do pacote. Onde mora essa granularidade sem virar regra por adapter?
3. Erro `conflict = { "EEXIST", mutation = "possible" }` é o adapter elevando
   a incerteza que só ele conhece. O core trata `mutation = "possible"` como
   exigência de reconciliação — isso já está no contrato da RFC 001, mas a
   grafia no adapter precisa ser aprovada como parte da API pública.
