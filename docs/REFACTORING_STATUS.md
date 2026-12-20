# Refactoring Status — Production-Grade SaaS Audit

**Historical report** · Review of `61cab86` reopened financial replay, client selection, accessibility, filter preservation and dashboard refresh. See [acceptance criteria](INTERACOES.md). Earlier IMPLEMENTED labels and GET smoke tests do not certify these journeys.

Baseline HEAD: `c28dbb2` (`Wire automatic appointment notification hooks and add campaign edit form`)  
Branch: `main` (tracking `origin/main`)  
Stack preserved: Go `1.27.5` · PostgreSQL 17 · `net/http` · `html/template` · HTMX `2.0.8` · Dart Sass `2.2.0` · Vanilla JS

## Baseline Metrics (HEAD `c28dbb2`)

| Metric | Baseline | Budget / Target |
| --- | --- | --- |
| `go build ./cmd/web` | `992 ms` (`17.05 MB` binary) | Lightweight single binary |
| `go generate ./internal/platform/web` | `494 ms` | Fast local SCSS build |
| `ui.css` (gzip) | `2.1 KiB` (`6,953 B` raw) | `<= 20 KiB` |
| `htmx.min.js` (gzip) | `16.2 KiB` (`51,250 B` raw) | `<= 30 KiB` total JS incl. HTMX |
| Cross-package coverage | `64.0%` (`f0a83b2`) | Preserve / improve |
| Clinic dashboard benchmark | `p50=8.41ms`, `p95=17.61ms`, `3 SELECTs` | `<= 5 SELECTs`, SQL `p95 <= 50ms`, HTTP `p95 <= 200ms` |

## Audit Classification

Statuses: `IMPLEMENTED` · `PARTIALLY IMPLEMENTED` · `MISSING` · `BROKEN` · `REQUIRES VALIDATION`

### P0 Critical Audit Items (Mission Section 7)

| ID | Requirement | Initial Status (`c28dbb2`) | Current Status | Notes |
| --- | --- | --- | --- | --- |
| 7.1 | End-to-end financial idempotency (`sales`, `payments`, `adjustments`, `package_uses`) | `BROKEN` | `IMPLEMENTED` | Migration `0008` adds `request_hash`; `billing/store.go` validates canonical SHA-256 + `23505` race recovery -> `409 IDEMPOTENCY_CONFLICT`; `billing.html` & `sale_detail.html` emit 32-hex `idempotency_key`; tested end-to-end |
| 7.2 | Clients selectable beyond position 100 | `BROKEN` | `IMPLEMENTED` | Added `GET/POST /clients/lookup` (25/page, opaque cursor) + reusable `client-combobox` with bounded 25-row `<noscript>` fallback on Agenda & Billing; tested positions **1, 25, 100, 101, 500, 2000** + cross-clinic guard |
| 7.3 | Worker processes all eligible clinics + due campaigns | `BROKEN` | `IMPLEMENTED` | `cmd/web/worker.go` advances fairly with persistent `worker_cursors` (`0008`), isolates per-clinic failures, and runs `campaigns.ProcessDueCampaigns`; tested with 1, 50, 51, 100, and 500 clinics |
| 7.4 | Campaigns without silent limits | `PARTIALLY IMPLEMENTED` | `IMPLEMENTED` | Removed `LIMIT 500` & `ListByYear` `LIMIT 200`; added `CountEligible`, bounded `PreviewEligibleLimit`, `isClientEligible`, batched `MaterializeTasks` (`materialized_at` in `0009`), `ListTasksPage`; tested with 501 eligible clients |
| 7.5 | No ignored errors causing fake zeros | `BROKEN` | `IMPLEMENTED` | Fixed discarded DB/encode errors in `campaigns.go`, `alerts.go`, `team.go` (`OpenAlertCountUnknown`), `campaigns/store.go`, `alerts/store.go`, `dashboard/queries.go`, `dashboard/worker.go` |
| 7.6 | Consistent local email config (`MAILPIT_ADDR` / `SMTP_ADDR`) | `PARTIALLY IMPLEMENTED` | `IMPLEMENTED` | `cmd/web/worker.go` falls back to `MAILPIT_ADDR` + `no-reply@estudio.local` in `APP_ENV=local` only; `.env.example` & `compose.yaml` updated; loopback SMTP test passing |
| 7.7 | Opaque cursors without plaintext PII | `BROKEN` | `IMPLEMENTED` | `pagination.Codec` now uses AES-256-GCM AEAD with 12-byte random nonce and scope AAD; plaintext PII removed from URLs; tampering/scope-mismatch/expiry tests passing |

