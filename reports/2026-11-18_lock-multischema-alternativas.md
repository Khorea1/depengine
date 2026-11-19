# Isolamento de lockfiles entre schemas: alternativas e decisão recomendada

Data: 2026-11-18  |  Base auditada: `7816f6921dce515ff36d4958a955d59eee7077dc`  |  Beads: `dep-q43`

## Pergunta e escopo

A correção anterior proposta para a colisão de dois schemas no mesmo diretório
foi derivar um nome de lock por arquivo (`schema.toml` -> `depengine.lock`,
`desktop.toml` -> `desktop.toml.lock`). Essa correção **não está no snapshot
restaurado**: `internal/lock/lock.go:DefaultPath` ainda devolve `depengine.lock`
para qualquer nome de schema. O objetivo desta revisão é escolher uma
solução escalável e mantenível sem confundir *lock de intenção de projeto* com
*ownership de instalações físicas globais*.

### Fatos verificados no código

- `internal/lock/lock.go:DefaultPath` usa exclusivamente o diretório do schema;
  portanto dois schemas no mesmo diretório escrevem o mesmo lock por padrão.
- `internal/app/update.go:130-140` admite `--lock` para escolher um caminho;
  `install`, `upgrade`, `status`, `audit`, `doctor`, `sbom` e o helper de
  `install` usam `lock.DefaultPath` sem a mesma seleção explícita. Há **oito**
  arquivos de produção em `internal/app` que fazem essa chamada.
- `internal/app/helpers.go:98-174` reconhece três nomes-padrão e resolve os
  schemas para caminhos absolutos limpos, mas não resolve symlinks. O input
  diretório conserva a regra `<dir>/schema.toml`.
- `internal/lock/lock.go:821-891` valida hashes de métodos, fontes,
  receitas e entradas esperadas na projeção para frozen v2. Um lock de outro
  schema não é, automaticamente, aceito como equivalente quando as intenções
  divergem. Entretanto não existe um identificador explícito estável do
  projeto no formato `Lock`.
- `internal/lock/lock.go:188-247` escreve via arquivo temporário, `Sync` e
  rename atômico. Isso evita um documento parcialmente escrito, mas **não**
  serializa a transação de leitura + resolução + escrita. Dois `update`
  concorrentes do mesmo lock podem perder atualizações; isso requer teste
  de interleaving antes de confirmar o comportamento.
- `internal/state/state.go` usa um estado global do usuário com
  `Tools map[string]ToolState`, `SchemaPath` singular e `RootRequested bool`.
  Separar lockfiles não isola instalações ou reivindicações globais.
- ADR-001 preserva lock v1 legível, usa v2 como projeção operacional e
  exige cobertura integral. Não se deve introduzir campos incompatíveis
  nem alterar a autoridade do plano apenas para mudar nomes de arquivos.

## Alternativas

| Estratégia | Escalabilidade com muitos schemas | Manutenibilidade | Segurança/compatibilidade | Decisão |
|---|---|---|---|---|
| A. Único `depengine.lock` por diretório, como hoje | Não representa múltiplas intenções independentes | Muito simples | Colisão silenciosa entre schemas; comportamento atual | Rejeitar como política para diretórios multi-schema |
| B. Único lock + erro quando existem vários schemas | Funciona somente quando há um schema ativo | Simples | Falha segura; impede o caso de uso desejado e descoberta de arquivos nem sempre é exaustiva | Medida provisória possível, não solução final |
| C. Lock determinístico por basename do schema | Custo O(1) por schema; arquivos independentes | Simples, sem formato novo | Renomeação exige mover lock; colisões de aliases/casing e migração precisam ser tratadas | **Recomendado agora**, com testes e resolução centralizada |
| D. Caminho explícito (`--lock` em todo comando ou config do schema) | Flexível e estável após rename se path não mudar | Requer contrato compartilhado e documentação | Fácil errar configuração; schema v1 não tem campo dedicado | Complemento útil de C: CLI simétrica; campo no schema apenas se necessário |
| E. Identidade persistente de projeto + lock por ID | IDs estáveis frente a rename, mas duplicação/clonagem precisa ser definida | Migração/versionamento e novas regras de autoria | Necessário para ownership multischema futuro, não comprovadamente necessário para nomear locks | Adiar para a arquitetura de reivindicações globais |
| F. Um lock multiplexado com seções por projeto | Cresce em arquivo único; aumenta contenção e conflitos Git | Mais complexo, altera representação v1/v2 e merging | Um update parcial pode afetar projeções alheias; locking transacional obrigatório | Rejeitar nesta etapa |
| G. Banco de locks global do usuário | Lookup eficiente, mas acopla projetos ao host | Alta complexidade de sincronização e backups | Quebra portabilidade de locks versionados no Git | Rejeitar como substituto de lock de projeto |

