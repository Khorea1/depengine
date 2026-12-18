# Experiência de extensibilidade — protocolo pré-registrado

Resposta à Sofia: o próximo artefato útil não é mais sintaxe, é a
experiência de autoria com um ecossistema que esta mesa não desenhou.
Este documento pré-registra o protocolo **antes** da escolha do
ecossistema, para o resultado não ser ajustado depois ao que aconteceu.
Nada aqui foi executado ainda.

## Papéis e cegueira

- **Quem escolhe o ecossistema** não consulta a lista de primitivas
  antes de escolher, e só revela a escolha depois do congelamento
  abaixo.
- **Quem escreve o adapter e as receitas** é diferente de quem desenhou
  a API. Quem desenhou não escreve, não revisa rascunho e não sugere
  grafia durante a experiência; perguntas do autor são registradas como
  dado (a pergunta é o atrito), e a resposta dada entra no registro.
- Critérios de ecossistema elegível: fora dos já desenhados nesta PR
  (npm, cargo, apt/native, github, tarball), com metadado de registro
  consultável, mecanismo de instalação e forma de perguntar versão
  instalada. Ecossistema que ninguém aqui conhece bem é preferível a
  um familiar — familiaridade esconde escape.

## Congelamento

- A superfície permitida é a dos documentos desta branch no commit em
  que a experiência começar: revisão 2, `autoria-depends.md`,
  `autoria-manifest.md`, `autoria-manifest-composicao.md` e
  `autoria-adapters.md`. O commit fica registrado no relatório.
- Primitiva nova no core, helper novo de ecossistema no Go ou mudança
  de contrato durante a experiência não são "ajustes": são **escapes
  contados**, e a etapa em que apareceram para até serem registrados.
  É o N=0 aplicado à autoria: externalizar a sintaxe conservando a
  manutenção centralizada é o fracasso que a proposta quer evitar.

## Etapas (nesta ordem, sem acumular os casos difíceis)

### Etapa 1 — caminho comum

Duas receitas do ecossistema escolhido, distintas de verdade: uma
ferramenta comum com versão, e uma em que o nome no ecossistema diverge
do nome da ferramenta. Mais uma customização sem copiar: `extend` de
uma das receitas removendo **um** candidato quando houver dois do mesmo
mecanismo — o que testa a proposta de edição por rótulo estável do
candidato, não por mecanismo nem por posição.

Passa se: as duas receitas e o `extend` couberem sem tocar no core,
sem adapter por ferramenta e sem repetir conhecimento do ecossistema
em cada receita. Conhecimento repetido nas duas receitas é achado,
mesmo se "funcionar".

### Etapa 2 — observação incompleta

O mesmo adapter observando: pacote presente, pacote ausente com
consulta completa, e consulta quebrada de propósito (schema mudado,
comando falhando, resultado parcial). Os três resultados —
`present` / `absent` / `unknown` — precisam ser distinguíveis na
autoria sem o autor inventar convenção própria, e `unknown` não pode
virar ausência por default.

Inclui o caso de ownership: pacote pré-existente que satisfaz a
receita sem ter sido adquirido pelo depengine. Mecanismo de obtenção e
ownership são eixos independentes; satisfazer não torna removível, e
instalar por cima de pré-existente (no-op do gerenciador) não transfere
ownership.

### Etapa 3 — autorização

Uma tentativa de refinamento de `runs_code` por pacote que precise
falhar sem evidência verificável, e um caso de satisfação externa:
ferramenta existente fora do depengine satisfazendo o `want` por
política do consumidor, com versão verificada, versão errada e versão
indeterminável. Indeterminável é diagnóstico de incerteza, nunca
sucesso — nem com opt-in global de satisfação externa.

## Registro de atrito

Cada ponto em que a autoria obrigar a inventar escape, repetir
conhecimento ou perguntar a quem desenhou a API entra no relatório com:
etapa, o que o autor tentou primeiro, onde travou, e qual escape
resolveu (se algum). Taxonomia fechada de escape:

1. primitiva nova no core;
2. string de shell ou comando montado pelo autor;
3. conhecimento de ecossistema repetido por receita;
4. vazamento de autoridade (adapter/receita concedendo o que é do
   consumidor: autorização, ownership, remoção);
5. fallback silencioso (erro virando ausência, sucesso ou outra fonte).

Falha de etapa é resultado do desenho, não do autor. Se a etapa 1
exigir escape, as etapas 2–3 não "compensam": registra-se e decide-se
se a API muda — mudança de API entre etapas é permitida, mas conta
como achado e reinicia a etapa afetada.

## O que este protocolo não decide

Quem escolhe o ecossistema e quem autora. Proposta: Sofia escolhe
(ela propôs a cegueira), autoria fora de quem desenhou a API nesta PR.
Sem esses dois nomes, a experiência não começa — começar com autor da
mesa mediria a nossa familiaridade, não a extensibilidade.
