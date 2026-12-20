package dashboard

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/platform/database"
	_ "github.com/lib/pq"
)

func openDashTestDB(t *testing.T, schema string) (*sql.DB, int64, int64, int64, int64) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx := context.Background()
	if _, err := admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	idStore := identity.NewStore(db)
	if err := idStore.Create(ctx, "Clínica Dash", "dash@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	accID, _ := idStore.AccountByEmail(ctx, "dash@example.test")
	cls, _ := idStore.ListAccountClinics(ctx, accID)
	clinicID := cls[0].ClinicID
	catStore := catalog.NewStore(db)
	profID, err := catStore.CreateProfessional(ctx, clinicID, accID, "Dra. Laura", 0)
	if err != nil {
		t.Fatal(err)
	}
	svcID, err := catStore.CreateItem(ctx, clinicID, accID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Limpeza", PriceCents: 18000, DurationMinutes: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	clStore := clients.NewStore(db)
	clientID, err := clStore.Create(ctx, clinicID, accID, clients.Input{Name: "Ana"})
	if err != nil {
		t.Fatal(err)
	}
	return db, clinicID, profID, svcID, clientID
}

func TestDirtyQueueRollbackAndGeneration(t *testing.T) {
	db, clinicID, _, _, _ := openDashTestDB(t, "studio_dash_dirty")
	ctx := context.Background()
	scope := strconv.FormatInt(clinicID, 10)

	// Rolled-back transaction must leave 0 dirty rows.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkDirtyTx(ctx, tx, KindClinicDaily, scope, "2026-12-20"); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback()

	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM dashboard_dirty").Scan(&n); err != nil || n != 0 {
		t.Fatalf("expected 0 dirty rows after rollback, got %d err=%v", n, err)
	}

	// Committed marks increment generation monotonically.
	for wantGen := int64(1); wantGen <= 2; wantGen++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := MarkDirtyTx(ctx, tx, KindClinicDaily, scope, "2026-12-20"); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		var gen int64
		if err := db.QueryRowContext(ctx, "SELECT generation FROM dashboard_dirty WHERE projection_kind=$1 AND scope_key=$2 AND bucket_key=$3", KindClinicDaily, scope, "2026-12-20").Scan(&gen); err != nil || gen != wantGen {
			t.Fatalf("expected generation %d, got %d err=%v", wantGen, gen, err)
		}
	}
}

func TestWorkerComputesProjectionsAndGuardsStaleGeneration(t *testing.T) {
	db, clinicID, profID, svcID, clientID := openDashTestDB(t, "studio_dash_worker")
	ctx := context.Background()
	// 2026-12-20 02:00Z is 2026-12-19 22:00 in America/Manaus (UTC-4).
	// 2026-12-20 03:00Z is 2026-12-19 23:00 (same local day).
	// 2026-12-20 04:00Z is 2026-12-20 00:00 (next local day, must NOT be counted in 2026-12-19).
	start := time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	if _, err := db.ExecContext(ctx,
		`INSERT INTO appointments(clinic_id, client_id, professional_id, service_id, start_at, end_at, status, came_at)
VALUES($1,$2,$3,$4,$5,$6,'completed',$5),
      ($1,$2,$3,$4,$7,$8,'no_show',NULL),
      ($1,$2,$3,$4,$9,$10,'scheduled',NULL)`,
		clinicID, clientID, profID, svcID,
		start, end,
		start.Add(time.Hour), end.Add(time.Hour),
		start.Add(2*time.Hour), end.Add(2*time.Hour),
	); err != nil {
		t.Fatal(err)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkClinicAppointmentBucketsTx(ctx, tx, clinicID, "America/Manaus", start); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	w := NewWorker(db, func() time.Time { return time.Now().Add(time.Second) })
	processed, err := w.ProcessOnce(ctx, 10)
	if err != nil || processed < 2 {
		t.Fatalf("expected at least 2 dirty buckets processed, got %d err=%v", processed, err)
	}

	var scheduled, attended, completed, noShow int
	if err := db.QueryRowContext(ctx,
		`SELECT appointments_scheduled, appointments_attended, appointments_completed, appointments_no_show
FROM dashboard_clinic_daily WHERE clinic_id=$1 AND local_date='2026-12-19'`,
		clinicID,
	).Scan(&scheduled, &attended, &completed, &noShow); err != nil {
		t.Fatalf("missing daily projection for local date 2026-12-19: %v", err)
	}
	if scheduled != 2 || attended != 1 || completed != 1 || noShow != 1 {
		t.Fatalf("unexpected daily counts: scheduled=%d attended=%d completed=%d noShow=%d", scheduled, attended, completed, noShow)
	}

	// Verify generation guard: stale publish G must NOT delete G+1!
	scope := strconv.FormatInt(clinicID, 10)
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkDirtyTx(ctx, tx, KindClinicDaily, scope, "2026-12-19"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var curGen int64
	if err := db.QueryRowContext(ctx, "SELECT generation FROM dashboard_dirty WHERE projection_kind=$1 AND scope_key=$2 AND bucket_key='2026-12-19'", KindClinicDaily, scope).Scan(&curGen); err != nil {
		t.Fatal(err)
	}
	// Bump generation to curGen+1 before stale worker tries to publish curGen.
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkDirtyTx(ctx, tx, KindClinicDaily, scope, "2026-12-19"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	applied, err := w.RecomputeClinicDaily(ctx, clinicID, "2026-12-19", curGen)
	if err != nil {
		t.Fatal(err)
	}
	if applied {
		t.Fatal("stale generation must not overwrite newer dirty bucket")
	}
	var remaining int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM dashboard_dirty WHERE projection_kind=$1 AND scope_key=$2 AND bucket_key='2026-12-19'", KindClinicDaily, scope).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatalf("expected newer generation to stay dirty, remaining=%d err=%v", remaining, err)
	}

	// Two concurrent workers converge cleanly without error.
	startCh := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startCh
			_, err := w.ProcessOnce(ctx, 10)
			errs <- err
		}()
	}
	close(startCh)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent worker failed: %v", err)
		}
	}
}
