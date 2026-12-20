package dashboard_test

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	"estetica/internal/dashboard"
)

func TestDashboardSyntheticScaleAndExplain(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping synthetic scale test in -short mode")
	}
	db, clinicA, clinicB, accA, _ := openDashDB(t, "studio_dash_bench")
	ctx := context.Background()
	now := time.Date(2026, 6, 15, 15, 0, 0, 0, time.UTC)

	// Seed synthetic fixture matching TESTING.md baseline: 1,000 clients, 5,000 appointments, 2,000 sales.
	var profA, svcA int64
	if err := db.QueryRowContext(ctx, `INSERT INTO professionals(clinic_id, name, active) VALUES($1,'Dra. Bench',true) RETURNING id`, clinicA).Scan(&profA); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `INSERT INTO catalog_items(clinic_id, kind, name, price_cents, duration_minutes, active) VALUES($1,'service','Svc Bench',15000,60,true) RETURNING id`, clinicA).Scan(&svcA); err != nil {
		t.Fatal(err)
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO clients(clinic_id, name, phone_e164, active)
		SELECT CASE WHEN g <= 800 THEN $1::bigint ELSE $2::bigint END, 'Client ' || g, '559299' || lpad(g::text, 7, '0'), true
		FROM generate_series(1, 1000) g`, clinicA, clinicB)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO appointments(clinic_id, client_id, professional_id, service_id, start_at, end_at, status)
		SELECT $1,
		       (SELECT id FROM clients WHERE clinic_id=$1 ORDER BY id LIMIT 1),
		       $2, $3,
		       $4::timestamptz + (g || ' hours')::interval,
		       $4::timestamptz + ((g + 1) || ' hours')::interval,
		       'scheduled'
		FROM generate_series(1, 5000) g`, clinicA, profA, svcA, now.Add(-2000*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO sales(clinic_id, client_id, professional_id, status, gross_cents, discount_cents, net_cents, currency, confirmed_at)
		SELECT $1,
		       (SELECT id FROM clients WHERE clinic_id=$1 ORDER BY id LIMIT 1),
		       $2, 'confirmed', 15000, 0, 15000, 'BRL',
		       $3::timestamptz - (g || ' hours')::interval
		FROM generate_series(1, 2000) g`, clinicA, profA, now)
	if err != nil {
		t.Fatal(err)
	}
	_ = accA
	if _, err := db.ExecContext(ctx, `ANALYZE`); err != nil {
		t.Fatal(err)
	}
	// Publish projections once (out-of-band worker).
	if _, err := dashboard.ReconcileClinic(ctx, db, clinicA, "UTC", "2026-06", now); err != nil {
		t.Fatal(err)
	}
	if _, err := dashboard.ReconcileAdmin(ctx, db, "2026-06", now); err != nil {
		t.Fatal(err)
	}

	// Capture EXPLAIN (ANALYZE, BUFFERS) for the bounded upcoming query.
	rows, err := db.QueryContext(ctx, `EXPLAIN (ANALYZE, BUFFERS)
		SELECT a.id, c.name, i.name, p.name, a.start_at, a.status
		FROM appointments a
		JOIN clients c ON c.clinic_id = a.clinic_id AND c.id = a.client_id
		JOIN catalog_items i ON i.clinic_id = a.clinic_id AND i.id = a.service_id
		JOIN professionals p ON p.clinic_id = a.clinic_id AND p.id = a.professional_id
		WHERE a.clinic_id=$1 AND a.start_at >= $2 AND a.status IN ('scheduled','confirmed','waiting','in_progress')
		ORDER BY a.start_at ASC, a.id ASC LIMIT 10`, clinicA, now)
	if err != nil {
		t.Fatal(err)
	}
	var planLines int
	for rows.Next() {
		var line string
		_ = rows.Scan(&line)
		planLines++
		if planLines <= 6 {
			t.Logf("EXPLAIN: %s", line)
		}
	}
	rows.Close()

	// Measure 10-goroutine concurrent dashboard read latency (200 total reads).
	const workers, perWorker = 10, 20
	latencies := make([]time.Duration, 0, workers*perWorker)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				start := time.Now()
				if _, err := dashboard.GetClinicDashboard(ctx, db, clinicA, "UTC", "2026-06", now, true); err != nil {
					t.Errorf("read failed: %v", err)
				}
				d := time.Since(start)
				mu.Lock()
				latencies = append(latencies, d)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p50 := latencies[len(latencies)/2]
	p95 := latencies[(len(latencies)*95)/100]
	t.Logf("Dashboard synthetic benchmark (1k clients, 5k appts, 2k sales, 10 concurrent, 200 reads): p50=%s p95=%s", p50, p95)
	if p95 > 200*time.Millisecond {
		t.Fatalf("p95 exceeded 200ms target: %s", p95)
	}
}