**Não usar hash do conteúdo inteiro do schema como nome do arquivo.** Uma
alteração legítima de versão/método muda o nome do lock e perde a relação com
os pins anteriores, precisamente quando o `update` precisa consultar o lock.

## Recomendação incremental

1. **Separação determinística, sem estado adicional.** Reservar
   `depengine.lock` para `schema.toml` e derivar `<basename>.lock` para
   schemas de nomes alternativos. O nome deve ser função apenas do **caminho
   selecionado**, não da quantidade de schemas descobertos naquele momento:
   adicionar um segundo schema não pode mudar silenciosamente o lock do
   primeiro. Definir também comportamento para nomes diferindo apenas em
   maiúsculas/minúsculas e para symlinks, com testes multiplataforma.
2. **Ponto único para seleção de lock.** Resolver o schema e, em seguida,
   resolver o lock uma única vez por comando. Encaminhar esse caminho para
   `update`, `install`, `upgrade`, `status`, `audit`, `doctor`, `sbom`, export e
   sincronização pós-instalação. A opção `--lock` existente em `update` é
   inadequada enquanto leitores não puderem consumir o mesmo arquivo; ou
   torná-la simétrica ou restringir/documentar seu escopo até isso acontecer.
3. **Migração explícita e fail-closed.** Não inferir nem copiar automaticamente
   um `depengine.lock` legado para qualquer `<basename>.lock`: quando coexistem
   schemas, a origem de um lock antigo pode ser ambígua. Exibir diagnóstico
   e comando de migração manual; congelado deve falhar se o lock esperado não
   existir. Preservar v1 e v2 e não incluir ID obrigatório de projeto agora.
4. **Concorrência por caminho de lock.** Separação por nome elimina escrita
   cruzada entre schemas diferentes, mas duas instâncias com o mesmo schema
   ainda podem fazer `load -> resolve -> save` simultaneamente. Implementar
   locking/CAS por arquivo em uma issue própria, sem serializar todos os
   schemas num mutex global. Garantir que o bloqueio cubra a transação
   inteira, ou detectar mudanças e refazer o cálculo antes de persistir.
5. **Projetos vs instalações globais.** Um lock independente não pode conceder
   ownership nem autorizar remoção de ferramentas de outros projetos. Resolver
   em camada separada de reivindicações, identidade física, exclusividade e
   compatibilidade (`dep-vd0`, `dep-xfg`, `dep-1xv`). Isso não pertence a
   `lock.DefaultPath`.

### Critérios antes de consolidar o caminho por basename

- Dois schemas no mesmo diretório conseguem `update` e `install --frozen-lockfile`
  em sequência e em ordem inversa, sem tocar um no lock do outro.
- `update --lock caminho` produz um arquivo que o comando seguinte
  efetivamente consegue consumir; nenhuma opção de escrita fica órfã.
- Renomeação: teste e diagnóstico claros para lock antigo ausente.
- Symlinks/case-insensitive: comportamento definido, não suposto.
- `--profile` conserva projeção v2 integral por schema, sem herdar cobertura
  de outro schema; lock v1 segue suportado.
- `remove`/`undo` e ownership global continuam explicitamente **fora** do
  alcance desta correção, sem reivindicar segurança inexistente.

## Ferramentas e verificação

- Inspeção seletiva: `.dev/architecture/index.yaml`,
  `units/state-and-lock.yaml`, `flows/update.yaml`, `flows/install.yaml`,
  ADR-001, `internal/lock/lock.go`, `internal/app/helpers.go`,
  `internal/app/update.go`, `internal/app/install.go`,
  `internal/state/state.go`.
- Navegação: `tilth grok DefaultPath`, `tilth grok ValidateFrozen`,
  `tilth --callers DefaultPath`; busca AST com `ast-grep` para definição e
  `filepath.Join(...)`. Referências cruzadas verificadas por busca literal.
- `go test ./internal/lock -run 'TestDefaultPath|TestValidateFrozenV2ChecksRecipeDigest' -count=1` passou com Go 1.27.4 do project pack.
- Nenhuma implementação foi alterada neste relatório: **recomendação para
  revisão**, não ADR aceita nem prova de comportamento concorrente.
