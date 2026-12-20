package database

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
)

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
			exec("CREATE SCHEMA " + schema)
			defer exec("DROP SCHEMA " + schema + " CASCADE")
			exec("SET search_path=" + schema)
			switch name {
			case "legacy":
				// Earliest schema before auth additions. The existing account must survive.
				exec("CREATE TABLE accounts(id bigserial PRIMARY KEY,clinic text NOT NULL,email text UNIQUE NOT NULL,salt bytea NOT NULL,hash bytea NOT NULL)")
				exec("INSERT INTO accounts(clinic,email,salt,hash) VALUES('fixture','test@example.test','x','y')")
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
			var n int
			if err = db.QueryRow("SELECT count(*) FROM schema_migrations WHERE version='0001_auth.sql'").Scan(&n); err != nil || n != 1 {
				t.Fatal("migration ledger is not idempotent")
			}
			if name == "legacy" {
				var verified bool
				if err = db.QueryRow("SELECT email_verified FROM accounts WHERE email='test@example.test'").Scan(&verified); err != nil || verified {
					t.Fatal("legacy account was not preserved")
				}
			}
		})
	}
}
