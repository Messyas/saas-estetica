# Dashboards e desempenho de leitura — DASH-01, ADM-01, PERF-01

Requisitos adicionais do MVP. Este documento define implementação futura, não recursos já existentes ou benchmarks realizados. Complementa [MVP.md](MVP.md), [IMPLEMENTATION.md](IMPLEMENTATION.md), [TESTING.md](TESTING.md) e [DESIGN_SYSTEM.md](DESIGN_SYSTEM.md). As listagens detalhadas seguem [TABLES.md](TABLES.md) (cursor server-side, lazy loading seletivo e testes de profundidade).

## 1. Dois painéis com escopos diferentes

Interpretação proposta de administrador: responsável pela plataforma SaaS, distinto do owner de uma clínica. O owner continua com a administração interna de sua própria clínica e nunca recebe acesso global.

| Escopo | Rota | Quem acessa | Conteúdo |
|---|---|---|---|
| Operacional (DASH-01) | GET /dashboard; agenda continua em / | Owner/operator/finance, com widgets autorizados e clínica selecionada | Agenda e presença, faltas, clientes com/sem compra, retornos, campanhas e tarefas, valores de vendas/recebido/a receber apenas com permissão financeira |
| Administrativo global (ADM-01) | GET /admin/dashboard; GET /admin/clinics | platform_admin, provisionado explicitamente pelo administrador local, sessão completa e MFA obrigatório | Clínicas ativas/inativas, membros ativos, adesão/atividade, totais de reservas, atendimentos, campanhas, filas de notificações, falhas, atraso de projeção e saúde operacional |
| Consolidação financeira global | GET /admin/dashboard (seção restrita) | platform_admin com permissão adicional platform_finance_read e finalidade aprovada | Total agregado das vendas/recebimentos/saldos das clínicas em BRL, distinção clara de receita do próprio SaaS (assinaturas não fazem parte do MVP) |

### ADM-01 — segurança e operação do administrador

