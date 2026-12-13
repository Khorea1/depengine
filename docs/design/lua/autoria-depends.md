# Autoria do depends — experiências antes de sintaxe

Correção de rumo registrada: desenhar primeiro como o modelo se apresenta ao usuário, do nível inferior ao superior — depends, manifest, adapters. Separação em arquivos é organização opcional; os papéis (desejar, definir, selecionar) são o contrato. Adapter mantém fronteira de confiança própria.

## A pergunta central

O depends é primordialmente uma **lista de necessidades**. Definição de ferramenta é papel secundário e opcional no mesmo arquivo, para o caso em que ninguém mais define. Quem só quer usar não deveria precisar saber como se obtém.

Três verbos, três intenções distintas:

```lua
want "ripgrep"     -- preciso desta ferramenta; resolução é problema do sistema
native "gcc"       -- quero especificamente o pacote nativo
group("dev", { "ripgrep", "gcc" })  -- composição de identidades
```

`want` não implica candidato nativo. Significa referência a uma receita disponível — do manifest, de um adapter, de um registro — com erro claro e sugestão se nada resolver. Isso dissolve a objeção ao açúcar de string: a string curta declara necessidade, não mecanismo.

## Experiência 1 — lista pessoal mínima

```lua
return depends {
  "ripgrep", "fd", "bat", "jq", "tmux", "mpv", "firefox",
}
```

String solta = `want`. Nada mais é obrigatório: sem versão, sem método, sem política. Se `bat` não resolver em nenhum registro conhecido, erro nomeia a ferramenta e sugere nomes próximos — fail-closed preservado, porque necessidade sem resolução é erro, não instalação inventada.

## Experiência 2 — ambiente de desenvolvimento com condições

```lua
return depends {
  want("ripgrep", "15"):only(when.linux + when.macos),
  want("node", "24"):after(run("corepack", "enable")),
  want("lf"):needs(edge("nsxiv", when.unix - when.android - when.openwrt)),
  native "gcc",
}
```

Versão, condição, hook e requisito são refinamentos da necessidade, não outra categoria. `native` aparece só onde o mecanismo é a intenção (compilador do sistema, biblioteca de build). Condição continua predicado-valor inspecionável.

## Experiência 3 — perfis com membros compartilhados

```lua
local dev = group("dev", { "ripgrep", "fd", "node", "gcc" })
local desktop = group("desktop", { "mpv", "firefox", "kitty" })

return depends {
  select = { dev, desktop },
  want("zsh"):needs("direnv"):optional("bat", "lsd"),
}
```

Grupo compõe identidades, não cria namespace. Membro compartilhado entre perfis é a mesma ferramenta, deduplicada. Selecionar perfil é escolher subconjunto; não selecionar nada instala as raízes declaradas.

## Onde a definição mora

Quando ninguém define a ferramenta, o depends pode definir inline — mas isso é exceção visível, não o caminho comum:

```lua
return depends {
  "ripgrep",
  define("minha-ferramenta", {
    github("owner/repo", "asset-{version}.tar.gz"),
  }),
}
```

Um arquivo só pode conter desejo, definição e seleção. Arquivos separados (depends/manifest) continuam possíveis como organização: manifest é, nesta leitura, um arquivo que só define; depends é um que só deseja e seleciona. A separação vira convenção, não exigência do modelo.

## O que isso muda nas discussões anteriores

- Açúcar de string deixa de ser ambíguo: string = necessidade, sempre. Referência dentro de grupo também é necessidade composta. Typo vira erro de resolução com sugestão, não candidato-fantasma.
- `tool` como identidade instalável sai do centro; o centro é a necessidade. Definição é `define`, explícita.
- Protocolo de equivalência continua válido depois, para provar que a nova superfície produz o mesmo modelo normalizado — mas não governa o desenho da autoria.

## Perguntas abertas

1. `want` com versão é faixa por default ou exata? A experiência 2 assume faixa (`"15"` = 15.x).
2. Resolução de `want` sem receita local: registro remoto é aceitável, ou só manifest/adapter local? Isso decide se erro de resolução é comum ou raro.
3. `define` inline pode declarar qualquer candidato, ou só os que não exigem confiança extra (adapter continua fora)?
