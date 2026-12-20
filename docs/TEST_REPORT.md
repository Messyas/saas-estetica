# Test Report — Production-Grade SaaS Refactoring

Executed against real disposable **PostgreSQL 17** (`postgres:17-alpine`) and real headless **Chromium** via Playwright `1.58.0` (dev/test only; zero Node runtime in production).

## 1. Automated Go Test Suite (`-race -count=1 -shuffle=on -coverpkg=./...`)

| Package | Result | Coverage (statements) |
| --- | --- | ---: |
| `estetica/cmd/web` | PASS | `48.3%` |
| `estetica/internal` | PASS | architectural guardrails |
| `estetica/internal/alerts` | PASS | `70.5%` |
| `estetica/internal/appointments` | PASS | `62.2%` |
| `estetica/internal/billing` | PASS | `69.8%` |
| `estetica/internal/campaigns` | PASS | `65.2%` |
| `estetica/internal/catalog` | PASS | `82.8%` |
| `estetica/internal/clients` | PASS | `78.0%` |
| `estetica/internal/dashboard` | PASS | `67.5%` |
| `estetica/internal/identity` | PASS | `61.2%` |
| `estetica/internal/messaging` | PASS | `37.9%` |
| `estetica/internal/platform/database` | PASS | `72.4%` |
| `estetica/internal/platform/fault` | PASS | `100.0%` |
| `estetica/internal/platform/pagination` | PASS | `89.5%` |
| `estetica/internal/platform/web` | PASS | `62.7%` |

## 2. Concurrency Stress (`-race -count=10`)
- `internal/appointments` (`TestConcurrent*`): **PASS** (10/10 runs, PostgreSQL exclusion lock prevents double-booking)
- `internal/billing` (`TestConcurrent*`, `TestIdempotencyConflict*`): **PASS** (10/10 runs, package credit race + `request_hash` conflict + `23505` recovery)

## 3. Notable New & Expanded Tests
- `TestCodecRoundTripAndValidation`: verifies AES-256-GCM AEAD cursors contain zero plaintext PII, reject single-bit tampering, reject scope mismatches, and expire cleanly.
- `TestIdempotencyConflictAndConcurrentReplay` & `TestBillingFormsEmitAndEnforceIdempotencyKeys`: verifies rendered HTML forms emit 32-hex `idempotency_key`, double-submit replays create 1 record, and mutated payload with same key returns `409 IDEMPOTENCY_CONFLICT`.
- `TestConfiguredSenderLocalFallbackAndLoopback`: verifies `APP_ENV=local` falls back to `MAILPIT_ADDR` + `no-reply@estudio.local`, explicit `SMTP_ADDR` overrides, non-local refuses implicit fallback, and loopback SMTP listener captures exact payload.
- `TestWorkerFairMultiClinicBatching500Clinics` & `TestWorkerFairMultiClinicSizesAndWrap`: verifies persistent `worker_cursors` advances fairly across `1, 50, 51, 100, and 500` clinics and activates due campaigns (including 0-eligible occurrences tracked via `materialized_at`).
- `TestCampaignBatchMaterializationBeyond500AndDueProcessing`: verifies `CountEligible=501`, bounded `PreviewEligible=25`, batched materialization of all `501` tasks, reevaluation of task `#501`, and keyset pagination across all `501`.
- `TestTeamReferenceScreenFlows`: verifies `GET /team`, filters, modal `GET /team/new` & `GET /team/{id}/roles` (fragment + no-JS fallback), HTMX validation error (preserves email, never echoes password), OOB `#team-count`, `HX-Trigger: closeOverlay, showToast`, and last-owner protection (`409`).
- `TestClientComboboxLookup2000ClientsAndCrossClinicGuard`: seeds `2,000` active clients + foreign clinic client; verifies positions `1, 25, 100, 101, 500, 2000` selectable via `/clients/lookup`, bounded `<= 25` `<noscript>` preload, opaque cursor pagination, booking client `#2000` succeeds (`303`), and foreign client rejected (`409`).
- `TestDevComponentsRouteGuardedByLocalEnv`: confirms `/_dev/components` returns `404` outside `APP_ENV=local` and `200` locally.
- `TestFinancialFormsRequireIdempotencyKey`: architectural guardrail ensuring every financial POST form includes `name="idempotency_key"`.

## 4. Real Browser E2E — Playwright (`tests/browser/e2e.py`)
Result: **PASS** (`studio-e2e.exe` + disposable `studio_e2e` PG DB + `150` fictitious clients)
- **Viewports checked (zero horizontal overflow):** `320×800`, `360×800`, `390×844`, `768×1024`, `1366×768`, `1440×900`, `1920×1080`.
- **DOM A11y checks:** single `<main>`, single `<h1>`, zero duplicate IDs across `/login`, `/dashboard`, `/team`, `/appointments`, `/clients`, `/billing`, `/campaigns`, `/alerts`.
- **Themes:** light & dark mode toggle verified and persisted across navigation.
- **Interactive flows:** Team modal open -> `Escape` close -> reopen -> create member -> live table update + toast; Agenda server-side combobox lookup finds & selects `Cliente 0140` (`> #100`); Billing emits 32-hex `idempotency_key`; owner denied `/admin/dashboard` (`403`).
- **No-JS context (`java_script_enabled=False`):** login + GET `/team`, `/team/new`, `/clients`, `/appointments`, `/billing` all returned `200`.
- **Screenshots (fictitious data only):** `docs/screenshots/{dashboard_desktop_light,dashboard_desktop_dark,dashboard_mobile_390,team_desktop_light,team_after_create,team_mobile_390,agenda_desktop_light,billing_desktop_light}.png`.

## 5. Static Checks & Build
- `go mod verify`: PASS (`all modules verified`)
- `go vet ./...`: PASS
- `go build -o NUL ./cmd/web`: PASS
- `git diff --check`: PASS

## 6. Known Limitations / Deferred Verification
- External production concerns (real TLS certs, VPS ARM64 load testing, real Google OIDC callback, real external SMTP/WhatsApp) remain intentionally out of local scope.
- `internal/messaging` coverage (`37.9%`) reflects untested error paths of real network SMTP failures beyond the loopback capture test.
