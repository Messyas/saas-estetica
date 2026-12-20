# Estado das correções

A revisão de 4f7cb86 foi tratada em [Correções críticas](CORRECOES_CRITICAS.md). Consulte os [testes atuais](TEST_REPORT.md) e [novas medições](PERFORMANCE_REPORT.md). Permanecem pendentes a avaliação humana da interface, zoom real e carga mista prolongada.

## Histórico da rodada 2 (4abffb7 → 4f7cb86)

Baseline Round 1: `c28dbb2` → `61cab86`
Round 2 Continuation Spec: `4abffb7` (`AGENTS.md`, `docs/PROMPT_CONTINUACAO.md`, `docs/INTERACOES.md`)
Stack preserved: Go `1.27.5` · PostgreSQL 17 · `net/http` · `html/template` · HTMX `2.0.8` local · Dart Sass `2.2.0` · Modular ES JavaScript (no Node runtime in production)

## Status Legend
- **VERIFICADO** — implementado e comprovado por teste automatizado ou navegador real nesta rodada.
- **IMPLEMENTADO** — entregue no código; validação adicional externa ou futura indicada nas notas.
- **BLOQUEADO** — impedido por dependência/ambiente externo.
- **PENDENTE** — fora do escopo desta rodada local (explicitamente registrado).

## Round 2 Commits
- Stage B: `37b9876` — Strict 32-hex idempotency keys, post-`FOR UPDATE` replay, exact constraint checks, `0011_campaign_resume_cursor.sql`, resumable batch materialization (up to 10k eligible).
- Stage C: `5e0ff74` — Modular ES controllers (`assets/js/{dialog,combobox,dashboard}.js` + `ui.js`), team & combobox hardening, `docs/UI_ENGINEERING.md`.
- Stage D: `9e97234` — Clients, Agenda, Billing, Alerts, Catalog, Templates, Campaigns refactored with modals, sheets, live HTMX filters & OOB updates, `TestFinancialFormsRequireIdempotencyKey` walking all templates.
- Stage E: `8daa5bf` — Self-polling dashboard summaries (`/dashboard/summary`, `/admin/dashboard/summary`), stop-on-ready & timeout/retry, separated SQL/HTTP/projection/cold-cache gzip benchmark (`benchmark_http_test.go`).
- Stage F: Final commit (this update) — Full Playwright acceptance suite (`tests/browser/e2e.py`), sheet dirty-reset fix (`clearDirtyDialog`), `/clients` secondary `Filtrar` CTA polish, `docs/screenshots/{before,after}/`, final reports & coverage.

## Acceptance Matrix

