package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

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
//  1. Isolated SQL read p50/p95
//  2. Authenticated HTTP TTFB p50/p95 (200 reads, 10 concurrent workers)
//  3. End-to-end write -> worker -> visible projection consolidation delay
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

	const schema = "studio_scale_http_bench"
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	ctx := context.Background()
	_, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")

	u, _ := url.Parse(dsn)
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
	_, _ = db.ExecContext(ctx, "ANALYZE")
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

	measure := func(label string, total, workers int, fn func() error) {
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
					s := time.Now()
					if err := fn(); err != nil {
						t.Errorf("%s failed: %v", label, err)
						return
					}
					local = append(local, time.Since(s))
				}
				mu.Lock()
				lats = append(lats, local...)
				mu.Unlock()
			}()
		}
		wg.Wait()
		slices.Sort(lats)
		p50 := lats[len(lats)/2]
		p95 := lats[(len(lats)*95)/100]
		t.Logf("%-40s (%d ops, %d conc): p50=%-10s p95=%s", label, len(lats), workers, p50.Round(10*time.Microsecond), p95.Round(10*time.Microsecond))
	}

	// 1. Isolated SQL read latency
	_, _ = dashboard.GetClinicDashboard(ctx, db, 1, "UTC", curMonth, now, true)
	_, _ = dashboard.GetAdminDashboard(ctx, db, curMonth, now, true)
	measure("SQL GetClinicDashboard", 200, 10, func() error {
		_, err := dashboard.GetClinicDashboard(ctx, db, 1, "UTC", curMonth, now, true)
		return err
	})
	measure("SQL GetAdminDashboard", 200, 10, func() error {
		_, err := dashboard.GetAdminDashboard(ctx, db, curMonth, now, true)
		return err
	})

	// 2. Authenticated full HTTP TTFB (includes session auth, DB read, html/template rendering)
	httpGet := func(path string, ck *http.Cookie) (int, []byte) {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(ck)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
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
		if code, _ := httpGet(tc.path, tc.ck); code != 200 {
			t.Fatalf("warmup %s got %d", tc.path, code)
		}
		path, ck := tc.path, tc.ck
		measure(tc.label, 200, 10, func() error {
			if code, _ := httpGet(path, ck); code != 200 {
				return sql.ErrNoRows
			}
			return nil
		})
	}

	// 3. End-to-end write -> worker tick -> visible projection consolidation delay
	var cliID, profID int64
	_ = db.QueryRowContext(ctx, `SELECT id FROM clients WHERE clinic_id=1 LIMIT 1`).Scan(&cliID)
	_ = db.QueryRowContext(ctx, `SELECT id FROM professionals WHERE clinic_id=1 LIMIT 1`).Scan(&profID)
	worker := dashboard.NewWorker(db, time.Now)
	lagLats := make([]time.Duration, 0, 10)
	for i := 0; i < 10; i++ {
		start := time.Now()
		if _, err := db.ExecContext(ctx, `INSERT INTO sales(clinic_id, client_id, professional_id, status, gross_cents, discount_cents, net_cents, confirmed_at) VALUES(1, $1, $2, 'confirmed', 10000, 0, 10000, now())`, cliID, profID); err != nil {
			t.Fatal(err)
		}
		if err := markDirtyTest(ctx, db, dashboard.KindClinicMonthly, "1", monthBucket); err != nil {
			t.Fatal(err)
		}
		if _, err := worker.ProcessOnce(ctx, 20); err != nil {
			t.Fatal(err)
		}
		if code, _ := httpGet("/dashboard/summary?month="+curMonth, cOwner); code != 200 {
			t.Fatalf("summary after reconcile got %d", code)
		}
		lagLats = append(lagLats, time.Since(start))
	}
	slices.Sort(lagLats)
	t.Logf("%-40s (10 runs): p50=%-10s p95=%s", "E2E write->worker->summary visible", lagLats[len(lagLats)/2].Round(10*time.Microsecond), lagLats[(len(lagLats)*95)/100].Round(10*time.Microsecond))

	// 4. Cold-cache gzip bytes per route (HTML + ui.css + all eagerly loaded JS)
	assets := []string{"/assets/ui.css", "/assets/htmx.min.js", "/assets/theme.js", "/assets/ui.js", "/assets/js/dialog.js", "/assets/js/combobox.js", "/assets/js/dashboard.js"}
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
		code, body := httpGet(tc.path, tc.ck)
		if code != 200 {
			t.Fatalf("gzip route %s returned %d", tc.path, code)
		}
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
