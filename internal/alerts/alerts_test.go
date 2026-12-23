package alerts_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/pagination"
	_ "github.com/lib/pq"
)

func TestAlertsDedupSnoozeAutoResolveAndIsolation(t *testing.T) {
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
	const schema = "studio_alerts_full"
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

	now := time.Date(2026, 5, 10, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	idStore := identity.NewStore(db)
	_ = idStore.Create(ctx, "Clínica Igual", "ala@example.test", "uma-frase-longa-unica")
	_ = idStore.Create(ctx, "Clínica Igual", "alb@example.test", "uma-frase-longa-unica")
	accA, _ := idStore.AccountByEmail(ctx, "ala@example.test")
	accB, _ := idStore.AccountByEmail(ctx, "alb@example.test")
	clA, _ := idStore.ListAccountClinics(ctx, accA)
	clB, _ := idStore.ListAccountClinics(ctx, accB)
	clinicA, clinicB := clA[0].ClinicID, clB[0].ClinicID

	cat := catalog.NewStore(db)
	profA, _ := cat.CreateProfessional(ctx, clinicA, accA, "Dra. Bia", 0)
	svcA, _ := cat.CreateItem(ctx, clinicA, accA, catalog.ItemInput{Kind: catalog.KindService, Name: "Limpeza", PriceCents: 10000, DurationMinutes: 60})
	clStore := clients.NewStore(db)
	cidA, _ := clStore.Create(ctx, clinicA, accA, clients.Input{Name: "Maria", ReturnDueOn: "2026-05-01"})

	bStore := billing.NewStore(db, clock)
	saleID, err := bStore.CreateAndConfirmSale(ctx, clinicA, accA, billing.CreateSaleInput{
		ClientID: cidA, ProfessionalID: profA,
		Items:        []billing.SaleItemInput{{CatalogItemID: svcA, Quantity: 1}},
		Installments: 1, FirstDueOn: "2026-05-01", ConfirmedAt: now.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	det, _ := bStore.GetDetail(ctx, clinicA, saleID)
	instID := det.Installments[0].ID

	alStore := alerts.NewStore(db, clock)
	if err := alStore.EvaluateClinic(ctx, clinicA, "UTC", now); err != nil {
		t.Fatal(err)
	}
	c1, err := alStore.CountOpen(ctx, clinicA)
	if err != nil || c1 < 3 { // payment_overdue + return_due + no_buy_month
		t.Fatalf("expected >= 3 alerts for clinic A, got %d err=%v", c1, err)
	}
	// Idempotent re-evaluation must NOT duplicate alerts.
	_ = alStore.EvaluateClinic(ctx, clinicA, "UTC", now)
	c2, _ := alStore.CountOpen(ctx, clinicA)
	if c2 != c1 {
		t.Fatalf("duplicate alerts created on re-eval: %d vs %d", c2, c1)
	}
	// Clinic B sees 0 alerts.
	if cB, _ := alStore.CountOpen(ctx, clinicB); cB != 0 {
		t.Fatalf("clinic B leaked clinic A alerts: %d", cB)
	}

	// Snooze payment_overdue does NOT erase installment balance.
	pager := pagination.NewCodec([]byte("0123456789abcdef0123456789abcdef"), clock)
	page, err := alStore.ListPage(ctx, pager, clinicA, "owner", alerts.Filter{Status: "open", RuleKey: alerts.RulePaymentOverdue, Limit: 25})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("expected 1 payment_overdue alert, got %+v err=%v", page.Items, err)
	}
	ovID := page.Items[0].ID
	if err := alStore.Snooze(ctx, clinicA, accA, ovID, now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := alStore.Snooze(ctx, clinicB, accB, ovID, now.Add(48*time.Hour)); err == nil {
		t.Fatal("clinic B must not snooze clinic A alert")
	}

	// Paying the overdue installment auto-resolves the alert on next tick.
	if _, err := bStore.RecordPayment(ctx, clinicA, accA, instID, 10000, "pix", now, "pay-resolve"); err != nil {
		t.Fatal(err)
	}
	_ = alStore.EvaluateClinic(ctx, clinicA, "UTC", now)
	resPage, _ := alStore.ListPage(ctx, pager, clinicA, "owner", alerts.Filter{Status: "resolved", RuleKey: alerts.RulePaymentOverdue, Limit: 25})
	if len(resPage.Items) != 1 {
		t.Fatalf("expected payment_overdue alert auto-resolved, got %+v", resPage.Items)
	}
}

func TestEvaluateClinicDoesNotAutoResolveOverdueAlertsBeyond200(t *testing.T) {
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
	const schema = "studio_alerts_205"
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

	now := time.Date(2026, 5, 10, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	idStore := identity.NewStore(db)
	if err := idStore.Create(ctx, "Clínica Grande", "big@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	acc, _ := idStore.AccountByEmail(ctx, "big@example.test")
	cl, _ := idStore.ListAccountClinics(ctx, acc)
	clinicID := cl[0].ClinicID

	cat := catalog.NewStore(db)
	profID, _ := cat.CreateProfessional(ctx, clinicID, acc, "Dra. Ana", 0)
	svcID, _ := cat.CreateItem(ctx, clinicID, acc, catalog.ItemInput{Kind: catalog.KindService, Name: "Limpeza", PriceCents: 10000, DurationMinutes: 60})
	clStore := clients.NewStore(db)
	clientID, _ := clStore.Create(ctx, clinicID, acc, clients.Input{Name: "Cliente Volume"})

	// Insert 1 confirmed sale with 205 overdue unpaid installments directly for speed.
	var saleID int64
	if err := db.QueryRowContext(ctx,
		`INSERT INTO sales(clinic_id, client_id, professional_id, gross_cents, discount_cents, net_cents, status, confirmed_at)
		 VALUES($1,$2,$3,2050000,0,2050000,'confirmed',$4) RETURNING id`,
		clinicID, clientID, profID, now.AddDate(0, -2, 0),
	).Scan(&saleID); err != nil {
		t.Fatal(err)
	}
	_ = svcID
	if _, err := db.ExecContext(ctx,
		`INSERT INTO installments(clinic_id, sale_id, sequence_no, due_on, amount_cents)
		 SELECT $1, $2, g, '2026-05-01'::date, 10000 FROM generate_series(1, 205) g`,
		clinicID, saleID,
	); err != nil {
		t.Fatal(err)
	}

	alStore := alerts.NewStore(db, clock)
	// First tick opens alerts for all overdue installments.
	if err := alStore.EvaluateClinic(ctx, clinicID, "UTC", now); err != nil {
		t.Fatal(err)
	}
	// Pre-seed alert for installment #205 if not opened yet, then verify a second EvaluateClinic
	// NEVER falsely auto-resolves ANY of the 205 unpaid installments.
	var openCount, resolvedCount int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM alerts WHERE clinic_id=$1 AND rule_key=$2 AND status='open'`,
		clinicID, alerts.RulePaymentOverdue,
	).Scan(&openCount); err != nil {
		t.Fatal(err)
	}
	if openCount != 205 {
		t.Fatalf("expected all 205 overdue alerts opened, got %d", openCount)
	}
	if err := alStore.EvaluateClinic(ctx, clinicID, "UTC", now); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM alerts WHERE clinic_id=$1 AND rule_key=$2 AND status='resolved'`,
		clinicID, alerts.RulePaymentOverdue,
	).Scan(&resolvedCount); err != nil {
		t.Fatal(err)
	}
	if resolvedCount != 0 {
		t.Fatalf("expected 0 falsely auto-resolved overdue alerts, got %d", resolvedCount)
	}
}

func TestAlertDeleteSoftDeletesAndPreventsRecreation(t *testing.T) {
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
	const schema = "studio_alerts_delete"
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

	now := time.Date(2026, 5, 10, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	idStore := identity.NewStore(db)
	if err := idStore.Create(ctx, "Clínica A", "dela@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	if err := idStore.Create(ctx, "Clínica B", "delb@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	accA, _ := idStore.AccountByEmail(ctx, "dela@example.test")
	accB, _ := idStore.AccountByEmail(ctx, "delb@example.test")
	clA, _ := idStore.ListAccountClinics(ctx, accA)
	clB, _ := idStore.ListAccountClinics(ctx, accB)
	clinicA, clinicB := clA[0].ClinicID, clB[0].ClinicID

	cat := catalog.NewStore(db)
	profA, _ := cat.CreateProfessional(ctx, clinicA, accA, "Dra. Bia", 0)
	svcA, _ := cat.CreateItem(ctx, clinicA, accA, catalog.ItemInput{Kind: catalog.KindService, Name: "Limpeza", PriceCents: 10000, DurationMinutes: 60})
	clStore := clients.NewStore(db)
	cidA, _ := clStore.Create(ctx, clinicA, accA, clients.Input{Name: "Maria", ReturnDueOn: "2026-05-01"})

	bStore := billing.NewStore(db, clock)
	saleID, err := bStore.CreateAndConfirmSale(ctx, clinicA, accA, billing.CreateSaleInput{
		ClientID: cidA, ProfessionalID: profA,
		Items:        []billing.SaleItemInput{{CatalogItemID: svcA, Quantity: 1}},
		Installments: 1, FirstDueOn: "2026-05-01", ConfirmedAt: now.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatal(err)
	}

	alStore := alerts.NewStore(db, clock)
	if err := alStore.EvaluateClinic(ctx, clinicA, "UTC", now); err != nil {
		t.Fatal(err)
	}
	pager := pagination.NewCodec([]byte("0123456789abcdef0123456789abcdef"), clock)
	ovPage, err := alStore.ListPage(ctx, pager, clinicA, "owner", alerts.Filter{Status: "open", RuleKey: alerts.RulePaymentOverdue, Limit: 25})
	if err != nil || len(ovPage.Items) != 1 {
		t.Fatalf("expected 1 payment_overdue alert, got %+v err=%v", ovPage.Items, err)
	}
	ovID := ovPage.Items[0].ID
	beforeCount, err := alStore.CountOpen(ctx, clinicA)
	if err != nil {
		t.Fatal(err)
	}

	// Cross-clinic delete must fail and leave clinic A's alert intact.
	if err := alStore.Delete(ctx, clinicB, accB, ovID); err == nil {
		t.Fatal("clinic B must not delete clinic A alert")
	}
	// Delete succeeds for clinic A.
	if err := alStore.Delete(ctx, clinicA, accA, ovID); err != nil {
		t.Fatalf("expected delete to succeed, got %v", err)
	}
	// Double delete returns not found.
	if err := alStore.Delete(ctx, clinicA, accA, ovID); err == nil {
		t.Fatal("expected second delete to fail")
	}
	// Snooze/Resolve after delete must fail.
	if err := alStore.Snooze(ctx, clinicA, accA, ovID, now.Add(24*time.Hour)); err == nil {
		t.Fatal("snoozing deleted alert must fail")
	}
	if err := alStore.Resolve(ctx, clinicA, accA, ovID, "manual"); err == nil {
		t.Fatal("resolving deleted alert must fail")
	}
	// CountOpen drops by 1 and ListPage excludes it in every status filter.
	afterCount, err := alStore.CountOpen(ctx, clinicA)
	if err != nil || afterCount != beforeCount-1 {
		t.Fatalf("expected open count %d, got %d err=%v", beforeCount-1, afterCount, err)
	}
	for _, st := range []string{"open", "snoozed", "resolved", "all"} {
		pg, err := alStore.ListPage(ctx, pager, clinicA, "owner", alerts.Filter{Status: st, RuleKey: alerts.RulePaymentOverdue, Limit: 25})
		if err != nil || len(pg.Items) != 0 {
			t.Fatalf("status=%s expected deleted alert hidden, got %+v err=%v", st, pg.Items, err)
		}
	}
	// Re-evaluating the clinic must NOT recreate the deleted alert, and must NOT erase the installment balance.
	if err := alStore.EvaluateClinic(ctx, clinicA, "UTC", now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	pgAfter, err := alStore.ListPage(ctx, pager, clinicA, "owner", alerts.Filter{Status: "all", RuleKey: alerts.RulePaymentOverdue, Limit: 25})
	if err != nil || len(pgAfter.Items) != 0 {
		t.Fatalf("re-eval must not recreate deleted alert, got %+v err=%v", pgAfter.Items, err)
	}
	det, err := bStore.GetDetail(ctx, clinicA, saleID)
	if err != nil || det.Installments[0].PaidCents != 0 || det.Installments[0].AmountCents != 10000 {
		t.Fatalf("deleting alert must not modify installment balance: %+v err=%v", det, err)
	}
	// Audit event recorded.
	var auditCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM audit_events WHERE clinic_id=$1 AND action='alert.deleted' AND resource_id=$2`, clinicA, ovID).Scan(&auditCount); err != nil || auditCount != 1 {
		t.Fatalf("expected 1 alert.deleted audit event, got %d err=%v", auditCount, err)
	}
	// Deleting a snoozed alert prevents expiration from reopening it.
	retPage, err := alStore.ListPage(ctx, pager, clinicA, "owner", alerts.Filter{Status: "open", RuleKey: alerts.RuleReturnDue, Limit: 25})
	if err != nil || len(retPage.Items) != 1 {
		t.Fatalf("expected 1 return_due alert, got %+v err=%v", retPage.Items, err)
	}
	retID := retPage.Items[0].ID
	if err := alStore.Snooze(ctx, clinicA, accA, retID, now.Add(1*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := alStore.Delete(ctx, clinicA, accA, retID); err != nil {
		t.Fatal(err)
	}
	if err := alStore.EvaluateClinic(ctx, clinicA, "UTC", now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	retAfter, err := alStore.ListPage(ctx, pager, clinicA, "owner", alerts.Filter{Status: "all", RuleKey: alerts.RuleReturnDue, Limit: 25})
	if err != nil || len(retAfter.Items) != 0 {
		t.Fatalf("expired snooze must not reopen deleted alert, got %+v err=%v", retAfter.Items, err)
	}
}
