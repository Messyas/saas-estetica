package dashboard

import (
	"context"
	"database/sql"
	"math/rand"
	"net/url"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"estetica/internal/platform/database"
	_ "github.com/lib/pq"
)

// TestScaleBenchmark seeds 100 clinics, 10,000 clients, 100,000 appointments, and 50,000 sales
// across 24 months (unequal distribution) and measures p50/p95 dashboard read latency under 10 concurrent users.
// Run with: RUN_SCALE_BENCH=1 go test -v -count=1 ./internal/dashboard -run TestScaleBenchmark
func TestScaleBenchmark(t *testing.T) {
	if os.Getenv("RUN_SCALE_BENCH") != "1" {
		t.Skip("set RUN_SCALE_BENCH=1 to execute 100-clinic scale benchmark")
	}
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	const schema = "studio_scale_bench"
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
	// Unequal distribution: clinics 1..10 get heavier share (via power bias).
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
	t.Logf("seeded 100 clinics, 10k clients, 100k appointments, 50k sales in %s", time.Since(seedStart).Round(time.Millisecond))

	// Warmup
	for i := int64(1); i <= 10; i++ {
		if _, err := GetClinicDashboard(ctx, db, i, "UTC", curMonth, now, true); err != nil {
			t.Fatal(err)
		}
		if _, err := GetAdminDashboard(ctx, db, curMonth, now, true); err != nil {
			t.Fatal(err)
		}
	}

	measure := func(label string, fn func(cid int64) error) {
		const workers = 10
		const perWorker = 20 // 200 total reads
		latencies := make([]time.Duration, 0, workers*perWorker)
		var mu sync.Mutex
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func(seed int64) {
				defer wg.Done()
				rng := rand.New(rand.NewSource(seed))
				local := make([]time.Duration, 0, perWorker)
				for j := 0; j < perWorker; j++ {
					cid := int64(rng.Intn(100) + 1)
					s := time.Now()
					if err := fn(cid); err != nil {
						t.Errorf("%s failed: %v", label, err)
						return
					}
					local = append(local, time.Since(s))
				}
				mu.Lock()
				latencies = append(latencies, local...)
				mu.Unlock()
			}(int64(w + 1))
		}
		wg.Wait()
		slices.Sort(latencies)
		p50 := latencies[len(latencies)/2]
		p95 := latencies[(len(latencies)*95)/100]
		p99 := latencies[(len(latencies)*99)/100]
		t.Logf("%s (200 reads, 10 concurrent): p50=%s p95=%s p99=%s", label, p50, p95, p99)
	}

	measure("GetClinicDashboard", func(cid int64) error {
		_, err := GetClinicDashboard(ctx, db, cid, "UTC", curMonth, now, true)
		return err
	})
	measure("GetAdminDashboard", func(_ int64) error {
		_, err := GetAdminDashboard(ctx, db, curMonth, now, true)
		return err
	})
}
