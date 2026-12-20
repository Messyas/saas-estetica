package main

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
)

func TestCLIProvisioning(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	adminDB, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer adminDB.Close()
	ctx := context.Background()
	const schema = "studio_cli_test"
	if _, err := adminDB.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err := adminDB.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = adminDB.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") }()

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	t.Setenv("DATABASE_URL", u.String())
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	const pass = "uma-frase-longa-unica"

	if issue := run(ctx, logger, []string{"create-user", "Clínica CLI", "owner@example.test"}, strings.NewReader(pass+"\n")); issue != nil {
		t.Fatalf("create-user failed: %v", issue)
	}
	if issue := run(ctx, logger, []string{"grant-admin", "owner@example.test"}, nil); issue != nil {
		t.Fatalf("grant-admin failed: %v", issue)
	}
	if issue := run(ctx, logger, []string{"grant-admin-finance", "owner@example.test"}, nil); issue != nil {
		t.Fatalf("grant-admin-finance failed: %v", issue)
	}

	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	store := identity.NewStore(db)
	ownerID, err := store.AccountByEmail(ctx, "owner@example.test")
	if err != nil {
		t.Fatal(err)
	}
	clinics, err := store.ListAccountClinics(ctx, ownerID)
	if err != nil || len(clinics) != 1 {
		t.Fatalf("expected 1 clinic, got %+v err=%v", clinics, err)
	}
	clinicID := strconv.FormatInt(clinics[0].ClinicID, 10)

	var pAdmin, pFin, pActive bool
	if err := db.QueryRowContext(ctx, "SELECT platform_admin, platform_finance_read, active FROM platform_roles WHERE account_id=$1", ownerID).Scan(&pAdmin, &pFin, &pActive); err != nil || !pAdmin || !pFin || !pActive {
		t.Fatalf("expected platform_admin and finance_read active, got (%v,%v,%v) err=%v", pAdmin, pFin, pActive, err)
	}

	// Add brand-new member to explicit clinic ID.
	if issue := run(ctx, logger, []string{"add-member", clinicID, "op@example.test", "operator"}, strings.NewReader(pass+"\n")); issue != nil {
		t.Fatalf("add-member (new) failed: %v", issue)
	}
	members, err := store.ListMembers(ctx, clinics[0].ClinicID)
	if err != nil || len(members) != 2 {
		t.Fatalf("expected 2 members, got %+v err=%v", members, err)
	}

	// Create second clinic and link existing operator account by explicit clinic ID.
	if issue := run(ctx, logger, []string{"create-user", "Clínica CLI", "owner2@example.test"}, strings.NewReader(pass+"\n")); issue != nil {
		t.Fatalf("second create-user failed: %v", issue)
	}
	owner2ID, err := store.AccountByEmail(ctx, "owner2@example.test")
	if err != nil {
		t.Fatal(err)
	}
	clinics2, err := store.ListAccountClinics(ctx, owner2ID)
	if err != nil || len(clinics2) != 1 || clinics2[0].ClinicID == clinics[0].ClinicID {
		t.Fatalf("expected distinct second clinic, got %+v vs %+v err=%v", clinics2, clinics, err)
	}
	if issue := run(ctx, logger, []string{"add-member", strconv.FormatInt(clinics2[0].ClinicID, 10), "op@example.test", "finance"}, bytes.NewReader(nil)); issue != nil {
		t.Fatalf("add-member (existing) failed: %v", issue)
	}

	if issue := run(ctx, logger, []string{"revoke-admin", "owner@example.test"}, nil); issue != nil {
		t.Fatalf("revoke-admin failed: %v", issue)
	}
	if err := db.QueryRowContext(ctx, "SELECT platform_admin, platform_finance_read, active FROM platform_roles WHERE account_id=$1", ownerID).Scan(&pAdmin, &pFin, &pActive); err != nil || pAdmin || pFin || pActive {
		t.Fatalf("expected revoked platform role, got (%v,%v,%v) err=%v", pAdmin, pFin, pActive, err)
	}

	// Invalid arguments return typed CodeInvalidCommandArguments.
	for _, bad := range [][]string{
		{"unknown"},
		{"create-user", "only-one"},
		{"grant-admin"},
		{"revoke-admin"},
		{"add-member", "not-an-id", "x@example.test", "operator"},
	} {
		issue := run(ctx, logger, bad, nil)
		if issue == nil || issue.Code != fault.CodeInvalidCommandArguments {
			t.Errorf("expected INVALID_COMMAND_ARGUMENTS for %v, got %v", bad, issue)
		}
	}
	// Unknown account email returns 404.
	if issue := run(ctx, logger, []string{"grant-admin", "missing@example.test"}, nil); issue == nil || issue.Code != fault.CodeResourceNotFound {
		t.Errorf("expected RESOURCE_NOT_FOUND for missing account, got %v", issue)
	}
}
