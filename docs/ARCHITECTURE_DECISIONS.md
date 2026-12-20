# Architecture Decision Records (ADRs)

## ADR-001: Opaque AES-256-GCM Pagination Cursors
- **Context:** Pagination cursors previously serialized `{t, x, i, ...}` as base64url JSON signed with HMAC-SHA256. While tamper-evident, HMAC does not provide confidentiality — client names (`Text`) were readable directly in URLs.
- **Decision:** Replace with AES-256-GCM authenticated encryption (`internal/platform/pagination/pagination.go`) using a SHA-256-derived key (`cursor-aead-v2:`), fresh 12-byte random nonce per encode, and scope bound as Additional Authenticated Data (`v2|list|clinic|role|sort|filterHash`).
- **Trade-offs:** Slightly larger opaque URL token, negligible CPU cost; eliminates PII leakage and guarantees cryptographic cross-clinic/role/filter/sort isolation.
- **Validation:** `TestCodecRoundTripAndValidation` verifies plaintext absence, single-bit tamper rejection, scope mismatch rejection, and expiry.

## ADR-002: End-to-End Financial Idempotency with `request_hash`
- **Context:** Backend accepted `idempotency_key`, but HTML forms omitted the key and database tables did not detect payload mutation under the same key.
- **Decision:** Migration `0008` adds `request_hash` to `sales`, `payments`, `financial_adjustments`, and `package_uses`. Canonical SHA-256 hashes bind operation inputs; replaying the same key with identical hash returns the existing result, while reusing a key with different inputs returns `409 IDEMPOTENCY_CONFLICT`. Unique-violation (`23505`) recovery handles concurrent double-submit races. Rendered billing/sale forms emit fresh 32-hex keys.
- **Validation:** `TestIdempotencyConflictAndConcurrentReplay`, `TestBillingFormsEmitAndEnforceIdempotencyKeys`, and `TestFinancialFormsRequireIdempotencyKey` architectural guardrail.

## ADR-003: Fair Persistent Multi-Clinic Worker & Campaign Materialization
- **Context:** `cmd/web/worker.go` scanned `ORDER BY id ASC LIMIT 50` with no cursor advancement, starving clinics #51+, and did not execute due scheduled campaigns. `campaigns/store.go` capped eligible client queries at `LIMIT 500`.
- **Decision:** Add `worker_cursors` (`0008`) for persistent keyset iteration across all active clinics with per-clinic error isolation; add `materialized_at` on `campaign_occurrences` (`0009`) to track completion including 0-eligible runs; decouple bounded UI preview (`DefaultPreviewLimit=25`) from batched `MaterializeTasks` (`materializationBatchLen=200`) and `CountEligible`.
- **Validation:** `TestWorkerFairMultiClinicBatching500Clinics`, `TestWorkerFairMultiClinicSizesAndWrap` (`1, 50, 51, 100`), and `TestCampaignBatchMaterializationBeyond500AndDueProcessing` (`501` clients).

## ADR-004: Native `<dialog>` Overlays + Minimal Vanilla JS (`ui.js`)
- **Context:** Modern SaaS UX requires modals, sheets, AlertDialogs, dropdowns, searchable comboboxes, mobile bottom nav/drawer, and toasts without adopting React/Next.js/Tailwind or a JS build pipeline.
- **Decision:** Use native HTML `<dialog>.showModal()` (`#modal-dialog`, `#sheet-dialog`, `#confirm-dialog`) and a single 3.98 KiB gzipped vanilla script (`assets/ui.js`) cooperating with HTMX `2.0.8` via `HX-Trigger` events (`closeOverlay`, `showToast`), keeping progressive `<noscript>` / full-page fallbacks.
- **Trade-offs:** Relies on evergreen browser `<dialog>` support; achieves **21.15 KiB** total initial gzipped JS (vs `<= 30 KiB` budget) and **5.33 KiB** gzipped CSS (vs `<= 20 KiB` budget).
- **Validation:** `TestTeamReferenceScreenFlows`, `TestClientComboboxLookup2000ClientsAndCrossClinicGuard`, and Playwright E2E across 7 viewports + light/dark + no-JS.

## ADR-005: Grouped CTEs for Monthly Client Tracking (`TrackMonth`)
- **Context:** `TrackMonth` used 11 correlated per-row subqueries, causing `EXPLAIN (ANALYZE, BUFFERS)` to show `657.57 ms`, `81,793` shared hit buffers, and `183.82 ms` JIT overhead on a 5k-client / 30k-appt / 15k-sale clinic.
- **Decision:** Rewrite to single-pass `GROUP BY client_id` CTEs joined once to `base_clients`, plus four targeted composite indexes in `0010_performance_indexes.sql`.
- **Validation:** Execution dropped to **`62.48 ms`** and **`1,748` buffers** (**10.5× faster**, **46.8× fewer buffer reads**, `0 ms` JIT) while preserving identical semantics in `internal/clients`.
