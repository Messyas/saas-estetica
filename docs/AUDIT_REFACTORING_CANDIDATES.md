# Achados de Auditoria e Candidatos a Refatoração (Graphify + Código)

**Commit analisado:** `2121a1c` (`origin/main`)  
**Grafo de referência:** `graphify-out/graph.json` (`1.545` nós, `5.374` arestas, `88` comunidades)  
**Método:** Rastreio de centralidade/acoplamento (`app`, `view`, `New()`) no Graphify + verificação direta nos arquivos-fonte. Todos os itens abaixo foram confirmados no código real.

> [!NOTE]
> Este documento registra achados **sem alterar código de produção**. Prioridades:
> - **P0 / Bug real:** pode causar perda de estado, alerta incorreto ou envio duplicado.
> - **P1 / Confiabilidade e escala:** risco operacional em volume maior ou falhas transitórias de banco.
> - **P2 / Refatoração estrutural:** alto acoplamento ou crescimento de módulos/structs.
> - **P3 / Higiene e evolução:** otimizações, código morto, documentação desatualizada e melhorias futuras.

---

## 1. Trace do Graphify: por que `app`, `view` e `New()` concentram quase tudo?

Excluindo `htmx.min.js` e tipos da stdlib (`context.Context`, `http.Request`, `http.ResponseWriter`, `testing.T`, `time.Time`), os maiores *hubs* e pontes entre comunidades (*betweenness centrality*, excluindo `htmx.min.js`) são:

| Nó | Arquivo | Grau | Betweenness | Papel atual |
| --- | --- | ---: | ---: | --- |
| `app` | `internal/platform/web/app.go` | `126` | `0.0371` | Struct única de transporte com `113` métodos e todos os stores/semáforos |
| `view` | `internal/platform/web/render.go` | `62` | `0.0254` | Struct única de template (~120 campos) para todos os módulos |
| `New()` | `internal/platform/web/app.go` | `84` | `0.0246` | Montagem global de dependências, rotas, assets e gates `APP_ENV` |
| `Tx` | `internal/identity/store.go` | `27` | `0.0210` | Contrato transacional compartilhado na camada de identidade |
| `codes.go` | `internal/platform/fault/codes.go` | `68` | `0.0195` | Catálogo central de códigos de erro (acoplamento esperado) |
| `main.go` | `cmd/web/main.go` | `70` | `0.0171` | Composition root + CLI + workers |
| `outbox.go` | `internal/messaging/outbox.go` | `26` | `0.0165` | Envio, revalidação, alertas e auditoria de e-mails |

### Maiores arquivos de produção (linhas)
1. `internal/billing/store.go` — `1.061`
2. `internal/campaigns/store.go` — `986`
3. `internal/platform/web/clients.go` — `742`
4. `internal/platform/web/appointments.go` — `741`
5. `internal/platform/web/billing.go` — `694`
6. `internal/messaging/outbox.go` — `629`
7. `internal/platform/web/campaigns.go` — `572`
8. `internal/appointments/store.go` — `521`
9. `internal/dashboard/worker.go` — `494`
10. `internal/clients/tracking.go` — `479`

---

## 2. Achados Críticos e Bugs Reais (P0)

### 2.1 Auto-resolução falsa de alertas de inadimplência após 200 parcelas — **CORRIGIDO**
- **Status:** Corrigido em `internal/alerts/store.go` via `INSERT ... SELECT ... ON CONFLICT DO NOTHING` e `UPDATE ... WHERE NOT EXISTS (...)` em conjunto no PostgreSQL (sem `LIMIT 200`), mais teste de regressão `TestEvaluateClinicDoesNotAutoResolveOverdueAlertsBeyond200` (`205` parcelas vencidas).
- **Onde:** `internal/alerts/store.go:163-202`
- **O que acontece:**
  - A query de parcelas vencidas usa `LIMIT 200` (linha `169`) sem `ORDER BY` nem cursor.
  - Em seguida (linhas `189-199`), **todos** os alertas `payment_overdue` não resolvidos cuja `occurrence_key` não esteja no mapa `openKeys` (que só contém as 200 linhas retornadas!) são resolvidos com motivo `"payment_settled"`.
- **Impacto:** Uma clínica com `201+` parcelas vencidas terá alertas **reais e em aberto** marcados automaticamente como pagos/resolvidos.
- **Sugestão:** Substituir a comparação em memória por um `UPDATE ... WHERE NOT EXISTS (...)` direto no PostgreSQL (ou processar em lotes com cursor sem auto-resolver fora do conjunto completo) e adicionar teste com `205` parcelas vencidas.

