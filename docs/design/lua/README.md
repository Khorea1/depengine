# Depengine — externalização e autoria

**Estado: proposta de consolidação (Sião), para revisão na PR #189.**
O [leitor experimental e exemplos executáveis](uso.md) cobrem projeto,
manifesto e catálogo. O [adapter externo npm](npm.md) já executa com TOML e Lua.
A [RFC 001](rfc-001.md) continua sendo a referência da fronteira de extensão.
A revisão 2 e os demais documentos registram experiências, não APIs congeladas.
Esta proposta reduz o primeiro corte; não revoga funcionalidades atuais.

## Objetivo

O usuário declara o que precisa. Receitas descrevem como obter. Adapters
conhecem ecossistemas; Go decide, autoriza, executa e reconcilia.
Medir desacoplamento e ergonomia, não apenas linhas ou adoção de Lua.

## Dois cortes independentes

**A — extensão.** Manter TOML e o modelo normalizado. Carregar um adapter
local fixado por digest, com descritor e avaliação pura (pedir evidência,
concluir ou falhar). Hipótese: bridge para `AdapterV2`, não outro planner.
O [registry de execução](../../../internal/exec/registry.go) já é injetável,
mas o [contrato de método](../../../internal/methodkind/methodkind.go)
também precisa admitir o novo kind: registrar apenas um adapter não basta.
Investigar um registro coerente de contrato + implementação antes da
validação, sem especialização por ecossistema no Go.

**B — autoria.** Entrada opcional que normaliza para o mesmo modelo,
independente de A. A proposta consolidada é o
[schema do manifesto individual v0](schema-manifesto-v0.md); a
[consolidação anterior](autoria-manifest.md) registra os ensaios que levaram
a ela:

```lua
return {
  name = "fd",
  strategies = { { method = "cargo", pkg = "fd-find" } },
}
```

Exemplo aceito pelo leitor experimental de manifesto individual.
Definição não instala; identidade não implica candidato. Necessidade sem
resolução é erro. A lista reúne corpo e ordem, fecha a
seleção e substitui a política de alternativas herdada. Reuso por funções comuns; condições
externas inspecionáveis. Os builders dos ensaios anteriores ficam no histórico.
Preservar arestas, grupos selecionáveis, opcionais, ordem, rótulos, overrides,
proveniência e semântica vigente, ou registrar divergência deliberada.

## Invariantes

- Avaliação pura, determinística e limitada; evidência coletada pelo core.
- Operações estruturadas e autorizadas pelo consumidor; restrição obrigatória
  não imponível bloqueia. Não confundir capacidade semântica com permissão.
- Presença, ausência comprovada e estado desconhecido distintos; erro de
  observação não é ausência. Risco omitido não reduz proteção.
- Integridade, lock, journal e atribuição de ownership no core.
  Pré-existência não concede ownership; mutação incerta exige reconciliação;
  fallback exige prova de ausência de mutação. Sem remoção sem autoridade.
- N=0: sem conhecimento novo de ecossistema no Go na solução final.

## Prova mínima e critérios de rejeição

1. A: npm externo vs. npm Go, com as mesmas fixtures e plano normalizado:
   resolução, observação, instalação/remoção, autorização negada, estado
   pré-existente, falha com efeito incerto e replay. Comparar também o contrato
   de scripts e a operação efetiva, não só argv de instalação simplificado.
2. A: segundo ecossistema, sem recompilar após a instalação do bridge.
   Opam é candidato exploratório de Sofia, não escolha cega nem elegibilidade
   confirmada. Duas receitas distintas; registrar todo escape ou repetição.
3. B: comparar TOML e autoria candidata, mantendo adapters Go. Usar casos
   reais e adversariais; distinguir baseline observada de contrato desejado
   conforme [protocolo de equivalência](protocolo-equivalencia.md).
4. Só combinar A+B se passarem independentemente. Rejeitar se houver perda
   de garantias, duplicação do planner, dependência de conhecimento por
   ecossistema no core ou ausência de ganho relevante. Não congelar API antes.

## Fora do primeiro corte

Frameworks manager/artifact obrigatórios, builders, namespace automático,
novas APIs de patch/extend remoto, registro remoto e distribuição de adapters.
Substituição explícita e composição local bastam para explorar autoria.
Preservar o merge e os rótulos existentes enquanto a migração não for decidida.
Autoria independente/cega pode medir ergonomia posteriormente; não bloqueia
a prova técnica inicial.

## Histórico (evidência, não contratos concorrentes)

- [Proposta inicial](proposta-inicial.md), [RFC 001](rfc-001.md),
  [protótipos](prototipos/), [v2](prototipos-v2.md), [consolidado](prototipo-consolidado.md).
- [Depends: desenho](depends-desenho.md), [alternativas](depends-alternativas.md),
  [conversão real](conversao-relatorio.md), [modelo alvo](modelo-alvo.md),
  [revisão 2](modelo-alvo-revisao-2.md), [simplificação A/B](simplificacao-proposta.md).
- [Autoria: depends](autoria-depends.md), [manifesto v0](schema-manifesto-v0.md),
  [manifesto: consolidação anterior](autoria-manifest.md),
  [composição](autoria-manifest-composicao.md), [adapters](autoria-adapters.md),
  [experiência de extensibilidade](experiencia-extensibilidade.md).
- [Sião: subtração](https://github.com/Khorea1/depengine/pull/189#issuecomment-7681002498)
  e [Sofia: convergência](https://github.com/Khorea1/depengine/pull/189#issuecomment-7681018591).

A [prova de paridade com npm real](npm.md) cobre o primeiro ecossistema.
A generalização para outros métodos e a aprovação da proposta seguem em aberto.
