# reports/

Active reports: audits, reviews, verification records, spikes, and
council/investigation output. Naming: `<kind>-<slug>-<YYYY-MM-DD>.<ext>` with
`kind` in `report` `audit` `verification` `spike` `council` `investigation`.
Finished or superseded reports move to
[`../archive/reports/`](../archive/reports/) with a date-first name.

| Report | Purpose |
|--------|---------|
| `report-scalability-planning-2026-10-16.md` | Custo de parse/planejamento por candidato, CPU vs I/O, achado do portão de código arbitrário sobre candidatos inelegíveis e veredito de trabalho para catálogo/import (preliminar, não é ADR) |
| `report-spike-catalog-identity-2026-10-17.md` | Identidade de candidato sob especialização por host (spike `pyx`), medição dos forks do gate e desfecho das decisões do mantenedor (preliminar, não é ADR) |
| `report-spike-pyx-catalog-cost-2026-10-18.md` | Custo do manifest × tamanho do catálogo (eager quadrático por go-toml vs lookup plano), inventário dos caminhos de carga (D2) e identidade do lookup (spike `pyx`, rodada 2) |
| `report-catalog-lookup-2026-10-25.md` | dep-ixd.3: paridade e custo do backend de catálogo por lookup |
| `report-update-projection-2026-10-25.md` | Refactor de `dep-ixd.10`: remove decodificações redundantes da projeção v2 no `update`; ganho de ~8–11% em 5.000 ferramentas, sem mudança de lock (preliminar, não é ADR) |
| `report-graph-frontier-2026-10-27.md` | `dep-ixd.12`: `SortGraph`/`Analyze` passam a usar fronteira incremental de grau zero; ganho de 1,7× a 23,7× em 1.000/5.000 nós e fan-in 5/20, com oráculo de equivalência da varredura anterior (preliminar, não é ADR) |
| `report-scalability-round2-2026-10-25.md` | Segunda rodada de escalabilidade: custo de `update`/`lock` (v1 vs projeção v2) e de `why`/`explain` com 5.000 ferramentas, além de grafo denso (5.000 nós, fan-in 5 e 20); hot spots candidatos sem otimização aprovada (preliminar, não é ADR) |
| `report-identity-contract-matrix-2026-11-08.md` | dep-avu.5: efeitos por identidade URL/versão/checksum/destino/scope/origem/revisão/ordem, distinções MethodsHash vs projeção v2 vs recipe_digest e lacunas de cobertura observada |
| `report-observation-compliance-matrix-2026-11-08.md` | dep-avu.7: evidências por adapter para Present/Absent/Unknown/Broken, protocolos de inventário Scoop/Chocolatey/Flatpak, smokes e limites por capacidade |
| `report-recovery-ownership-matrix-2026-11-08.md` | dep-avu.6: transições WAL/ownership, cobertura comportamental e subprocesso de interrupção/restart no executor |
| `report-recipe-corpus-metrics-2026-11-08.md` | dep-ixd.13/9: corpus público licenciado, métricas enumerado/catálogo, autoria canônica, proveniência e limites de medição |
| `report-dep-ixd11-diagnostics-performance-2026-11-08.md` | dep-ixd.11: custos why/graph por fase, amostras 100/1.000/5.000, preservação de validação global e resultados de performance |
| `auditoria_depengine_2026-11-08.md` | Auditoria arquitetural estática que originou o plano consolidado dep-avu |
| `verification-catalog-p1-2026-11-08.md` | Evidências integradas de correção e validação dos P1 de catálogo dep-avu.1 e dep-avu.2 |
| `report-msi-registry-2026-11-08.md` | dep-avu.4: correção de leitura do Registry, comparação de alternativas e lacuna de validação nativa no Windows |
| `report-spike-oci-resolver-2026-11-08.md` | dep-avu.8: avaliação de candidato para resolução de digest OCI |
| `report-spike-codecs-2026-11-08.md` | dep-avu.9: avaliação independente de leitores XZ e Zstandard |
| `report-audit-method-metadata-2026-11-08.md` | dep-avu.10: inventário de metadados de métodos e consumidores |
| `audit-worktree-inventory-2026-10-19.md` | Quais worktrees locais já estavam integradas em `master` e quais carregam trabalho real não integrado; inclui as rodadas de 2026-10-19 e 2026-10-25, esta última com `fix/beads-front-b` classificada como superseded e o trabalho de `fix/front-a-artifacts` encerrado nos PRs #165/#166 |