### 2.2 Erros de banco descartados após envio SMTP (risco de e-mail duplicado) — **CORRIGIDO**
- **Status:** Corrigido em `internal/messaging/outbox.go` com `execRetry` (3 tentativas curtas) e propagação via `errors.Join(...)` de todas as falhas de persistência de status, `contacts` e alertas (além de `Enqueue` linhas `212`/`219`).
- **Onde:** `internal/messaging/outbox.go:289-348`
- **O que acontece:** Após `sender.Send(...)` retornar `nil` (linha `301`), o código descarta os erros de:
  - `UPDATE email_outbox SET status='accepted' ...` (linha `305`);
  - `INSERT INTO contacts ...` (linha `314`);
  - todas as atualizações de `stale_cutoff`, `cancelled`, `unknown`, `failed`, `transient_retry` e `alStore.UpsertOpen` (linhas `289-348`).
- **Impacto:** Se ocorrer falha transitória no PostgreSQL imediatamente após o SMTP aceitar a mensagem, o registro permanece com lease expirável e o próximo ciclo do worker pode **reenviar o mesmo e-mail**. Além disso, falhas ao gravar histórico de contato ou alertas de erro passam em silêncio.
- **Sugestão:** Tratar e logar com código estruturado todo erro de persistência de status pós-envio; considerar gravar o resultado em transação com retry curto e marcar `unknown` / métrica específica quando o envio ocorreu mas a confirmação no banco falhou.

---

## 3. Confiabilidade, Erros Ignorados e Limites Silenciosos (P1)

### 3.1 Reconciliação de dashboards com `LIMIT 200` sem cursor — **CORRIGIDO**
- **Status:** Corrigido em `internal/dashboard/reconcile.go` com paginação por keyset (`id > $1 ORDER BY id ASC LIMIT 200`), checagem de `rows.Scan`/`rows.Err()` e propagação do erro da segunda chamada `w.ProcessOnce`, mais teste `TestEnqueueRolloverBucketsCoversBeyond200Clinics` (`205` clínicas).
- **Onde:** `internal/dashboard/reconcile.go:111`
- **O que acontece:** `SELECT id, timezone FROM clinics WHERE active=true ORDER BY id ASC LIMIT 200` não usa cursor persistente (ao contrário de `cmd/web/worker.go`, que já usa `worker_cursors`).
- **Impacto:** Em cenários com mais de `200` clínicas ativas, clínicas `#201+` não passam pela reconciliação automática.
- **Também no mesmo arquivo:** linha `75` descarta o erro do segundo `w.ProcessOnce(ctx, 20)` (cascata do bucket admin).

### 3.2 `EvaluateClinic` com limites fixos e erros ignorados — **CORRIGIDO**
- **Status:** Corrigido em `internal/alerts/store.go`: `payment_overdue`, `return_due` e `no_show` migrados para SQL em conjunto (sem `LIMIT 200`/`100`); `RowsAffected()`, `audit_events`, `UpsertOpen` e `ResolveByOccurrence` agora retornam erros (`errors.Join`).
- **Onde:** `internal/alerts/store.go:69, 104, 108, 128, 132, 160, 180-181, 210, 218-219, 234, 242, 267, 273, 286, 292`
- **O que acontece:**
  - `LIMIT 200` para clientes com retorno vencido (linha `210`) e `LIMIT 100` para faltas dos últimos 7 dias (linha `234`), sem `ORDER BY` nem aviso de truncamento.
  - Falhas em `UpsertOpen`, `ResolveByOccurrence`, `audit_events` (`alert.snoozed` / `alert.resolved`), `RowsAffected()` e `time.ParseInLocation` são descartadas com `_`.
- **Sugestão:** Paginar/processar em lotes (`ORDER BY` determinístico) ou usar SQL em conjunto (`INSERT ... ON CONFLICT DO UPDATE`), propagando ou contabilizando falhas em métricas/logs do worker.

### 3.3 `cursorKey()` efêmera quando `MFA_KEY` não está configurada — **PARCIALMENTE CORRIGIDO**
- **Status:** Erro de `rand.Read` agora falha explicitamente (`panic`) em vez de ser ignorado. A separação de `CURSOR_KEY` dedicada para produção permanece como melhoria futura.
- **Onde:** `internal/platform/web/app.go:44-52`
- **O que acontece:** Se `MFA_KEY` estiver vazia, gera uma chave aleatória em memória por processo e ignora o erro de `rand.Read`.
- **Impacto:** Cursores de paginação quebram após restart do processo ou em múltiplas instâncias. Além disso, acopla a chave de paginação à chave do cofre TOTP (mesmo usando prefixo `"pagination:"`).
- **Sugestão:** Verificar o erro de `rand.Read`; em produção, exigir `CURSOR_KEY` (ou derivação explícita documentada) no startup.

