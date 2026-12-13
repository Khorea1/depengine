# Autoria do manifest — três receitas

Resposta ao próximo passo proposto pela Sofia: desenhar o manifest a partir
de uma receita simples, uma com alternativas reais e uma personalizada.
Grafias exploratórias, nada congelado. O depends não muda quando a receita
ganha outro mecanismo de obtenção.

## Princípios herdados da discussão

- `define` nunca cria raiz; só `want` (ou seleção) instala.
- Definir inline no depends e definir no manifest são a mesma linguagem de
  receitas; localização não concede confiança nem autorização.
- Registro remoto é fonte explicitamente configurada, nunca busca global
  automática por nome; ambiguidade exige desambiguação declarada.
- Versão: literal é exata por padrão; faixa é explícita e tipada pelo
  mecanismo que sabe interpretá-la. `"15"` sozinho não promete `15.x`.

## 1. Simples — ripgrep

```lua
-- depends.lua
want "ripgrep"

-- manifest.lua (ou registro configurado)
define("ripgrep", {
  native { apt = "ripgrep", pacman = "ripgrep", brew = "ripgrep" },
  cargo "ripgrep",
  github("BurntSushi/ripgrep", "ripgrep-{version}-{arch}-unknown-linux-musl.tar.gz"),
})
```

Quem só quer o ripgrep escreve uma linha. A receita lista mecanismos em
ordem de preferência local; nenhum deles é sintetizado — candidato que não
está escrito não existe (a lição medida do corte 1: 25 identidades com
receita fechada ganhariam fallback nativo fantasma).

## 2. Alternativas reais — node

```lua
-- depends.lua
want("node", { version = "24", match = "major" })

-- manifest.lua
define("node", {
  native { apt = "nodejs", pacman = "nodejs", brew = "node@24" },
  tarball("https://nodejs.org/dist/v{version}/node-v{version}-{os}-{arch}.tar.xz",
          { checksum = index("https://nodejs.org/dist/v{version}/SHASUMS256.txt") }),
  path("/opt/homebrew/opt/node@24"),  -- adotar existente, sem possuir
})
```

`match = "major"` é declarado porque nem todo ecossistema é SemVer; quem
interpreta a faixa é o mecanismo, e mecanismo que não sabe interpretar
falha fechado em vez de chutar. `path` adota sem transferir ownership.

## 3. Personalizada — minha-ferramenta

```lua
-- depends.lua: definir não instala; want instala
define("minha-ferramenta", {
  git("https://example.invalid/minha-ferramenta.git", {
    build = { step { "make", "release" } },
    artifact = "minha-ferramenta",
  }),
})
want "minha-ferramenta"
```

Importar um arquivo de receitas não instala nada por acidente: sem `want`,
`define` é só conhecimento disponível. Hooks e build seguem a mesma
autorização estejam no depends ou no manifest.

## Seleção e condições

- `select = { dev, desktop }` soma às necessidades incondicionais; ausência
  de seleção é distinguível de seleção vazia.
- Condições: comparar leitura de operadores (`when.linux + when.macos`)
  contra nomes (`any(when.linux, when.macos)`) com leitores reais antes de
  congelar; a árvore inspecionável é a mesma nos dois casos.

## O que isto não resolve ainda

- Precedência entre registros configurados e receita local com mesmo nome.
- Como a receita declara que sabe interpretar `match` (capacidade do
  mecanismo vs. do adapter).
- Ergonomia de `define` repetido para dezenas de ferramentas: o manifest
  real do Felipe é o teste, não estes três exemplos.