| Área / Requisito | Status | Evidência principal |
| --- | --- | --- |
| Idempotência financeira ponta a ponta (`sales`, `payments`, `adjustments`, `package_uses`) | **VERIFICADO** | Rejeita chave ausente/inválida (`400`) antes da escrita; releitura pós-`FOR UPDATE`; `isIdempotencyConstraint` por nome exato; `TestConcurrentFullPaymentReplaySameKey` (`10/10 -race`), `TestBillingFormsEmitAndEnforceIdempotencyKeys`, `TestFinancialFormsRequireIdempotencyKey`, Playwright retry `500` com mesma chave |
| Campanhas sem limites silenciosos & retomada após interrupção | **VERIFICADO** | Migração `0011_campaign_resume_cursor.sql` (`last_client_id`); `MaterializeTasksWithLimit` com `INSERT ... SELECT unnest(...) ON CONFLICT DO NOTHING`; `TestCampaignResumableMaterializationAfterInterruptionAnd10k` (pausa/retomada e `10.000` elegíveis) |
| Worker multi-clínica justo e processamento automático de campanhas | **VERIFICADO** | `worker_cursors` (`0008`), `TestWorkerFairMultiClinicBatching500Clinics`, `TestWorkerFairMultiClinicSizesAndWrap`, `ProcessDueCampaigns` |
| Cursores opacos sem PII legível | **VERIFICADO** | AES-256-GCM AEAD + escopo AAD em `internal/platform/pagination/pagination.go`; `TestCodecRoundTripAndValidation` |
| E-mail local consistente (`MAILPIT_ADDR` / `SMTP_ADDR`) | **VERIFICADO** | `TestConfiguredSenderLocalFallbackAndLoopback` (fallback apenas em `APP_ENV=local`, zero envio externo) |
| JS modular ES + listeners únicos + cleanup | **VERIFICADO** | `assets/js/{dialog,combobox,dashboard}.js` + `ui.js`; `WeakMap`/`WeakSet`; `htmx:beforeCleanupElement`; Playwright `10×` ciclos abrir/fechar = `1` POST |
| Tela de referência Equipe (`modal`, validação, filtro+edição, foco, dirty close) | **VERIFICADO** | `TestTeamReferenceScreenFlows` (`HX-Trigger-After-Swap`, `X-Error-Fragment: 1`, `aria-invalid`, `#team-filtered-count`, edição preservando filtro); Playwright completo em `tests/browser/e2e.py` |
| Combobox server-side (`> 100`, corrida fora de ordem, teclado, 2 instâncias) | **VERIFICADO** | `TestClientComboboxLookup2000ClientsAndCrossClinicGuard`; Playwright corrida `A` atrasada vs `B`, validade customizada ao editar, `ArrowDown+Enter` (`Cliente 0140`), `Escape` fecha lista antes do modal, `/_dev/components` com `dev-cb-a` e `dev-cb-b` |
| Clientes (modal, fora do filtro, sheet edição, OOB) | **VERIFICADO** | `GET /clients/new`, `#clients-filters`, `clientsCreate` toast fora do filtro, sheet `Ver ficha` atualiza `#clients-results` OOB; `TestStageDModalSheetAndOOBInteractions` + Playwright |
| Agenda (modal, `data-duration`, `409` preserva campos, sheet transição) | **VERIFICADO** | `GET /appointments/new`, `#agenda-filters`, `409 SCHEDULE_CONFLICT` com `X-Error-Fragment: 1` preservando todos os campos; `TestStageDModalSheetAndOOBInteractions` + Playwright |
| Financeiro (modal venda, sheet pagamento/devolução/pacote, OOB saldo, novas chaves) | **VERIFICADO** | `GET /sales/new`, `#billing-workspace`, pagamento parcial atualiza `#billing-summary`/`#sales-results` OOB e emite nova chave 32-hex; `TestStageDModalSheetAndOOBInteractions` + Playwright retry `500` |
| Alertas HTMX + badge sidebar OOB + polish Catálogo/Modelos/Campanhas | **VERIFICADO** | `POST /alerts/{id}/resolve|snooze` atualiza `#alerts-panel` + `#nav-alert-badge` OOB; `.data-table` e `.page-header` em Catálogo, Modelos e Campanhas; `_ = r.ParseForm()` removido de `alerts.go` |
| Dashboards self-polling (`pendente → pronto` para, timeout `12`, erro manual, escopo/MFA) | **VERIFICADO** | `GET /dashboard/summary`, `GET /admin/dashboard/summary`; `TestDashboardSelfPollingStopsOnReadyAndTimeoutAndEnforcesScope`; Playwright confirmou `0` requests após `ready` |
| Sem JS (conclusão real de agendamento e venda) | **VERIFICADO** | Playwright `java_script_enabled=False`: `GET/POST /appointments/new` (`303` + persistido) e `GET/POST /sales/new` (`303` para `/sales/{id}` + persistido) |
| Responsividade, claro/escuro e reflow a 720 px | **VERIFICADO** | Playwright zero overflow horizontal em `320×800`, `390×844`, `768×1024`, `1440×900`, modo escuro persistente e reflow a 720 px (`720px` reflow); capturas `docs/screenshots/{before,after}/` revisadas |
| Bug UX corrigido na inspeção Playwright: dirty state pós-save em sheet | **VERIFICADO** | `clearDirtyDialog(dialog)` em `assets/js/dialog.js` + `assets/ui.js` após `2xx` sem `X-Error-Fragment`; `Escape` fecha imediatamente após salvar em Clientes e Financeiro |
| Orçamento de assets comprimidos | **VERIFICADO** | `ui.css` = **`5.37 KiB`** gzip (`<= 20 KiB`); JS inicial total = **`24.72 KiB`** gzip (`<= 30 KiB`); rotas frias `32.06–34.53 KiB` gzip |
| Benchmark da rodada 2 | **SUBSTITUÍDO** | Tempo de handler em memória e HTTP 200 não comprovam TTFB ou consistência. Ver seção 4 de [PERFORMANCE_REPORT.md](PERFORMANCE_REPORT.md) |
| Fluxos externos de produção (TLS real, ARM64 VPS, OIDC real, SMTP/WhatsApp real) | **PENDENTE** | Fora do escopo local desta rodada (sem deploy, sem envio externo real) |
| Cobertura de erros de rede SMTP real em `internal/messaging` (`37.9%`) | **PENDENTE** | Apenas captura loopback testada localmente |
| Auditoria manual completa com leitor de tela (NVDA/VoiceOver) | **PENDENTE** | Contratos ARIA, foco, teclado e reflow a 720 px verificados via DOM/Playwright |