### 3.4 Outros limites fixos sem indicação de truncamento na UI
| Arquivo | Linha | Limite | Risco |
| --- | ---: | ---: | --- |
| `internal/appointments/store.go` | `385` | `LIMIT 200` | Semana movimentada (5+ profissionais × 40+ horários) pode omitir agendamentos silenciosamente |
| `internal/messaging/store.go` | `170` | `LIMIT 100` | Clínicas com muitos modelos não veem os mais antigos nem aviso |
| `internal/care/read.go` | `124` | `LIMIT 100` | Lista de membros compartilháveis sem indicação se truncada |
| `internal/care/read.go` | `160` | `LIMIT 10` | Documentos do caso exibem apenas os 10 mais recentes sem paginação |

### 3.5 Erros HTTP / parsing descartados — **CORRIGIDO**
- **Status:** Corrigidos `campaigns.go:453` (`r.ParseForm()`), `clients.go:726` (`w.Write`), `alerts.go:39` e `appointments.go`/`billing.go` (`strconv.ParseInt` retornando `400` para IDs não numéricos/negativos, preservando string vazia para fluxos de validação HTMX).
- `internal/platform/web/campaigns.go:453` — `_ = r.ParseForm()` (corpo malformado/acima do limite é ignorado em `contactOpenWhatsApp`).
- `internal/platform/web/clients.go:726` — `_, _ = w.Write([]byte(buf.String()))` (diferente de `renderFragment`, que reporta erro de escrita).
- `internal/platform/web/appointments.go:417-419`, `billing.go:268-270, 528, 661`, `alerts.go:39` — `strconv.ParseInt` descarta `err` (valores inválidos viram `0`, dependendo de checagem posterior; `overflow` pode gerar comportamento pouco explícito).
- `internal/billing/store.go:239, 391, 549, 652` e `internal/campaigns/store.go:606, 611, 627, 639` — `_ = tx.Rollback()` explícito (em `defer` já é comum ignorar `ErrTxDone`, mas vale um helper `rollback(ctx, tx, logger)` apenas se ocorrer erro inesperado diferente de `sql.ErrTxDone`).

---

## 4. Candidatos a Refatoração Arquitetural (P2)

### 4.1 Decompor `app` (`internal/platform/web/app.go`)
- **Diagnóstico:** Struct única com `126` conexões no grafo e `113` métodos cobrindo autenticação, MFA, OIDC, admin, equipe, catálogo, clientes, timeline, care, assinatura, agenda, financeiro, campanhas, templates, alertas e notificações.
- **Evolução recomendada (incremental, sem quebrar `TestDependencyBoundaries`):**
  1. Manter `http.Handler` raiz em `New()`, mas extrair structs menores por contexto (`clientsHandler`, `agendaHandler`, `billingHandler`, `careHandler`, `authHandler`, `adminHandler`), compartilhando apenas um `webCore` (sessão/authz, `pager`, `logger`, renderizador).
  2. Registrar rotas por módulo (`registerBillingRoutes(mux)`, `registerCareRoutes(mux)`, etc.) para reduzir o tamanho e a *betweenness* de `New()`.

### 4.2 Decompor `view` (`internal/platform/web/render.go`)
- **Diagnóstico:** Struct monolítica com `287` linhas e ~120 campos misturando flags booleanas de roteamento (`Team`, `Clients`, `Billing`, `Care`, `DevProposal`, etc.) com payloads de todos os módulos.
- **Risco:** Erros de preenchimento silenciosos (campo errado ou flag esquecida renderiza outra tela), além de alto acoplamento entre todos os handlers e `render.go`.
- **Evolução recomendada:** Compor `PageView{Shell ShellView; Body any}` (ou view models específicos embutindo `BaseView`), removendo a cadeia de `switch` em `PageTitle()`, `ActiveSection()` e `templates/layout.html`.

### 4.3 Fatiar stores extensos por responsabilidade
- `internal/billing/store.go` (`1.061` linhas): separar em `sales.go`, `payments.go`, `adjustments.go`, `packages.go` e `queries.go`.
- `internal/campaigns/store.go` (`986` linhas): separar em `planning.go` (CRUD/ocorrências), `eligibility.go` (regras/contagem/preview), `materializer.go` (lotes/tarefas) e `results.go`.
- `internal/messaging/outbox.go` (`629` linhas): separar `queue.go` (enqueue/lease) de `dispatcher.go` (SMTP/revalidação/resultados).

### 4.4 Evolução do módulo `care` (opt-in local → multi-tenant real)
- **Onde:** `internal/platform/web/app.go:72-79`, `internal/care/read.go:124`
- **Situação:** Hoje o acesso depende de `APP_ENV=local` + `CARE_LOCAL_MEMBERS` (lista `clinic_id:account_id` separada por vírgula em variável de ambiente, avaliada com `concat(...)=ANY(string_to_array($5,','))`).
- **Nota:** Isso é intencional para o gate local atual; na evolução para produção, migrar essa permissão para tabela/RBAC no PostgreSQL e desacoplar a montagem das rotas de `os.Getenv` dentro de `New()`.