- Separar autorização e navegação de /admin/* da autorização de clínica. Claims/papéis globais não são memberships. Owner não pode criar platform_admin, nem por campos ocultos, cookies, fragmentos HTMX ou alteração de URL. Provisionamento e revogação via administração local auditada; nenhuma credencial padrão. Permissão conferida a cada solicitação, inclusive fragmentos e filtros. MFA obrigatório e política de recuperação de administrador definida/testada antes de habilitar acesso. Login compartilhado é aceitável, mas sessão pendente ou sem MFA não abre admin.
- Lista de clínicas paginada com nome, ID, status, criação, quantidade de membros e atividade agregada. Permitir consultar detalhes operacionais da clínica sem abrir seus clientes, telefone, e-mail, prontuários, agenda nominal ou lançamentos individuais. Não implementar impersonation, acesso universal ao CRUD de clínicas ou exposição das métricas privadas. Ações de suspensão/reativação são opcionais e dependem de regra de negócio expressa; não apagar dados nem interromper clínicas automaticamente. Link de retorno à área de clínica somente se houver membership regular.
- Consolidar a partir de projeções globais, nunca a partir de HTTP interno chamando o dashboard de cada clínica. Filtros de período e status, clínica específica apenas para contagens operacionais permitidas (sem detalhamento financeiro individual por padrão). Não incluir dados pessoais nos read models globais; limitar cortes que exponham pessoa individual, evitar analytics de indivíduos.
- Mostrar clínicas cadastradas ativas/inativas na data de corte, clínicas com atividade no período (ao menos uma reserva criada, presença ou venda confirmada), usuários ativos = contas distintas com sessão completa utilizada no período (instrumentar evento agregado, sem logar e-mail). Definir cada métrica e não confundir atividade com assinatura paga. Totais de reservas/presenças por evento e período; contar contatos manuais como declarações, não mensagens entregues. Métricas da fila por estado e tempo do job mais antigo; fonte de saúde local agregada. Sem faturamento fictício, ARR, MRR, churn ou lucro até haver modelo real de assinatura/custos.
- Usar mês civil local de cada clínica quando consolidar valores comerciais (rotular essa convenção); métricas de infraestrutura/atividade global por UTC. Não misturar moedas; hoje BRL único. Unicidade de clientes de clínicas diferentes não implica pessoa única; se mostrar indicador, rotular "cadastros de clientes" ou "compradores por clínica". Não inferir identidades por telefone/e-mail.

### DASH-01 — painel da clínica

- Períodos hoje/mês/meses anteriores, profissional quando autorizado, resumo da agenda do dia, faltas, clientes ativos/compradores, a receber/vencidos, campanhas ativas, pendências e 1–3 KPIs prioritários. Cards adicionais em seções, com link para lista filtrada real; agenda permanece operacional e fonte de decisão para reserva.
- Dados financeiros e atributos restritos excluídos no servidor quando usuário não possui permissão (não apenas CSS). Operador não recebe valores sensíveis nem HTML oculto. A troca de clínica não pode reaproveitar resultado do escopo anterior.
- Detalhes atuais (próximos horários e alertas) por consultas curtas, indexadas, LIMIT explícito; indicadores históricos por projeções. Após ação, tela da entidade representa o resultado transacional confirmado, enquanto painel sinaliza atualização pendente; nunca usar saldo/KPI projetado para permitir uma baixa, vender pacote ou reservar horário.

## 2. Estratégia: read models + worker incremental no mesmo PostgreSQL

Adotar separação leve entre caminhos de escrita e leitura, inspirada em **CQRS** (sem event sourcing, mensageria, Redis ou bancos adicionais). A escrita preserva as regras do domínio; a leitura busca DTOs próprios para o dashboard. PostgreSQL e o worker do monólito são suficientes para o MVP. Não criar infraestrutura por padrão. Referência: [CQRS](https://learn.microsoft.com/azure/architecture/patterns/cqrs).

| Padrão | Aplicação |
|---|---|
| Query object / read repository | Consultas SQL explícitas para cada painel; ViewModel tipado, sem regra de domínio no template/handler |
| Projection / precomputed read model | Resumos diários/mensais e posição de saldo, materializados em tabelas normais com PK por escopo/período; índices orientados ao acesso |
| Transactional dirty queue (outbox) | Mudança de origem e sinalização da projeção afetada na mesma transação. Unicidade por bucket, geração monotônica, claim/lease, retries |
| Incremental recomputation | Recalcular somente buckets invalidados, em lote limitado; upsert absoluto idempotente, não acumular delta às cegas |
| Bounded read / batched query | Ler apenas colunas/linhas necessárias, evitar N+1 e consultas por card, usar paginação/keyset quando justificado |
| Reconciliation | Reconstrução explícita por escopo/período e conferência com fonte definitiva fora do handler |

```mermaid
flowchart TD
    A["Transação de negócio"] --> B["Dados definitivos"]
    A --> C["Buckets invalidados"]
    C --> D["Worker incremental"]
    B --> D
    D --> E["Projeções por clínica"]
    E --> F["Consolidação global"]
    E --> G["GET /dashboard"]
    F --> H["GET /admin/dashboard"]
```

### Modelo inicial (proposta, adaptar às migrations)

| Tabela | Chave e finalidade |
|---|---|
| dashboard_clinic_daily | (clinic_id, local_date); contagens e somas aditivas de eventos; opcional profissional em tabela separada com PK correspondente |
| dashboard_clinic_monthly | (clinic_id, month_start); compradores distintos, vendas válidas, somas, numeradores/denominadores e posição de saldo no corte requerido |
| dashboard_clinic_current | clinic_id; contagens atuais, filas, vencidos/a vencer e saldo atual (com instante de corte) |
| dashboard_admin_period | (period_kind, period_start, dimension_key); agregados globais permitidos, sem PII; tratar métricas de uso em UTC separadas da consolidação comercial por calendário local |
| dashboard_dirty | (projection_kind, scope_key, bucket_key); generation, requested_at, lease_until, attempts, next_attempt_at, error_code; preservar geração entre atualizações ou usar token único de versão |
| dashboard_refresh_state | escopo/bucket, published_generation, source_as_of, refreshed_at, status; indica cobertura, versão e erro, inclusive quando ainda não há dados |

Não materializar combinações arbitrárias de filtros. Começar pelos recortes efetivamente mostrados (clínica/dia/mês/global); filtros pontuais de detalhe consultam índices das tabelas de domínio. Para mês/profissional com métrica não aditiva que requira projeção, adicionar somente se necessário e medir. Campos monetários int64/BIGINT, checks/overflow; cálculo de proporções usa numerador e denominador, não média de médias. Compradores distintos no mês não são soma de compradores diários; usuários distintos em várias clínicas não são soma dos membros. Saldo é posição em um corte, não soma de saldos diários; devolução/estorno corrige competência e caixa nos respectivos períodos conforme FIN. Discrepâncias não devem desaparecer por arredondamento.

### Atualização, consistência e recuperação

1. Cada alteração relevante (reserva, chegada, venda, ajuste, pagamento, campanha, contato, adesão etc.) invalida atomicamente os buckets afetados junto da escrita. Mudança de data/profissional/origem invalida antigo e novo; venda ajustada revisa mês de venda, caixa no mês do reembolso e as posições de saldo afetadas. Para saldo histórico acumulado, propagar aos cortes materializados posteriores (em lotes), não só ao dia do evento. Vencimento/virada de dia e mês exigem tick mesmo sem escrita. Timezone novo exige rebuild do escopo afetado, não misturar calendários.
2. Worker integrado escaneia fila com lote e prazo limitados (tick inicial proposto de 5 s). Claim transacional único com lease e geração. Calcula valores absolutos a partir de leitura consistente da origem. Na publicação, conferir geração/lease e gravar todos os campos do bucket e seu estado em uma transação; se geração mudou durante cálculo, descartar resultado antigo e deixar pendente. Nunca apagar invalidation mais nova. Crash após claim recuperável após lease; replay não duplica totais.
3. A publicação da projeção local invalida o bucket global na mesma transação. Consolidação agrega só projeções locais necessárias; se dependências estiverem atrasadas, preservar o último snapshot válido e/ou exibir cobertura parcial explicitamente. Versionar os resultados e indicar data de corte e intervalo de freshness; várias queries de leitura na mesma transação read-only REPEATABLE READ quando necessário para consistência de snapshot. Não anunciar consistência instantânea entre o painel global e os locais.
4. UI informa "Atualizado às HH:mm", "Atualizando" quando houver pendências e "Dados desatualizados" em erro/atraso. Meta de freshness local p95 <= 30s e global <= 60s em carga de referência; acima disso sinalizar atraso. Sem snapshot válido, mostrar indisponível/pendente, jamais 0 inventado. Retry com backoff; alertar erro/idade da fila. Botão atualizar relê a projeção, não recalcula.
5. Backfill inicial e reconciliação periódica (proposta diária fora do pico, mais execução manual via comando administrativo local) em lotes limitados. Comparar com SQL de referência independente das projeções. Se divergência, registrar código seguro, invalidar/reconstruir e verificar reparo. Migração/teste de rebuild não bloqueia atendimento; dados antigos retidos até estado novo pronto. Não carregar toda base na memória. Nenhum handler GET inicia rebuild, REFRESH, worker ad hoc ou agregação histórica de tabelas transacionais.

Materialized views nativas são alternativa para relatórios estáveis de baixa frequência. PostgreSQL persiste seu resultado, mas REFRESH substitui o conteúdo; CONCURRENTLY tem requisitos de índice único e execução serial por view e não constitui atualização incremental. Por isso, preferir tabelas de projeção com invalidação por bucket nos painéis frequentemente alterados. [Materialized views](https://www.postgresql.org/docs/17/rules-materializedviews.html) · [REFRESH MATERIALIZED VIEW](https://www.postgresql.org/docs/17/sql-refreshmaterializedview.html).

## 3. SQL e padrões de performance — PERF-01

- Usar datas de corte calculadas no Go a partir do timezone; filtros timestamp em intervalo semiaberto, `clinic_id = $1 AND occurred_at >= $2 AND occurred_at < $3`. Evitar envolver coluna de timestamp indexada em função no WHERE quando filtro por faixa resolve.
- Índices compostos candidatos conforme consulta: appointments(clinic_id, start_at, id); appointments(clinic_id, professional_id, start_at); sales(clinic_id, confirmed_at, id); payments(clinic_id, received_at, id); alerts(clinic_id, status, due_at, id); dashboard_dirty(next_attempt_at, lease_until); PK de projeção por escopo/período. Verificar chaves estrangeiras, constraints, seletividade e ORDER BY. Índice parcial só se predicado e plano justificarem. Remover duplicações; medir custo de escrita, disco e autovacuum.
- `SELECT` explícito de colunas; LIMIT e cursor ordenável por data+id; nenhuma query dentro de loop por usuário/cliente/card/clínica. Consulta de painel não lê tabelas de fato para SUM/COUNT/COUNT DISTINCT histórico; sumarizar pequenos buckets pré-computados é permitido. Dados atuais limitados (ex. próximos 10 horários) podem ir à fonte indexada, e listagens detalhadas são rotas próprias com paginação.
- Reutilizar database/sql pool; definir MaxOpenConns, MaxIdleConns e tempos de vida conforme memória/conexões da VM, não abrir conexão por request. Context/deadlines e limitações de worker; evitar fan-out concorrente ilimitado. Medir db.Stats() e tempo de espera do pool; não usar SELECT * nem montar queries por concatenação de parâmetros. Usar rollback/close/rows.Err verificados.
- Query budget inicial por dashboard, incluindo authn/authz e statements SQL de negócio (não BEGIN/COMMIT): <= 5 queries SELECT na resposta inicial e <= 2 adicionais por fragmento independente, sem N+1; registrar também número global de consultas no carregamento da página e número de fragmentos. Abrir a tela várias vezes não enfileira processamento pesado. O global independe do número de clínicas em round-trips; nenhuma rede externa para produzir KPI.
- Não usar cache público/CDN para HTML autenticado. Read model persistente já é a otimização inicial. Cache in-process somente após benchmark justificar, com chave por clínica/role/filtros/período/versão, TTL limitado e invalidação testada; não cachear autorização. Nenhum Redis no MVP.

## 4. Critérios mensuráveis e evidências

Metas iniciais propostas, não SLA nem benchmark realizado. Rodar em ambiente descartável documentado. Seed determinístico de 100 clínicas, 10 mil clientes, 100 mil reservas, 50 mil vendas e respectivos pagamentos/ajustes em 24 meses; 1 clínica grande (distribuição desigual), IDs e dados fictícios. Comparar também fixture 10x menor. Medir após ANALYZE, processos e worker ativos, sem cache HTTP e sem redes externas. Repetir com 10 usuários simultâneos, 200 leituras por rota após aquecimento e teste separado de primeira leitura após reinício (descrever condições do cache de DB, não presumir disco frio).

| Métrica | Meta inicial |
|---|---|
| SQL p95 acumulado por resposta inicial | <= 50 ms local, na fixture alvo, excluindo conexão externa; medir espera de pool separadamente |
| HTTP p95 TTFB local de /dashboard e /admin/dashboard | <= 200 ms com dados prontos e 10 usuários concorrentes; p99 e erro também registrados |
| Query count | <= 5 SELECTs no carregamento inicial, independente de quantidade de clientes/clínicas; fragments dentro do limite |
| Freshness | local p95 <= 30 s, global p95 <= 60 s, inclusive processamento concorrente habitual; atraso visível |
| Write overhead e recursos | comparar p95 de writes com worker desligado/ligado e volume de CPU/RAM/IO/DB; ajuste proposto se overhead >20%, sem comprometer correção; registrar tamanho das projeções e fila |

Guardar planos `EXPLAIN (ANALYZE, BUFFERS)` de SELECTs de ambos os painéis e das consultas de projeção, linhas reais vs estimadas, scans, loops, buffers, sorting/temp IO. Não exigir index scan artificialmente (seq scan de tabela pequena pode ser apropriado); bloquear scans históricos ilimitados nos handlers e queries que crescem com cardinalidade de fatos. Executar EXPLAIN ANALYZE só em ambiente descartável; não executar mutações inadvertidamente. Instrumentar contagem e duração por operação com labels de baixa cardinalidade, sem SQL com valores pessoais. Opcionalmente habilitar pg_stat_statements no banco local se disponível. [EXPLAIN](https://www.postgresql.org/docs/17/using-explain.html) · [ANALYZE](https://www.postgresql.org/docs/17/sql-analyze.html) · [pg_stat_statements](https://www.postgresql.org/docs/17/pgstatstatements.html).

## 5. Testes obrigatórios adicionais

Suplemento da matriz TESTING.md. Escrever primeiro os testes de regra, depois projeção/invalidação, autorização e performance. Comparar projeções com consultas de referência independentes em fixtures fixas, não com a mesma função que as gerou.

| ID | Cenário | Resultado |
|---|---|---|
| DASH-01 | Clínica A/B de mesmo nome, roles diferentes, mudança de clínica, filtro e fragmento | Vê apenas seu escopo; operator não recebe dinheiro sequer no HTML; links abrem listas correspondentes |
| DASH-01 | Mês histórico, compra após virada, estorno posterior, pagamento parcial, comprador repetido em dias distintos | Projeções batem com FIN/CL; comprador distinto e saldo correto; sem soma dupla ou média de médias |
| ADM-01 | Owner, operator, finance, anônimo, MFA pendente, admin sem MFA, admin revogado, ID/filtro adulterado | Todos sem privilégio global legítimo rejeitados antes de leitura; role muda e efeito imediato; nenhuma elevação por membership |
| ADM-01 | Admin legítimo com e sem permissão financeira adicional, 2 clínicas, filtros | Total operacional esperado, dinheiro apenas se autorizado; sem dados pessoais nem detalhe financeiro de clínica; nenhum MRR fictício |
| ADM-01 | Conta atua em duas clínicas e mesmas informações de cadastro em clínicas distintas | Contagem de contas global distinta; cadastros por clínica rotulados; sem mesclar identidades |
| PERF-01 | Primeira leitura sem snapshot e snapshot desatualizado/worker falhando | UI pendente/desatualizada, nunca 0 falso; GET não dispara recompute nem rede externa |
| PERF-01 | Transação de venda falha após invalidation, replay e edição que muda mês/profissional/campanha | Rollback sem dirty órfão; mudanças confirmadas invalidam todos buckets, incluindo cortes de saldo afetados; replay idempotente |
| PERF-01 | Worker calcula geração G, outra transação grava G+1, dois workers tentam claim, crash após claim | Resultado antigo não apaga geração nova; no máximo um claim válido; restart recupera e converge |
| PERF-01 | Rebuild/backfill, hora local vira dia/mês com dívida vencendo e sem nova escrita | Resumos convergem, atraso visível, vencidos recalculados, nenhuma duplicidade |
| PERF-01 | Local muda durante consolidação global, dependência incompleta, mudança de timezone | Estado global não anunciado como atualizado indevidamente; publicação consistente e recuperação após recompute |
| PERF-01 | 10x volume e 10 usuários, dashboard vazio/cheio, cada widget e fragmento | Queries dentro do orçamento, sem N+1, sem agregação histórica em GET, p95/freshness evidenciados; planos e carga registrados |
| PERF-01 | Logs de falha, contadores e cache (se adotado) | Sem PII/credenciais/IDs como labels; nenhum cross-tenant/cache de permissão; erro rastreável |

Usar asserts de contagem de queries e não apenas tempos frágeis em teste unitário; benchmark/carga como gate local separado, com hardware, comando, versão e amostra. Testar ambas as telas em light/dark, mobile/desktop, no JS, vazio, parcial, stale e erro. O administrador utiliza o mesmo design system, shell com identificação inequívoca "Administração da plataforma", navegação própria e sem permissões de clínica implícitas. Não expor logs brutos, endpoints de métricas ou botões de administração em área normal.
