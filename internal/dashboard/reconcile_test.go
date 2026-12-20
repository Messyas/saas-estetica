package dashboard_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/platform/database"
	_ "github.com/lib/pq"
)

func TestEnqueueRolloverBucketsCoversBeyond200Clinics(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	ctx := context.Background()
	const schema = "studio_dash_rollover_205"
	_, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") }()
	u, _ := url.Parse(dsn)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	if _, err := db.ExecContext(ctx,
		`INSERT INTO clinics(name, timezone, currency, active)
		 SELECT 'Clinic ' || g, 'UTC', 'BRL', true FROM generate_series(1, 205) g`,
	); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	if err := dashboard.EnqueueRolloverBuckets(ctx, db, now); err != nil {
		t.Fatal(err)
	}

	var count int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT scope_key) FROM dashboard_dirty WHERE projection_kind=$1`,
		dashboard.KindClinicMonthly,
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 205 {
		t.Fatalf("expected all 205 clinics enqueued in rollover buckets, got %d", count)
	}
}