### MVP & Platform Requirements

| Module | ID | Initial Status | Notes |
| --- | --- | --- | --- |
| Auth & Tenancy | `AUTH-01..06`, `MT-01` | `IMPLEMENTED` | Argon2id, sessions, CSRF, TOTP MFA, recovery codes, email verify, Google OIDC+PKCE, multi-clinic isolation |
| Catalog | `CAT-01` | `IMPLEMENTED` | Professionals, services, products, packages, integer BRL cents |
| Clients | `CL-01`, `CL-02` | `PARTIALLY IMPLEMENTED` | CRUD, signed cursors, lazy detail, monthly tracking; needs UI refactor, combobox, and `TrackMonth` CTE optimization |
| Appointments | `AG-01`, `AG-02` | `PARTIALLY IMPLEMENTED` | PG exclusion lock, state machine, automatic outbox hooks; UI needs date nav, modal create, real cash KPI |
| Billing | `FIN-01..03` | `BROKEN` (7.1) | Accounting & installments implemented; missing form `idempotency_key`, `request_hash`, filter preservation in pagination |
| Campaigns & Messaging | `CA-01..03`, `MSG-01..02` | `PARTIALLY IMPLEMENTED` | Recurrence, templates, `wa.me` links, attribution; needs batch materialization & automatic worker execution |
| Alerts & Outbox | `AL-01` | `PARTIALLY IMPLEMENTED` | Persistent `email_outbox`, alert rules; needs local email fallback, error propagation, fair multi-clinic worker |
| Dashboards | `DASH-01`, `ADM-01`, `PERF-01` | `PARTIALLY IMPLEMENTED` | Projections & read models (`3 SELECTs`); needs metric hierarchy, friendly copy, scale benchmark |
| UI / Design System | Sections 8–16, 22 | `IMPLEMENTED` | Light/dark crimson tokens (no petals/gradients), modular SCSS (`ui.css` gzip `5.33 KiB <= 20 KiB`), `ui.js` (`3.98 KiB` gzip; total JS `21.15 KiB <= 30 KiB`), grouped inset sidebar + collapse + mobile bottom nav + drawer, `<dialog>` modal/sheet/AlertDialog, dropdown, combobox, toast, skeleton, `PageTitle`/`ActiveSection`, `/_dev/components` |
| Browser E2E & A11y | Sections 27–28 | `IMPLEMENTED` | `tests/browser/e2e.py` passed with real headless Chromium across 7 viewports (`320–1920px`), light/dark persistence, modal/Escape/toast, combobox `#140`, `idempotency_key`, no-JS flows, DOM a11y checks, and screenshots in `docs/screenshots/` |

## Stage Progress

- [x] Stage 1: Baseline + P0 fixes (7.7 opaque cursors, 7.1 financial idempotency, 7.6 local email config)
- [x] Stage 2: P0 fixes (7.3 fair multi-clinic worker + campaign runner, 7.4 campaign batching, 7.5 ignored errors)
- [x] Stage 3: UI engineering docs, tokens, modular SCSS, `ui.js`, view models, App Shell, `/_dev/components`
- [x] Stage 4: Team reference screen, client combobox (7.2), Agenda, Clients, Billing, Campaigns, Alerts, Dashboards
- [x] Stage 5: `TrackMonth` CTE optimization, `EXPLAIN (ANALYZE, BUFFERS)`, scale benchmark, `docs/PERFORMANCE_REPORT.md`
- [x] Stage 6: Playwright real-browser E2E, a11y, screenshots, architecture guardrails, docs, final gate
