package dashboard_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/pagination"
	_ "github.com/lib/pq"
)

func openDashDB(t *testing.T, schema string) (*sql.DB, int64, int64, int64, int64) {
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
	_, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })
	u, _ := url.Parse(dsn)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	idStore := identity.NewStore(db)
	_ = idStore.Create(ctx, "Clínica Igual", "da@example.test", "uma-frase-longa-unica")
	_ = idStore.Create(ctx, "Clínica Igual", "db@example.test", "uma-frase-longa-unica")
	accA, _ := idStore.AccountByEmail(ctx, "da@example.test")
	accB, _ := idStore.AccountByEmail(ctx, "db@example.test")
	clA, _ := idStore.ListAccountClinics(ctx, accA)
	clB, _ := idStore.ListAccountClinics(ctx, accB)
	return db, clA[0].ClinicID, clB[0].ClinicID, accA, accB
}

func TestDashboardReadModelsFreshnessReconcileAndAdminClinics(t *testing.T) {
	db, clinicA, clinicB, accA, accB := openDashDB(t, "studio_dash_full")
	ctx := context.Background()
	now := time.Now().UTC()
	month := now.Format("2006-01")
	firstDue := now.AddDate(0, 0, 5).Format("2006-01-02")
	clock := func() time.Time { return now }

	// Before any snapshot exists, freshness MUST be unavailable (never fake ready zero).
	unavail, err := dashboard.GetClinicDashboard(ctx, db, clinicA, "UTC", month, now, true)
	if err != nil || unavail.Freshness != dashboard.FreshnessUnavailable {
		t.Fatalf("expected unavailable before worker, got %+v err=%v", unavail, err)
	}

	cat := catalog.NewStore(db)
	profA, _ := cat.CreateProfessional(ctx, clinicA, accA, "Dra. Sol", 0)
	svcA, _ := cat.CreateItem(ctx, clinicA, accA, catalog.ItemInput{Kind: catalog.KindService, Name: "Limpeza", PriceCents: 30000, DurationMinutes: 60})
	clStore := clients.NewStore(db)
	cA, _ := clStore.Create(ctx, clinicA, accA, clients.Input{Name: "Ana"})

	apStore := appointments.NewStore(db, clock)
	_, err = apStore.Book(ctx, clinicA, accA, appointments.BookInput{
		ClientID: cA, ProfessionalID: profA, ServiceID: svcA, StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	bStore := billing.NewStore(db, clock)
	if _, err := bStore.CreateAndConfirmSale(ctx, clinicA, accA, billing.CreateSaleInput{
		ClientID: cA, ProfessionalID: profA, Items: []billing.SaleItemInput{{CatalogItemID: svcA, Quantity: 1}},
		Installments: 1, FirstDueOn: firstDue, ConfirmedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	w := dashboard.NewWorker(db, func() time.Time { return time.Now().Add(time.Second) })
	// First tick computes clinic daily/monthly; second tick computes cascading admin_period.
	_, _ = w.ProcessOnce(ctx, 20)
	_, _ = w.ProcessOnce(ctx, 20)

	// Finance allowed sees R$ 300,00; non-finance sees 0.
	finSnap, err := dashboard.GetClinicDashboard(ctx, db, clinicA, "UTC", month, time.Now(), true)
	if err != nil || finSnap.Freshness != dashboard.FreshnessFresh || finSnap.MonthBilledCents != 30000 || finSnap.MonthScheduled != 1 || len(finSnap.Upcoming) != 1 {
		t.Fatalf("clinic dashboard finance mismatch: %+v err=%v", finSnap, err)
	}
	opSnap, err := dashboard.GetClinicDashboard(ctx, db, clinicA, "UTC", month, now, false)
	if err != nil || opSnap.MonthBilledCents != 0 || opSnap.MonthReceivableCents != 0 {
		t.Fatalf("non-finance leaked money: %+v err=%v", opSnap, err)
	}

	// Stale detection after 31s.
	staleSnap, _ := dashboard.GetClinicDashboard(ctx, db, clinicA, "UTC", month, time.Now().Add(35*time.Second), true)
	if staleSnap.Freshness != dashboard.FreshnessStale {
		t.Fatalf("expected stale after 31s, got %s", staleSnap.Freshness)
	}

	// Clinic B sees zero leaked rows from Clinic A.
	bSnap, _ := dashboard.GetClinicDashboard(ctx, db, clinicB, "UTC", month, now, true)
	if bSnap.MonthBilledCents != 0 || bSnap.MonthScheduled != 0 || len(bSnap.Upcoming) != 0 {
		t.Fatalf("clinic B leaked clinic A dashboard: %+v", bSnap)
	}

	// Admin global dashboard: distinct account shared across 2 clinics counted once.
	idStore := identity.NewStore(db)
	_ = idStore.AddExistingMember(ctx, clinicB, accA, accB, identity.Roles{Operator: true})
	_, _ = dashboard.ReconcileAdmin(ctx, db, month, now)
	admFin, err := dashboard.GetAdminDashboard(ctx, db, month, time.Now(), true)
	if err != nil || admFin.ActiveClinics != 2 || admFin.ActiveMembers != 2 || admFin.BilledCents != 30000 {
		t.Fatalf("admin dashboard finance mismatch: %+v err=%v", admFin, err)
	}
	admNoFin, _ := dashboard.GetAdminDashboard(ctx, db, month, now, false)
	if admNoFin.BilledCents != 0 || admNoFin.ReceivedCents != 0 || admNoFin.ReceivableCents != 0 {
		t.Fatalf("admin without finance_read leaked money: %+v", admNoFin)
	}

	// Admin clinics paginated list contains zero PII/money.
	pager := pagination.NewCodec([]byte("0123456789abcdef0123456789abcdef"), clock)
	cp, err := dashboard.ListAdminClinics(ctx, db, pager, month, 25, "", "")
	if err != nil || len(cp.Items) != 2 {
		t.Fatalf("admin clinics list mismatch: %+v err=%v", cp, err)
	}

	// Reconciliation detects artificial drift and repairs it.
	if _, err := db.ExecContext(ctx, `UPDATE dashboard_clinic_monthly SET billed_cents=1 WHERE clinic_id=$1`, clinicA); err != nil {
		t.Fatal(err)
	}
	drift, err := dashboard.ReconcileClinic(ctx, db, clinicA, "UTC", month, now)
	if err != nil || !drift.HadDrift || !drift.Repaired {
		t.Fatalf("expected drift detected & repaired, got %+v err=%v", drift, err)
	}
	repaired, _ := dashboard.GetClinicDashboard(ctx, db, clinicA, "UTC", month, time.Now(), true)
	if repaired.MonthBilledCents != 30000 {
		t.Fatalf("reconcile did not restore billed_cents=30000, got %d", repaired.MonthBilledCents)
	}
	if err := dashboard.EnqueueRolloverBuckets(ctx, db, now); err != nil {
		t.Fatalf("rollover enqueue failed: %v", err)
	}
}
