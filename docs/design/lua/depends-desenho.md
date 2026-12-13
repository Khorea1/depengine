# depends.lua — a ponta do usuário

O adapter diz como instalar qualquer coisa daquele ecossistema. O `depends.lua` diz o que este projeto quer, com que restrições. Quem declara não precisa saber como; quem sabe como não decide o quê.

## Forma básica

```lua
return depends {
  ripgrep = "15",          -- qualquer 15.x
  python  = "3.14.8",      -- exatamente esta
  node    = "latest",
  go      = prefix "1.20", -- 1.20.x, sem subir para 1.21
}
```

Versão é string com semântica declarada: `"15"` é faixa, `"3.14.8"` é exata, `prefix` é explícito quando a faixa não é óbvia. Nada de operador escondido.

## Restrições e condições

```lua
return depends {
  ripgrep = { "15", os = { "linux", "macos" } },
  node    = { "24", postinstall = run "corepack enable" },
}
```

- `os` restringe onde a ferramenta é exigida; fora dessas plataformas ela nem entra no plano.
- `postinstall` não é string de shell: `run` recebe argv ou comando conhecido, executa dentro das mesmas permissões concedidas à instalação, e aparece no plano. Hook arbitrário continua existindo, mas como declaração visível, não como texto solto.

## Origem explícita

```lua
return depends {
  ["npm:github:owner/repo"] = { ref = "main" },
  node = path "/opt/homebrew/opt/node@24",   -- já existe, só adotar/verificar
}
```

- Prefixo de ecossistema (`npm:`, `cargo:`, `aqua:`) escolhe o manager; sem prefixo, o core resolve pelo registro de adapters.
- `path` declara ferramenta externa gerenciada por outro: o depengine verifica presença/versão, não instala nem remove. Ownership continua do core: adotado não vira propriedade.

## Opções do ecossistema

```lua
return depends {
  ["cargo:sqlx-cli"]   = { "latest", features = { "postgres", "rustls" } },
  ["cargo:cargo-edit"] = { "latest", default_features = false },
}
```

Opções específicas passam pelo contrato do adapter: o manager declara quais opções aceita e o que cada uma implica (`runs_code`, rede, compilação). Opção desconhecida é erro de plano, não silêncio. É aqui que `options` do adapter e a declaração se encontram.

## Assinatura e integridade exigidas

```lua
return depends {
  ["aqua:google/osv-scanner"] = {
    "2.6.0",
    sign = slsa {
      identity = "https://github.com/slsa-framework/slsa-github-generator/.github/workflows/generator_generic_slsa3.yml@refs/tags/v2.1.0",
      issuer   = "https://token.actions.githubusercontent.com",
    },
  },
}
```

Quem declara pode **exigir** verificação mais forte que o default do adapter; nunca mais fraca. Se o adapter não consegue verificar SLSA, o plano falha fechado dizendo isso, em vez de instalar sem verificar. A verificação em si é do core, como na RFC; a declaração só fixa a expectativa (identidade e emissor esperados).

## O que fica de fora de propósito

- Lógica condicional arbitrária no `depends.lua` além de `os`/plataforma declarados. Se o projeto precisa computar a lista de ferramentas, isso é geração de arquivo, não declaração — mantém o plano reproduzível a partir do arquivo.
- Versão flutuante sem pin no lock: `"latest"` resolve na primeira vez e o lock fixa; atualizar é comando explícito.
- Postinstall com rede ou escrita fora do prefixo da ferramenta: precisa declarar `needs` próprio, visível no plano.

## Ponta a ponta

```text
depends.lua  --(o quê, restrições)-->  core  --(plano, permissões, lock)-->  execução
adapter.lua  --(como, necessidades)-->  core
```

Três arquivos, três papéis: declaração do projeto, conhecimento do ecossistema, e o core no meio validando os dois. Nenhum dos dois arquivos executa nada sozinho.
