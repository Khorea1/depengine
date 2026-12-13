# Simplificação além da revisão 2

Três cortes, todos removendo redeclaração — nenhum remove capacidade.

## 1. `native = "qsv"` dentro de `tool("qsv", ...)` é eco

```lua
tool("qsv", { native = "qsv" })
tool("nodejs", { native = "nodejs" })
tool("zsh", { native = "zsh", requires = {...} })
```

Quando o nome nativo é igual à identidade, declarar é ruído. Regra: ferramenta sem candidato declarado ganha candidato nativo de mesmo nome por default; `native = "outro"` só quando difere, `native = false` quando não existe. Isso apaga a maioria dos `native =` do arquivo e funde `tool "x"` com `tool("x", {native="x"})` numa forma só.

## 2. Lista de strings é ferramenta

```lua
native { "zathura", "w3m", ... }
tool "matugen"
tool "hypr"
```

Hoje há três formas para "ferramenta simples": lote native, `tool "nome"` e `tool("nome", {native="nome"})`. Com o corte 1, sobra uma: string solta na lista do depends é ferramenta de mesmo nome. `tool(...)` só aparece quando há opções. O lote `native {}` some junto — era só agrupamento visual, e comentário faz isso.

```lua
return depends {
  "zathura", "w3m", "rofi", "mpv", -- ...
  "matugen", "hypr", "fd", "fzf",
  tool("lf", { requires = { edge("nsxiv", when.unix - when.android - when.openwrt) } }),
}
```

## 3. Grupo de build não precisa repetir prefixo nem `dependency_only`

```lua
group("nsxiv-build", {
  tool("nsxiv-build-gcc", { native = "gcc" }),
  ...
})
```

Dentro de grupo, membro declarado herda `dependency_only` (já é regra sua) e o nome pode ser curto, qualificado pelo grupo: `gcc` dentro de `nsxiv-build` é `nsxiv-build/gcc`, endereçável assim de fora. E com o corte 1, `tool("gcc", {native="gcc"})` vira só `"gcc"` quando o pacote tem o mesmo nome, ou `gcc = "gcc"`... na verdade membro com pacote diferente é par nome/pacote:

```lua
group("nsxiv-build", {
  "gcc", "make", "git",
  pkgconf = "pkgconf-pkg-config",
  gif = "giflib-devel",
  webp = "libwebp-devel",
})
```

Tabela Lua já é mapa nome→pacote; não precisa de construtor para isso.

## O que eu não cortaria

- `edge` explícito: condição em aresta é onde a semântica mora, esconder custa auditabilidade.
- `policy` no topo: preferência global visível é boa.
- Comentários por ferramenta: são a documentação do porquê, valem as linhas.

## Efeito estimado

depends: 121 → ~85 linhas, com uma forma só para ferramenta simples. manifest ganha menos: o corte 1 apaga `native` ecoado nas receitas, o resto é vocabulário de kind que não some sem perder informação.

A tese continua a mesma: simplicidade vem de não redeclarar o que o core já sabe — nome igual, default óbvio, agrupamento visual. Cada forma a menos é uma decisão a menos para quem escreve e uma ambiguidade a menos para quem lê.
