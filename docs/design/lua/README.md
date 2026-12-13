# Lua no depengine — discussão de desenho

Estado: **discussão e desenho, nada implementado.** Nenhum código Lua roda no depengine hoje; os arquivos `.lua` aqui são protótipos de superfície. A correção de rumo registrada em `autoria-depends.md` mudou o próximo passo: antes do spike, fechar como o modelo se apresenta ao usuário, do nível inferior ao superior — depends, manifest, adapters.

## Ordem de leitura

1. [proposta-inicial.md](proposta-inicial.md) — a ideia original: depengine como engine, adapters Lua externos, substituir TOML.
2. [rfc-001.md](rfc-001.md) — RFC 001: externalização de adapters e execução controlada. Adapters descrevem e propõem; o core Go valida, autoriza, executa e reconcilia. TOML preservado nesta fase; configuração programável é RFC 002, adiada.
3. [prototipos/](prototipos/) — protótipos-alvo originais (`npm-original.lua`, `ripgrep-original.lua`, `acme-original.lua`): máxima simplicidade de uso a custo de complexidade de desenvolvimento.
4. [prototipos-v2.md](prototipos-v2.md) e [prototipo-consolidado.md](prototipo-consolidado.md) — revisão dos protótipos: remover redeclaração, sondas declarativas, `needs` em vez de `permissions`, declaração explícita e adapter denso.
5. [depends-desenho.md](depends-desenho.md) e [depends-alternativas.md](depends-alternativas.md) — a ponta do usuário (`depends.lua`), casos inspirados no mise e alternativas que usam Lua como linguagem, não como TOML traduzido.
6. [conversao-relatorio.md](conversao-relatorio.md) — conversão de um manifest/depends reais (903 linhas de TOML) para o protótipo: onde escala, onde não coube. Resultado considerado insatisfatório; foi o que motivou formalizar o modelo antes de qualquer spike.
7. [modelo-alvo.md](modelo-alvo.md) — modelo formal derivado do caso real: aresta como valor, receita em três formas, condição como predicado-valor inspecionável (`when.linux + when.macos`), fail-closed, proveniência e concessão.
8. [modelo-alvo-revisao-2.md](modelo-alvo-revisao-2.md) — revisão 2, a superfície vigente: sem namespace, grupo como abstração única, receita fechada por padrão. Arquivos convertidos em [prototipos/depends-revisao-2.lua](prototipos/depends-revisao-2.lua) e [prototipos/manifest-revisao-2.lua](prototipos/manifest-revisao-2.lua).
9. [simplificacao-proposta.md](simplificacao-proposta.md) — proposta posterior de simplificação adicional; cortes 1 e 3 rejeitados por medição na PR, variante preservada como evidência em [prototipos/depends-simplificado.lua](prototipos/depends-simplificado.lua).
10. [protocolo-equivalencia.md](protocolo-equivalencia.md) — protocolo de equivalência: taxonomia de divergências, gates A/B/C e o bit Inferred/Explicit. Instrumento posterior, não governa o desenho da autoria.
11. [autoria-depends.md](autoria-depends.md) — correção de rumo: depends como lista de necessidades (`want`), não de mecanismos. Experiências de lista mínima, condições e perfis.
12. [autoria-manifest.md](autoria-manifest.md) — manifest como receitas: ripgrep simples, node com alternativas reais e `match`, personalizada com `define` + `want` separados.
13. [autoria-adapters.md](autoria-adapters.md) — adapter como código de especialista auditado por desconfiança: manager npm, artifact ripgrep e a fronteira do que o adapter nunca escreve.

## Decisões registradas

- Adapter propõe, core decide: avaliação pura, sondas/evidências coletadas pelo core, verificação de hash/assinatura no core.
- Capacidades pedidas pelo adapter (`needs`), concedidas por política, com degradação visível onde não há isolamento real.
- Modelo alvo antes do spike; spike como prova de viabilidade e equivalência de plano, com ergonomia de autoria como critério eliminatório e N=0 de escapes específicos de ecossistema no core.
- Condição como dado inspecionável, não `if` solto: auditabilidade acima de concisão na declaração.
- Depends é primordialmente lista de necessidades; definição de ferramenta é exceção visível. Separar arquivos é organização, não exigência do modelo; adapter mantém fronteira de confiança própria.

## Divergências registradas

- Avaliação impura com evidência registrada vs. sondas declarativas: resolvido a favor de evidência registrada e pinada, mantendo ergonomia.
- Restrição vs. liberdade do usuário: default estreito com escape visível; disciplina não forçada (analogia PKGBUILD/AUR).
- Verboso e claro vs. conciso e denso: clareza na declaração, concisão no adapter.
- `native` com contrato por arquivo e indexação dinâmica de predicados: pontos de atenção da revisão 2.
- Operadores de condição (`+`/`*`/`-`) vs. formas nomeadas (`any`/`all`/`not`): decide-se com teste de leitura, não por argumento.

## Próximos passos

1. Responder as duas experiências de manifest pendentes da Sofia (customizar receita de registro sem copiá-la; reutilizar família de receitas com parâmetros).
2. Resolver as três perguntas abertas da autoria dos adapters (observação antes/depois da seleção; granularidade de `runs_code`; grafia de `mutation = "possible"` na API pública).
3. Spike de viabilidade: npm, Go e apt como teste adversarial, mais os casos reais dominantes (github-release com sidecar, git build, native com overrides).
4. Equivalência de plano TOML vs. Lua em hosts representativos; só então decidir linguagem final, congelar API e planejar migração com coexistência.
