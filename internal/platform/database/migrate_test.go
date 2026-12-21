package database

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"

	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
)

func withSearchPath(t *testing.T, rawDSN, schema string) string {
	t.Helper()
	u, err := url.Parse(rawDSN)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func TestMigrationBaseline(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := context.Background()
	for _, name := range []string{"fresh", "legacy", "invalid"} {
		t.Run(name, func(t *testing.T) {
			schema := "studio_migration_" + name
			exec := func(q string) {
				t.Helper()
				if _, err := db.ExecContext(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE")
			exec("CREATE SCHEMA " + schema)
			defer exec("DROP SCHEMA " + schema + " CASCADE")
			exec("SET search_path=" + schema)
			switch name {
			case "legacy":
				// Earliest schema before auth additions and tenancy.
				// Two accounts share the exact same clinic text and must get distinct clinic IDs.
				exec("CREATE TABLE accounts(id bigserial PRIMARY KEY,clinic text NOT NULL,email text UNIQUE NOT NULL,salt bytea NOT NULL,hash bytea NOT NULL)")
				exec("INSERT INTO accounts(clinic,email,salt,hash) VALUES('Clínica Igual','a@example.test','x','y'),('Clínica Igual','b@example.test','x','y')")
				exec("CREATE TABLE sessions(token bytea PRIMARY KEY,account bigint REFERENCES accounts ON DELETE CASCADE,expires timestamptz NOT NULL)")
				exec("INSERT INTO sessions(token,account,expires) SELECT 'tok1', id, now()+interval '1 hour' FROM accounts WHERE email='a@example.test'")
			case "invalid":
				exec("CREATE TABLE accounts(unexpected text)")
			}
			err := Migrate(ctx, db)
			if name == "invalid" {
				var issue *fault.Error
				if !errors.As(err, &issue) || issue.Code != fault.CodeSchemaMigrationFailed {
					t.Fatalf("expected a typed migration error, got %v", err)
				}
				var ledgerExists bool
				if err := db.QueryRow("SELECT to_regclass('schema_migrations') IS NOT NULL").Scan(&ledgerExists); err != nil || ledgerExists {
					t.Fatal("failed migration did not roll back")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = Migrate(ctx, db); err != nil {
				t.Fatal(err)
			}
			for _, version := range []string{"0001_auth.sql", "0002_tenancy_and_roles.sql", "0003_catalog_and_clients.sql", "0004_appointments_and_projections.sql", "0005_billing_and_packages.sql", "0006_campaigns_and_messaging.sql", "0007_outbox_and_alerts.sql", "0008_financial_idempotency_and_worker.sql", "0009_campaign_materialization.sql", "0010_performance_indexes.sql", "0011_campaign_resume_cursor.sql", "0012_care.sql", "0013_media_queue.sql", "0014_client_timeline.sql", "0015_case_visits.sql", "0016_questionnaires.sql", "0017_intake_drafts.sql"} {
				var n int
				if err = db.QueryRow("SELECT count(*) FROM schema_migrations WHERE version=$1", version).Scan(&n); err != nil || n != 1 {
					t.Fatalf("migration ledger %s is not idempotent: count=%d err=%v", version, n, err)
				}
			}
			if name == "fresh" {
				for _, tbl := range []string{
					"clinics", "memberships", "platform_roles", "audit_events",
					"professionals", "catalog_items", "clients",
					"appointments", "appointment_events",
					"dashboard_dirty", "dashboard_refresh_state",
					"dashboard_clinic_daily", "dashboard_clinic_monthly",
					"dashboard_clinic_current", "dashboard_admin_period",
					"sales", "sale_items", "installments", "payments",
					"financial_adjustments", "package_entitlements", "package_uses",
					"message_templates", "campaigns", "campaign_occurrences", "campaign_tasks", "contacts",
					"notification_rules", "email_outbox", "alerts",
					"worker_cursors", "care_cases", "care_entries", "care_documents", "care_assets", "care_media_jobs", "care_assignments", "care_audit",
				} {
					var exists bool
					if err = db.QueryRow("SELECT to_regclass($1) IS NOT NULL", tbl).Scan(&exists); err != nil || !exists {
						t.Fatalf("expected table %s to exist, err=%v", tbl, err)
					}
				}
				var colExists bool
				if err = db.QueryRow("SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='sessions' AND column_name='clinic_id')").Scan(&colExists); err != nil || !colExists {
					t.Fatalf("expected sessions.clinic_id column to exist, err=%v", err)
				}
				// Composite multi-tenant FK must reject client in Clinic A referencing professional in Clinic B.
				var clinicA, clinicB, profA, profB, clientA, svcA int64
				if err = db.QueryRow("INSERT INTO clinics(name) VALUES('A') RETURNING id").Scan(&clinicA); err != nil {
					t.Fatal(err)
				}
				if err = db.QueryRow("INSERT INTO clinics(name) VALUES('B') RETURNING id").Scan(&clinicB); err != nil {
					t.Fatal(err)
				}
				if err = db.QueryRow("INSERT INTO professionals(clinic_id, name) VALUES($1, 'Prof A') RETURNING id", clinicA).Scan(&profA); err != nil {
					t.Fatal(err)
				}
				if err = db.QueryRow("INSERT INTO professionals(clinic_id, name) VALUES($1, 'Prof B') RETURNING id", clinicB).Scan(&profB); err != nil {
					t.Fatal(err)
				}
				if _, err = db.Exec("INSERT INTO clients(clinic_id, name, owner_professional_id) VALUES($1, 'Client A', $2)", clinicA, profB); err == nil {
					t.Fatal("expected composite FK to reject cross-clinic owner_professional_id")
				}
				if err = db.QueryRow("INSERT INTO clients(clinic_id, name) VALUES($1, 'Client A') RETURNING id", clinicA).Scan(&clientA); err != nil {
					t.Fatal(err)
				}
				if err = db.QueryRow("INSERT INTO catalog_items(clinic_id, kind, name, price_cents, duration_minutes) VALUES($1, 'service', 'Limpeza', 10000, 60) RETURNING id", clinicA).Scan(&svcA); err != nil {
					t.Fatal(err)
				}
				// CHECK (end_at > start_at) must reject invalid appointment range.
				if _, err = db.Exec("INSERT INTO appointments(clinic_id, client_id, professional_id, service_id, start_at, end_at) VALUES($1,$2,$3,$4,'2026-12-20T12:00:00Z','2026-12-20T11:00:00Z')", clinicA, clientA, profA, svcA); err == nil {
					t.Fatal("expected CHECK (end_at > start_at) to reject invalid range")
				}
				// CHECK (discount_cents <= gross_cents) must reject invalid discount.
				if _, err = db.Exec("INSERT INTO sales(clinic_id, client_id, professional_id, status, gross_cents, discount_cents, net_cents) VALUES($1,$2,$3,'draft',1000,1500,-500)", clinicA, clientA, profA); err == nil {
					t.Fatal("expected CHECK (discount_cents <= gross_cents) to reject excessive discount")
				}
			}
			if name == "legacy" {
				var verified bool
				if err = db.QueryRow("SELECT email_verified FROM accounts WHERE email='a@example.test'").Scan(&verified); err != nil || verified {
					t.Fatal("legacy account was not preserved")
				}
				var clinicCount int
				if err = db.QueryRow("SELECT count(*) FROM clinics WHERE name='Clínica Igual'").Scan(&clinicCount); err != nil || clinicCount != 2 {
					t.Fatalf("expected 2 distinct clinics with same name, got %d err=%v", clinicCount, err)
				}
				var clinicA, clinicB, sessionClinic int64
				var ownerA, ownerB, activeA, activeB bool
				if err = db.QueryRow("SELECT m.clinic_id, m.role_owner, m.active FROM memberships m JOIN accounts a ON a.id=m.account_id WHERE a.email='a@example.test'").Scan(&clinicA, &ownerA, &activeA); err != nil {
					t.Fatalf("missing membership for account a: %v", err)
				}
				if err = db.QueryRow("SELECT m.clinic_id, m.role_owner, m.active FROM memberships m JOIN accounts a ON a.id=m.account_id WHERE a.email='b@example.test'").Scan(&clinicB, &ownerB, &activeB); err != nil {
					t.Fatalf("missing membership for account b: %v", err)
				}
				if clinicA == clinicB || !ownerA || !ownerB || !activeA || !activeB {
					t.Fatalf("unexpected legacy memberships: a=(%d,%v,%v) b=(%d,%v,%v)", clinicA, ownerA, activeA, clinicB, ownerB, activeB)
				}
				if err = db.QueryRow("SELECT clinic_id FROM sessions WHERE token='tok1'").Scan(&sessionClinic); err != nil || sessionClinic != clinicA {
					t.Fatalf("expected session clinic_id=%d, got %d err=%v", clinicA, sessionClinic, err)
				}
			}
		})
	}

	t.Run("concurrent", func(t *testing.T) {
		schema := "studio_migration_concurrent"
		if _, err := db.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
			t.Fatal(err)
		}
		defer db.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE")

		pool, err := sql.Open("postgres", withSearchPath(t, dsn, schema))
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		pool.SetMaxOpenConns(2)

		start := make(chan struct{})
		errs := make(chan error, 2)
		var wg sync.WaitGroup
		for range 2 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				errs <- Migrate(ctx, pool)
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("concurrent migration failed: %v", err)
			}
		}
		for _, version := range []string{"0001_auth.sql", "0002_tenancy_and_roles.sql", "0003_catalog_and_clients.sql", "0004_appointments_and_projections.sql", "0005_billing_and_packages.sql"} {
			var n int
			if err := pool.QueryRow("SELECT count(*) FROM schema_migrations WHERE version=$1", version).Scan(&n); err != nil || n != 1 {
				t.Fatalf("expected exactly 1 ledger entry for %s, got %d err=%v", version, n, err)
			}
		}
	})
}
