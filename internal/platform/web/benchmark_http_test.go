package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"os"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"estetica/internal/catalog"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/database"
)

func gzipSize(data []byte) int {
	var b bytes.Buffer
	gz, err := gzip.NewWriterLevel(&b, gzip.BestCompression)
	if err != nil {
		return len(data)
	}
	_, _ = gz.Write(data)
	_ = gz.Close()
	return b.Len()
}

// TestScaleHTTPAndProjectionBenchmarks measures separately:
//  1. Store latency including pool waits and scanning
//  2. Authenticated HTTP TTFB p50/p95 (200 reads, 10 concurrent workers)
//  3. Commit to exact billed amount in authenticated HTML (independent 5s projection worker)
//  4. Cold-cache gzip bytes per route (HTML + ui.css + all eagerly loaded JS)
//
// Run with: RUN_SCALE_BENCH=1 go test -v -count=1 -timeout=15m ./internal/platform/web -run '^TestScaleHTTPAndProjectionBenchmarks$'
func TestScaleHTTPAndProjectionBenchmarks(t *testing.T) {
	if os.Getenv("RUN_SCALE_BENCH") != "1" {
		t.Skip("set RUN_SCALE_BENCH=1 to execute full HTTP + SQL + projection scale benchmark")
	}
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	t.Setenv("MFA_KEY", "0123456789abcdef0123456789abcdef")

	schema := "studio_scale_http_" + strconv.FormatInt(time.Now().UnixNano(), 10)
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	ctx := context.Background()
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal("invalid disposable database URL")
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(16)
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	seedStart := time.Now()
	if _, err := db.ExecContext(ctx, `INSERT INTO clinics(name, timezone, active) SELECT 'Clínica ' || g, 'UTC', true FROM generate_series(1, 100) AS g`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO professionals(clinic_id, name) SELECT id, 'Dra. Principal' FROM clinics`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO catalog_items(clinic_id, kind, name, price_cents, duration_minutes) SELECT id, 'service', 'Facial', 20000, 60 FROM clinics`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO clients(clinic_id, name, phone_e164, active)
		SELECT ((g % 100) + 1), 'Cliente ' || g, '+55929500' || lpad(g::text, 5, '0'), true
		FROM generate_series(1, 10000) AS g`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO appointments(clinic_id, client_id, professional_id, service_id, status, start_at, end_at, came_at)
		SELECT c.clinic_id, c.id, p.id, s.id,
		       CASE WHEN k = 10 THEN 'confirmed' ELSE 'completed' END,
		       now() - (((g * 7 + k * 29) % 720) || ' days')::interval,
		       now() - (((g * 7 + k * 29) % 720) || ' days')::interval + interval '45 minutes',
		       CASE WHEN k = 10 THEN NULL ELSE now() - (((g * 7 + k * 29) % 720) || ' days')::interval END
		FROM (SELECT id, clinic_id, row_number() OVER (ORDER BY id) AS g FROM clients) c
		JOIN professionals p ON p.clinic_id = c.clinic_id
		JOIN catalog_items s ON s.clinic_id = c.clinic_id
		CROSS JOIN generate_series(1, 10) AS k`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO sales(clinic_id, client_id, professional_id, status, gross_cents, discount_cents, net_cents, confirmed_at)
		SELECT c.clinic_id, c.id, p.id, 'confirmed', 20000, 0, 20000,
		       now() - (((g * 11 + k * 37) % 720) || ' days')::interval
		FROM (SELECT id, clinic_id, row_number() OVER (ORDER BY id) AS g FROM clients) c
		JOIN professionals p ON p.clinic_id = c.clinic_id
		CROSS JOIN generate_series(1, 5) AS k`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	curMonth := now.Format("2006-01")
	monthBucket := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	dayBucket := now.Format("2006-01-02")
	if _, err := db.ExecContext(ctx, `
		INSERT INTO dashboard_clinic_daily(clinic_id, local_date, appointments_scheduled, appointments_attended, appointments_completed, billed_cents, received_cents, updated_at)
		SELECT id, $1::date, 12, 9, 8, 180000, 140000, now() FROM clinics`, dayBucket); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO dashboard_clinic_monthly(clinic_id, month_start, appointments_scheduled, appointments_attended, appointments_completed, appointments_no_show, sales_count, distinct_buyers, billed_cents, received_cents, receivable_cents, overdue_cents, updated_at)
		SELECT id, $1::date, 180, 140, 130, 10, 45, 38, 900000, 750000, 150000, 20000, now() FROM clinics`, monthBucket); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO dashboard_refresh_state(projection_kind, scope_key, bucket_key, published_generation, source_as_of, refreshed_at, status)
		SELECT 'clinic_monthly', id::text, $1, 1, now(), now(), 'ready' FROM clinics`, monthBucket); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO dashboard_admin_period(period_kind, period_start, dimension_key, active_clinics, inactive_clinics, active_members, appointments_total, attended_total, completed_total, billed_cents, received_cents, receivable_cents, updated_at)
		VALUES('monthly', $1::date, 'all', 100, 0, 250, 18000, 14000, 13000, 90000000, 75000000, 15000000, now())`, monthBucket); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO dashboard_refresh_state(projection_kind, scope_key, bucket_key, published_generation, source_as_of, refreshed_at, status)
		VALUES('admin_period', 'monthly', $1, 1, now(), now(), 'ready')`, monthBucket); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, "ANALYZE"); err != nil {
		t.Fatal(err)
	}
	t.Logf("FIXTURE seeded (100 clinics, 10k clients, 100k appointments, 50k sales) in %s", time.Since(seedStart).Round(time.Millisecond))

	// Create owner linked to clinic 1 + platform admin with MFA.
	store := identity.NewStore(db)
	h := New(db, slog.New(slog.NewTextHandler(io.Discard, nil)), false)
	const pass = "uma-frase-longa-unica"
	if _, err := store.CreateMember(ctx, 1, 0, "bench-owner@example.test", pass, identity.Roles{Owner: true, Operator: true, Finance: true}); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "bench-owner@example.test", pass)

	if err := store.Create(ctx, "Bench Admin", "bench-admin@example.test", pass); err != nil {
		t.Fatal(err)
	}
	admID, err := store.AccountByEmail(ctx, "bench-admin@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.GrantPlatformRole(ctx, admID, true, true); err != nil {
		t.Fatal(err)
	}
	cAdm := enableMFAForTest(t, h, "bench-admin@example.test", pass)

	measure := func(label string, total, workers int, fn func() (time.Duration, error)) {
		per := total / workers
		lats := make([]time.Duration, 0, total)
		var mu sync.Mutex
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				local := make([]time.Duration, 0, per)
				for i := 0; i < per; i++ {
					elapsed, err := fn()
					if err != nil {
						t.Errorf("%s failed: %v", label, err)
						return
					}
					local = append(local, elapsed)
				}
				mu.Lock()
				lats = append(lats, local...)
				mu.Unlock()
			}()
		}
		wg.Wait()
		if len(lats) != total {
			t.Fatalf("%s: %d/%d successful samples", label, len(lats), total)
		}
		reportTimings(t, label, lats, workers)
	}

	// 1. Isolated SQL read latency
	if _, err := dashboard.GetClinicDashboard(ctx, db, 1, "UTC", curMonth, now, true); err != nil {
		t.Fatal(err)
	}
	if _, err := dashboard.GetAdminDashboard(ctx, db, curMonth, now, true); err != nil {
		t.Fatal(err)
	}
	measure("Store GetClinicDashboard", 200, 10, func() (time.Duration, error) {
		start := time.Now()
		_, err := dashboard.GetClinicDashboard(ctx, db, 1, "UTC", curMonth, now, true)
		return time.Since(start), err
	})
	measure("Store GetAdminDashboard", 200, 10, func() (time.Duration, error) {
		start := time.Now()
		_, err := dashboard.GetAdminDashboard(ctx, db, curMonth, now, true)
		return time.Since(start), err
	})

	// 2. Real TCP loopback. Drain the response for connection reuse, but record only the first byte.
	server := httptest.NewServer(h)
	defer server.Close()
	client := server.Client()
	client.Timeout = 10 * time.Second
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	get := func(path string, ck *http.Cookie) (time.Duration, []byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
		if err != nil {
			return 0, nil, err
		}
		req.AddCookie(ck)
		var first atomic.Int64
		start := time.Now()
		trace := &httptrace.ClientTrace{GotFirstResponseByte: func() { first.CompareAndSwap(0, int64(time.Since(start))) }}
		res, err := client.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
		if err != nil {
			return 0, nil, err
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			return 0, nil, err
		}
		if res.StatusCode != http.StatusOK || first.Load() == 0 {
			return 0, nil, fmt.Errorf("unexpected HTTP status %d or missing first byte for %s", res.StatusCode, path)
		}
		return time.Duration(first.Load()), body, nil
	}
	mustGet := func(path string, ck *http.Cookie) []byte {
		t.Helper()
		_, body, err := get(path, ck)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	for _, tc := range []struct {
		label string
		path  string
		ck    *http.Cookie
	}{
		{"HTTP GET /dashboard", "/dashboard?month=" + curMonth, cOwner},
		{"HTTP GET /dashboard/summary", "/dashboard/summary?month=" + curMonth, cOwner},
		{"HTTP GET /admin/dashboard", "/admin/dashboard?month=" + curMonth, cAdm},
		{"HTTP GET /clients", "/clients?month=" + curMonth, cOwner},
		{"HTTP GET /billing", "/billing?month=" + curMonth, cOwner},
	} {
		mustGet(tc.path, tc.ck)
		measure("TTFB "+tc.label, 200, 10, func() (time.Duration, error) {
			d, _, err := get(tc.path, tc.ck)
			return d, err
		})
	}

	// 3. Observe the exact committed amount through both authenticated HTML fragments.
	// Run the dashboard queue independently at the default application cadence.
	var base, other int64
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(sum(net_cents),0) FROM sales WHERE clinic_id=1 AND status='confirmed' AND confirmed_at >= $1 AND confirmed_at < $2`, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC), time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)).Scan(&base); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(sum(billed_cents),0) FROM dashboard_clinic_monthly WHERE clinic_id<>1 AND month_start=$1`, monthBucket).Scan(&other); err != nil {
		t.Fatal(err)
	}
	workerCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	failures := make(chan error, 1)
	go func() {
		defer close(done)
		worker := dashboard.NewWorker(db, time.Now)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				tick, cancel := context.WithTimeout(workerCtx, 20*time.Second)
				_, err := worker.ProcessOnce(tick, 20)
				cancel()
				if err != nil {
					failures <- err
					return
				}
			}
		}
	}()
	defer func() { stop(); <-done }()
	var localLag, adminLag []time.Duration
	for i := 1; i <= 10; i++ {
		const delta = 10137
		if err := insertMeasuredSale(ctx, db, now, delta); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		want := base + int64(i)*delta
		for len(adminLag) < i || len(localLag) < i {
			select {
			case err := <-failures:
				t.Fatal(err)
			case <-time.After(200 * time.Millisecond):
			}
			if time.Since(start) > 65*time.Second {
				t.Fatalf("sample %d timed out waiting for clinic %d or admin %d", i, want, want+other)
			}
			if len(localLag) < i && showsBilled(mustGet("/dashboard/summary?month="+curMonth, cOwner), want) {
				localLag = append(localLag, time.Since(start))
			}
			if len(adminLag) < i && showsBilled(mustGet("/admin/dashboard/summary?month="+curMonth, cAdm), want+other) {
				adminLag = append(adminLag, time.Since(start))
			}
		}
	}
	reportTimings(t, "Commit to clinic HTML", localLag, 1)
	reportTimings(t, "Commit to admin HTML", adminLag, 1)
	if localLag[len(localLag)-1] > 30*time.Second || adminLag[len(adminLag)-1] > 60*time.Second {
		t.Error("projection freshness exceeded target")
	}

	// 4. Cold-cache gzip bytes per route (HTML + ui.css + all eagerly loaded JS)
	assets := []string{"/assets/ui.css", "/assets/htmx.min.js", "/assets/theme.js", "/assets/ui.js", "/assets/js/dialog.js", "/assets/js/combobox.js", "/assets/js/dashboard.js", "/assets/js/command.js", "/assets/js/agenda.js"}
	var cssGz, jsGz int
	for _, a := range assets {
		req := httptest.NewRequest("GET", a, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("asset %s returned %d", a, rec.Code)
		}
		sz := gzipSize(rec.Body.Bytes())
		if a == "/assets/ui.css" {
			cssGz = sz
		} else {
			jsGz += sz
		}
	}
	if cssGz > 20*1024 || jsGz > 30*1024 {
		t.Errorf("initial asset budget exceeded: CSS=%d JS=%d", cssGz, jsGz)
	}
	t.Logf("ASSETS cold-cache gzip: ui.css=%d B (%.2f KiB), js_total=%d B (%.2f KiB)", cssGz, float64(cssGz)/1024, jsGz, float64(jsGz)/1024)
	for _, tc := range []struct {
		path string
		ck   *http.Cookie
	}{
		{"/dashboard?month=" + curMonth, cOwner},
		{"/team", cOwner},
		{"/clients?month=" + curMonth, cOwner},
		{"/appointments", cOwner},
		{"/billing?month=" + curMonth, cOwner},
		{"/admin/dashboard?month=" + curMonth, cAdm},
	} {
		body := mustGet(tc.path, tc.ck)
		hGz := gzipSize(body)
		t.Logf("ROUTE %-34s html_gz=%5d B total_cold_gz=%5d B (%.2f KiB)", tc.path, hGz, hGz+cssGz+jsGz, float64(hGz+cssGz+jsGz)/1024)
	}
}

func strconvI64(v int64) string { return strconv.FormatInt(v, 10) }

func markDirtyTest(ctx context.Context, db *sql.DB, kind, scopeKey, bucketKey string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := dashboard.MarkDirtyTx(ctx, tx, kind, scopeKey, bucketKey); err != nil {
		return err
	}
	return tx.Commit()
}

func reportTimings(t *testing.T, label string, samples []time.Duration, workers int) {
	t.Helper()
	slices.Sort(samples)
	percentile := func(p int) time.Duration { return samples[(p*len(samples)+99)/100-1].Round(10 * time.Microsecond) }
	t.Logf("%s (%d ops, %d conc): p50=%s p95=%s p99=%s", label, len(samples), workers, percentile(50), percentile(95), percentile(99))
}

func showsBilled(body []byte, cents int64) bool {
	return bytes.Contains(body, []byte(`data-metric="billed">`+catalog.FormatMoneyBRL(cents)+`</span>`))
}

func insertMeasuredSale(ctx context.Context, db *sql.DB, at time.Time, amount int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO sales(clinic_id,client_id,professional_id,status,gross_cents,discount_cents,net_cents,confirmed_at)
 VALUES(1,(SELECT min(id) FROM clients WHERE clinic_id=1),(SELECT min(id) FROM professionals WHERE clinic_id=1),'confirmed',$1,0,$1,$2)`, amount, at)
	if err != nil {
		return err
	}
	if err = dashboard.MarkClinicBillingBucketsTx(ctx, tx, 1, "UTC", at); err != nil {
		return err
	}
	return tx.Commit()
}
