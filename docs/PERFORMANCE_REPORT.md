# Performance Report — Database, Scale Benchmark & Asset Budgets

Measured on real disposable **PostgreSQL 17** (`postgres:17-alpine`) on local Windows development hardware.

## 1. Monthly Client Tracking (`internal/clients/tracking.go` — `TrackMonth`)

Fixture: **5,000 active clients**, **30,000 appointments**, **15,000 confirmed sales**, **15,000 installments**, **7,500 payments** inside a single clinic.

| Metric | Before (11 correlated subqueries) | After (grouped CTEs + `0010` indexes) | Delta |
| --- | ---: | ---: | ---: |
| Execution Time | `657.565 ms` | `62.480 ms` | **10.5× faster** |
| Planning Time | `5.573 ms` | `5.116 ms` | `-8.2%` |
| Shared Hit Buffers | `81,793` (~639 MiB) | `1,748` (~13.7 MiB) | **46.8× fewer buffer reads** |
| JIT Compilation | `183.823 ms` (272 functions) | `0 ms` (not triggered) | Eliminated |

### Root Cause Removed
- `SubPlan 2` performed a `Seq Scan` of 30,000 appointments **26 times** (`loops=26`).
- `SubPlan 10` performed a `Bitmap Heap Scan` of 2,517 sales **26 times**.
- `SubPlan 19` & `SubPlan 22` repeated `Seq Scan`s of 15,000 sales and 7,500 payments per row.
- Replaced with single-pass `GROUP BY client_id` CTEs (`contact_agg`, `appt_agg`, `adj_by_sale`, `sale_agg`, `pay_by_inst`, `pay_by_client`, `inst_agg`) joined once to `base_clients`.

### Indexes Added (`0010_performance_indexes.sql`)
Empirically justified by the `EXPLAIN` output above:
- `appointments_clinic_client_came_idx (clinic_id, client_id, came_at DESC) WHERE came_at IS NOT NULL`
- `sales_clinic_client_confirmed_idx (clinic_id, client_id, confirmed_at DESC) WHERE status = 'confirmed'`
- `payments_clinic_installment_received_idx (clinic_id, installment_id, received_at)`
- `financial_adjustments_clinic_sale_kind_idx (clinic_id, sale_id, kind, effective_at)`

## 2. Scale Benchmark — 100 Clinics / 100,000 Appointments / 50,000 Sales

Command:
```sh
RUN_SCALE_BENCH=1 go test -v -count=1 ./internal/dashboard -run TestScaleBenchmark
```

Fixture: `100` clinics · `10,000` clients · `100,000` appointments · `50,000` confirmed sales over `24` months · seeded in `13.14s` · `10` concurrent workers · `200` reads per endpoint after warmup.

| Endpoint / Query | SELECTs | p50 | p95 | p99 | Target |
| --- | ---: | ---: | ---: | ---: | --- |
| `GetClinicDashboard` | `3` | `6.36 ms` | `8.54 ms` | `44.27 ms` | `<= 5 SELECTs`, `p95 <= 50 ms` |
| `GetAdminDashboard` | `<= 5` | `4.80 ms` | `7.94 ms` | `22.70 ms` | `<= 5 SELECTs`, `p95 <= 50 ms` |

## 3. Frontend Asset Budgets (Compressed Gzip)

| Asset | Raw | Gzip | Budget |
| --- | ---: | ---: | --- |
| `ui.css` (all modular SCSS) | `25,179 B` | **`5.33 KiB`** (`5,460 B`) | `<= 20 KiB` |
| `theme.js` | `2,646 B` | `0.96 KiB` (`978 B`) | — |
| `ui.js` (overlays, combobox, dropdown, drawer, toasts) | `15,870 B` | `3.98 KiB` (`4,076 B`) | — |
| `htmx.min.js` (`2.0.8` local) | `51,250 B` | `16.21 KiB` (`16,603 B`) | — |
| **Total Initial JS** | `69,766 B` | **`21.15 KiB`** (`21,657 B`) | `<= 30 KiB` |

## 4. Remaining Measurement Notes
- Localhost SQL latency is well below budget; production VPS ARM64 + TLS + reverse-proxy TTFB should be re-measured during deployment verification.
- `TrackMonth` aggregates within a single clinic; for extreme clinics (>50,000 clients), a future monthly materialized read model can further reduce `TrackMonth` below 10 ms.
