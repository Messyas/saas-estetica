# Performance Report — Database, Scale Benchmark & Asset Budgets

Historical sections 1–3 measured on real disposable **PostgreSQL 17** (`postgres:17-alpine`) on local Windows development hardware.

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

## 3. Frontend Asset Budgets (Compressed Gzip — Round 2 Modular ES)

| Asset | Gzip | Budget |
| --- | ---: | ---: |
| `ui.css` (all modular SCSS) | **`5.35 KiB`** (`5,482 B`) | `<= 20 KiB` |
| `htmx.min.js` (`2.0.8` local) | `16.21 KiB` (`16,603 B`) | — |
| `theme.js` | `0.96 KiB` (`978 B`) | — |
| `ui.js` (ES entry) + `js/dialog.js` + `js/combobox.js` + `js/dashboard.js` | `7.39 KiB` | — |
| **Total Initial JS (all eager scripts & imports)** | **`24.56 KiB`** (`25,152 B`) | `<= 30 KiB` |

## 4. Corrected HTTP and projection benchmark

Measured during the fixes based on `4f7cb86` on Linux, Go 1.27.5 and disposable PostgreSQL 17.10. [Commands and maintenance notes](CORRECOES_CRITICAS.md). The earlier handler recorder measured synchronous execution in memory. Its timing and the previous 32.60 ms projection claim are withdrawn.

The fixture contains 100 clinics, 10,000 clients, 100,000 appointments and 50,000 confirmed sales distributed across 720 days. Read tests warm up precomputed projections. Each row uses 200 successful reads across 10 concurrent workers sharing the relevant account, not ten independent account sessions. No HTTP errors were observed. The store timings include pool waits and row scanning.

| Operation | p50 (ms) | p95 (ms) | p99 (ms) |
|---|---:|---:|---:|
| Clinic store | 3.52 | 12.33 | 21.82 |
| Admin store | 1.47 | 4.02 | 9.85 |
| TTFB /dashboard | 6.42 | 18.34 | 20.84 |
| TTFB /dashboard/summary | 6.62 | 16.72 | 20.71 |
| TTFB /admin/dashboard | 5.55 | 12.93 | 17.09 |
| TTFB /clients | 17.95 | 29.72 | 33.20 |
| TTFB /billing | 17.17 | 26.51 | 28.77 |

The test uses httptest.NewServer over loopback TCP with authenticated cookies. httptrace.GotFirstResponseByte timestamps the first byte of the response, including headers. Response bodies are drained for connection reuse. Redirects and failed requests fail the benchmark. These are local server observations without external network, TLS or reverse proxy.

### Commit to the expected amount in HTML

| Projection | p50 | p95 | Target |
|---|---:|---:|---:|
| Clinic | 4.987 s | 5.190 s | 30 s |
| Admin | 10.030 s | 10.102 s | 60 s |

Each of ten sequential transactions inserts a confirmed sale of BRL 101.37 and invalidates the relevant buckets atomically. A separate dashboard worker ticks every five seconds. The clinic projection schedules the admin aggregate. A probe checks the exact billed amount at the authenticated summary endpoints about every 200 ms. The admin expectation includes the other 99 seeded projections. A successful HTTP status with stale data cannot complete the sample.

Nearest-rank p95 is the maximum of ten observations. This small serial test measures commit to observable HTML, excluding browser rendering and the application's full mixed worker workload. The browser test separately verifies that polling actually stops. Repeat at sustained concurrent write load before drawing production conclusions.

The same run estimated initial assets by gzip compression of the served files. CSS was 5,482 bytes and initial JS was 25,206 bytes. These are size estimates, not wire captures. The final standalone form changes were verified separately by browser tests.

## Browser navigation repair, December 20, 2026

Local PostgreSQL fixture with 100 clinics, 10,000 clients, 100,000 appointments and 50,000 sales. Other test processes shared this machine. The loopback benchmark ran 200 requests per endpoint at concurrency 10. Clinic dashboard TTFB p95 was 19.50 ms and admin dashboard p95 was 14.13 ms. Fresh data appeared in the HTML within 5.16 s and 10.22 s respectively at p95 over ten serial writes. These figures do not predict end-user latency.

The asset inventory includes command.js and the shared agenda.js. Estimated gzip totals were 8,502 bytes of CSS and 28,439 bytes of JS including HTMX. The benchmark now fails above 20 KiB CSS or 30 KiB JS. Agenda HTML plus initial assets totaled 41,099 bytes. Update the asset list when static imports change. The older totals above describe earlier revisions.

## Dense calendar and dashboard refinement

Go gzip best compression of the local files measured 9,235 bytes of CSS and 28,679 bytes of initial JS, including HTMX. Each file was compressed separately using the same inventory as the HTTP benchmark. The screenshot comparison uses Pillow in the test environment only. No new production dependency or SQL query was introduced. The latency figures above remain historical.

## R01.3

[Histórico da cliente](TABLES.md#histórico-da-cliente) · PostgreSQL local, base descartável e dados sintéticos. Em TestTimelineScale, dois clientes dividem 10 mil transições, 10 mil vendas e 10 mil pagamentos, com empates de data e ID entre origens. O ensaio verifica três páginas. A primeira consulta de eventos usa um comando SQL com limite final de 26 linhas, além da leitura de cabeçalho e da autenticação da requisição.

| EXPLAIN (ANALYZE, BUFFERS) | Sem índice de ordem das transições | Com client_timeline_visit_order |
|---|---:|---:|
| Planejamento | 0,818 ms | 0,704 ms |
| Execução | 4,023 ms | 0,169 ms |

Uma observação por configuração em processos separados, após aquecimento. A leitura sequencial de appointment_events deu lugar a uma busca pelo índice ordenado. O PostgreSQL ainda faz buscas indexadas de autoria para vendas. Não extrapolar para latência HTTP ou para clientes com atividade esparsa em clínicas grandes. Repetir em R10 com dados assimétricos, concorrência e custo das escritas. A migração 0014 acrescenta seis índices, sem nova tabela de eventos. Medir espaço e tempo de criação antes de executar em base grande.

Em TestClientTimeline, após mais 10 mil alterações de cadastro para uma cliente, a primeira página trouxe 25 eventos, 20.786 bytes de HTML completo e 12.349 bytes no fragmento, sem compressão. CSS inicial de 9.703 bytes e JavaScript inicial de 28.852 bytes com gzip Go máximo, usando o inventário do teste de escala. As medidas variam com conteúdo e tokens.
