# Test Report — Round 2 Continuation Verification

Executed against real disposable **PostgreSQL 17** (`postgres:17-alpine`) and real headless **Chromium** via Playwright `1.58.0` (dev/test only; zero Node runtime in production).

## 1. Automated Go Test Suite (`-race -count=1 -shuffle=on -coverpkg=./...`)

| Package | Result | Coverage (statements) |
| --- | --- | ---: |
| `estetica/cmd/web` | PASS | `48.3%` |
| `estetica/internal` | PASS | architectural guardrails |
| `estetica/internal/alerts` | PASS | `70.5%` |
| `estetica/internal/appointments` | PASS | `62.2%` |
| `estetica/internal/billing` | PASS | `70.0%` |
| `estetica/internal/campaigns` | PASS | `65.6%` |
| `estetica/internal/catalog` | PASS | `82.8%` |
| `estetica/internal/clients` | PASS | `78.0%` |
| `estetica/internal/dashboard` | PASS | `67.5%` |
| `estetica/internal/identity` | PASS | `61.2%` |
| `estetica/internal/messaging` | PASS | `37.9%` |
| `estetica/internal/platform/database` | PASS | `72.4%` |
| `estetica/internal/platform/fault` | PASS | `100.0%` |
| `estetica/internal/platform/pagination` | PASS | `89.5%` |
| `estetica/internal/platform/web` | PASS | `62.9%` |
| **Total (`go tool cover -func=coverage.out`)** | **PASS** | **`63.9%`** |

## 2. Concurrency Stress (`-race -count=10`)
- `internal/billing` (`TestConcurrent*`): **PASS** (`10/10` runs in `22.125s`).
  - **RED → GREEN evidence:** `TestConcurrentFullPaymentReplaySameKey` failed **9/10 runs** with `PAYMENT_EXCEEDS_BALANCE` before moving idempotency re-read post-`FOR UPDATE` lock; passed **10/10 runs** after the fix (Stage B `37b9876`).

## 3. Round 2 Key Tests & Guardrails
- `TestCampaignResumableMaterializationAfterInterruptionAnd10k` (`internal/campaigns`): verifies mid-run pause/resume via `last_client_id` (`0011`), `materialized_at` set only on completion (including `0` eligible), and `10,000` eligible clients.
- `TestTeamReferenceScreenFlows` (`internal/platform/web`): verifies `HX-Trigger-After-Swap`, `X-Error-Fragment: 1`, `aria-invalid="true"`, email preservation without echoing password, active filter preservation after role edit (`#team-filtered-count`), and last-owner protection (`409`).
- `TestClientComboboxLookup2000ClientsAndCrossClinicGuard` (`internal/platform/web`): verifies unique per-instance IDs (`appt-client-input`, `sale-client-input`), `data-fallback` vs `data-enhanced`, `data-lookup-meta`, lookup positions `1, 25, 100, 101, 500, 2000`, and cross-clinic guard (`409`).
- `TestStageDModalSheetAndOOBInteractions` (`internal/platform/web`): verifies role guards (`403`) on `/clients/new`, `/appointments/new`, `/sales/new`; out-of-filter client creation toast; client sheet edit + OOB `#clients-results`; agenda `data-duration` + `409` conflict preserving all fields + sheet transition OOB; billing sale modal + sheet partial payment issuing fresh 32-hex keys + OOB `#billing-summary`/`#sales-results`; alerts resolve updating `#nav-alert-badge` OOB.
- `TestDashboardSelfPollingStopsOnReadyAndTimeoutAndEnforcesScope` (`internal/platform/web`): verifies pending emits `hx-get` with `attempt+1` & `load delay:5s`; ready omits `hx-get`/`hx-trigger`/`data-poll`; `attempt=12` stops polling & reveals `Atualizar agora`; unauthenticated (`401`), non-admin (`403`), and admin without MFA (`403`) denied on summary endpoints.
- `TestFinancialFormsRequireIdempotencyKey` (`internal/architecture_test.go`): walks every HTML file under `platform/web/templates/` and ensures every financial POST form (`/sales`, `/payments`, `/adjustments`, `/consume`) includes `name="idempotency_key"`.

