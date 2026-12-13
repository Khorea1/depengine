# Lua no depengine — discussão de desenho

Estado: **discussão e desenho, nada implementado.** Nenhum código Lua roda no depengine hoje; os arquivos `.lua` aqui são protótipos de superfície. O próximo passo é um spike como prova de viabilidade do modelo alvo revisão 2, não como exploração cega: o destino está formalizado, o spike testa se ele é implementável com pureza, limites e segurança.

## Ordem de leitura

1. [proposta-inicial.md](proposta-inicial.md) — a ideia original: depengine como engine, adapters Lua externos, substituir TOML.
2. [rfc-001.md](rfc-001.md) — RFC 001: externalização de adapters e execução controlada. Adapters descrevem e propõem; o core Go valida, autoriza, executa e reconcilia. TOML preservado nesta fase; configuração programável é RFC 002, adiada.
3. [prototipos/](prototipos/) — protótipos-alvo originais (`npm-original.lua`, `ripgrep-original.lua`, `acme-original.lua`): máxima simplicidade de uso a custo de complexidade de desenvolvimento.
4. [prototipos-v2.md](prototipos-v2.md) e [prototipo-consolidado.md](prototipo-consolidado.md) — revisão dos protótipos: remover redeclaração, sondas declarativas, `needs` em vez de `permissions`, declaração explícita e adapter denso.
5. [depends-desenho.md](depends-desenho.md) e [depends-alternativas.md](depends-alternativas.md) — a ponta do usuário (`depends.lua`), casos inspirados no mise e alternativas que usam Lua como linguagem, não como TOML traduzido.
6. [conversao-relatorio.md](conversao-relatorio.md) — conversão de um manifest/depends reais (903 linhas de TOML) para o protótipo: onde escala, onde não coube. Resultado considerado insatisfatório; foi o que motivou formalizar o modelo antes de qualquer spike.
7. [modelo-alvo.md](modelo-alvo.md) — modelo formal derivado do caso real: aresta como valor, receita em três formas, condição como predicado-valor inspecionável (`when.linux + when.macos`), fail-closed, proveniência e concessão.
8. [modelo-alvo-revisao-2.md](modelo-alvo-revisao-2.md) — revisão 2, a superfície vigente: sem namespace, grupo como abstração única, receita fechada por padrão. Arquivos convertidos em [prototipos/depends-revisao-2.lua](prototipos/depends-revisao-2.lua) e [prototipos/manifest-revisao-2.lua](prototipos/manifest-revisao-2.lua).
9. [simplificacao-proposta.md](simplificacao-proposta.md) — proposta posterior de simplificação adicional (nome igual como default, string solta como ferramenta), ainda não incorporada à revisão 2.

## Decisões registradas

- Adapter propõe, core decide: avaliação pura, sondas/evidências coletadas pelo core, verificação de hash/assinatura no core.
- Capacidades pedidas pelo adapter (`needs`), concedidas por política, com degradação visível onde não há isolamento real.
- Modelo alvo antes do spike; spike como prova de viabilidade e equivalência de plano, com ergonomia de autoria como critério eliminatório e N=0 de escapes específicos de ecossistema no core.
- Condição como dado inspecionável, não `if` solto: auditabilidade acima de concisão na declaração.

## Divergências registradas

- Avaliação impura com evidência registrada vs. sondas declarativas: resolvido a favor de evidência registrada e pinada, mantendo ergonomia.
- Restrição vs. liberdade do usuário: default estreito com escape visível; disciplina não forçada (analogia PKGBUILD/AUR).
- Verboso e claro vs. conciso e denso: clareza na declaração, concisão no adapter.
- `native` com contrato por arquivo e indexação dinâmica de predicados: pontos de atenção da revisão 2.

## Próximos passos

1. Spike de viabilidade do modelo revisão 2: npm, Go e apt como teste adversarial, mais os casos reais dominantes (github-release com sidecar, git build, native com overrides).
2. Equivalência de plano TOML vs. Lua em hosts representativos.
3. Só então decidir linguagem final, congelar API e planejar migração com coexistência.