---

## 5. Performance, Higiene e Evolução (P3)

### 5.1 `Cache-Control: private, no-store` aplicado também a assets estáticos — **CORRIGIDO**
- **Status:** `internal/platform/web/middleware.go` agora usa `Cache-Control: no-cache` para `/assets/*` (permite revalidação `304` sem cache stale), mantendo `private, no-store` nas rotas autenticadas.
- **Onde:** `internal/platform/web/middleware.go:67`
- **O que acontece:** Todo `/assets/ui.css`, `/assets/htmx.min.js`, `/assets/ui.js`, etc. sai com `Cache-Control: private, no-store`.
- **Impacto:** O navegador não reutiliza os arquivos estáticos entre navegações/reloads, aumentando TTFB/bytes transferidos (especialmente em redes móveis).
- **Sugestão:** Manter `private, no-store` em HTML e APIs autenticadas, e servir `/assets/*` com `ETag`/hash na URL + `Cache-Control: public, max-age=31536000, immutable` (ou `no-cache` com revalidação `304` se preferir sem hash).

### 5.2 Código morto em `render.go` — **CORRIGIDO**
- **Status:** Removido o `case` inalcançável de `internal/platform/web/render.go`.
- **Onde:** `internal/platform/web/render.go:183-184`
- **Trecho:** `case v.DevComponents || v.DevProposal != "": return ""` é inalcançável porque as linhas `179-182` já retornam para ambos os casos.

### 5.3 Helper `dict` tolerante demais a erro de template
- **Onde:** `internal/platform/web/render.go:39-47`
- **O que acontece:** Ignora silenciosamente chaves que não são `string` e número ímpar de argumentos. Falhar explicitamente (ou validar em teste) evita bugs sutis em templates.

### 5.4 Documentação desatualizada (ADR-004)
- **Onde:** `docs/ARCHITECTURE_DECISIONS.md` (ADR-004)
- **Divergência:** Ainda cita `ui.js` único de `3.98 KiB`, `21.15 KiB` de JS total e `5.33 KiB` de CSS; após os módulos `agenda.js`, `command.js`, `care.js`, `playground.js` e a ampliação do design system, os valores reais atuais precisam ser atualizados em `docs/ARCHITECTURE_DECISIONS.md` e `docs/PERFORMANCE_REPORT.md`.

### 5.5 Cobertura do Graphify
- `7` arquivos `.sql` em `internal/platform/database/migrations/` não geraram AST porque `tree_sitter_sql` não está instalado (`pip install "graphifyy[sql]"`).
- Os `76` PNGs de auditoria visual não passaram por extração com visão neste rebuild incremental.

---

## 6. Verificações que NÃO São Problemas (Falsos Alarmes Descartados)

1. **Sessão no fluxo de assinatura (`/signing`):** Em `internal/platform/web/care.go:112`, o handler expira o cookie no navegador — e foi confirmado que `internal/care/evidence.go:99` **revoga a sessão no PostgreSQL** (`DELETE FROM sessions WHERE token=$1 AND account=$2 AND clinic_id=$3`).
2. **Worker de mídia (`CARE_MEDIA_WORKERS`):** Apesar de não estar em `cmd/web/worker.go`, foi confirmado que `cmd/web/main.go:132-137` inicia as goroutines `store.RunMedia(workerCtx, logger)` com shutdown gracioso.
3. **"Import Cycles" reportados pelo Graphify:** Os ciclos listados em `GRAPH_REPORT.md` conectam símbolos de arquivos `*_test.go` entre si (ex.: `appointments_test.go` ↔ `clients/tracking_test.go`). **Não são ciclos de importação de pacotes Go** (o compilador Go proibiria isso).

---

## 7. Ordem Sugerida de Ação

1. **Corrigir `internal/alerts/store.go` (P0):** eliminar auto-resolução baseada em `LIMIT 200` + teste com `205` parcelas vencidas.
2. **Corrigir `internal/messaging/outbox.go` (P0):** tratar erros de persistência pós-SMTP para evitar reenvio duplicado e perda de alertas/contatos.
3. **Corrigir `internal/dashboard/reconcile.go` (P1):** aplicar cursor persistente (ou `worker_cursors`) além de `200` clínicas e tratar o erro da linha `75`.
4. **Sinalizar/paginar limites silenciosos (P1):** `appointments.ListRange` (`200`), `alerts.EvaluateClinic`, `messaging.ListTemplates` (`100`) e `care` documentos/membros.
5. **Ajustar cache de `/assets/*` (P3)** e **remover `case` morto em `render.go:183` (P3)**.
6. **Planejar refatoração gradual (P2):** primeiro `render.go` (`view` → composição por página), depois dividir `app` por domínio e fatiar `billing/store.go` e `campaigns/store.go`.