## 4. Real Browser Acceptance Suite — Playwright (`tests/browser/e2e.py`)
Command:
```sh
uv run --with "playwright==1.58.0" python tests/browser/e2e.py --url http://127.0.0.1:8092 --email owner@e2e.local --password <pass> --screenshots docs/screenshots/after --db-container saas-estetica-test-db --db-name studio_e2e_accept
```
Result: **PASS** (exit `0`, disposable DB `studio_e2e_accept`, `152` fictitious clients incl. `Cliente 0140` and long name)
- **Bug caught & fixed by Playwright:** After saving a form inside `#sheet-dialog` (client edit or billing payment), `dirtyDialogs` was not cleared so pressing `Escape` showed a spurious discard-changes prompt. Fixed via `clearDirtyDialog(dialog)` in `assets/js/dialog.js` and `assets/ui.js` (cleared only on `2xx` responses without `X-Error-Fragment: 1`). Re-run passed cleanly without workarounds.
- **Journeys verified with `expect(...)` (no fixed flow sleeps):**
  - **Team:** 10× modal open/close cycles → `1` POST `/team` request; dirty `Escape` → `#confirm-dialog` cancel keeps open; invalid submit → `aria-invalid` focused, email preserved, password cleared, `#team-count` unchanged; valid create → modal hidden, exact count `1`, `#team-count +1`, opener refocused, persists after reload; active filter + role edit drops row coherently keeping total count.
  - **Combobox:** out-of-order delay (`A` slower than `B` → `B` wins); `ArrowDown+Enter` selects `Cliente 0140`; edit after selection fails `checkValidity()`; `Escape` closes listbox without closing modal; two independent comboboxes on `/_dev/components`.
  - **Clients & Agenda:** modal create while filter active shows out-of-filter toast; sheet edit updates & closes cleanly; `409` conflict keeps modal open preserving `notes`, `start_time`, and selected client.
  - **Billing unstable network:** simulated `500` on `POST /installments/*/payments` preserves the exact 32-hex `idempotency_key`; retry succeeds with zero duplicates, updated balance, and sheet closes cleanly on `Escape`.
  - **Dashboard polling:** pending `/dashboard` polls `/dashboard/summary`; once ready in DB, polling stops with **0** extra requests over the next `6s`.
  - **No-JS (`java_script_enabled=False`):** **completed** appointment booking via `/appointments/new` (`303` persisted) AND **completed** sale via `/sales/new` (`303` to `/sales/{id}` persisted).
  - **Responsive, theme & zoom:** zero horizontal overflow at `320×800`, `390×844`, `768×1024`, `1440×900`, dark mode persistence, and **200% zoom** (`720px` reflow).
- **Screenshots (fictitious data only):** `docs/screenshots/before/` and `docs/screenshots/after/`.

## 5. Static Checks, Build & Asset Budgets
- `go mod verify`: **PASS** (`all modules verified`)
- `go generate ./internal/platform/web`: **PASS**
- `go vet ./...`: **PASS**
- `go build -o NUL ./cmd/web`: **PASS**
- `ui.css` gzip: **`5,500 B` (`5.37 KiB`)** — budget `<= 20 KiB`
- Initial JS gzip total (`htmx.min.js`, `theme.js`, `ui.js`, `js/dialog.js`, `js/combobox.js`, `js/dashboard.js`): **`25,310 B` (`24.72 KiB`)** — budget `<= 30 KiB`
- `git diff --check`: **PASS**

## 6. Known Limitations / Out-of-Scope Items
- Real TLS certs, ARM64 VPS load testing, real Google OIDC callback, and real external SMTP/WhatsApp delivery are intentionally outside local scope.
- `internal/messaging` coverage (`37.9%`) omits real external SMTP failure modes beyond the loopback test.
- Screen-reader walkthrough (NVDA/VoiceOver) has not been executed manually yet.
