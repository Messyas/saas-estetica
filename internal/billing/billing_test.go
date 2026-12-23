package billing

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
	_ "github.com/lib/pq"
)

type billingFixture struct {
	db               *sql.DB
	store            Store
	catStore         catalog.Store
	clinicA, clinicB int64
	actorA, actorB   int64
	profA, profB     int64
	clientA, clientB int64
	pkgA, svcA       int64
	tz               string
}

func openBillingFixture(t *testing.T, schema string) billingFixture {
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
	if err := idStore.Create(ctx, "Clínica Igual", "a@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	if err := idStore.Create(ctx, "Clínica Igual", "b@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	actorA, _ := idStore.AccountByEmail(ctx, "a@example.test")
	actorB, _ := idStore.AccountByEmail(ctx, "b@example.test")
	clA, _ := idStore.ListAccountClinics(ctx, actorA)
	clB, _ := idStore.ListAccountClinics(ctx, actorB)

	catStore := catalog.NewStore(db)
	profA, _ := catStore.CreateProfessional(ctx, clA[0].ClinicID, actorA, "Dra. Ana", 0)
	profB, _ := catStore.CreateProfessional(ctx, clB[0].ClinicID, actorB, "Dra. Ana", 0)
	pkgA, _ := catStore.CreateItem(ctx, clA[0].ClinicID, actorA, catalog.ItemInput{
		Kind: catalog.KindPackage, Name: "Pacote 5 Sessões", PriceCents: 60000, SessionCount: 5,
	})
	svcA, _ := catStore.CreateItem(ctx, clA[0].ClinicID, actorA, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Retoque", PriceCents: 5000, DurationMinutes: 30,
	})
	cStore := clients.NewStore(db)
	clientA, _ := cStore.Create(ctx, clA[0].ClinicID, actorA, clients.Input{Name: "Ana"})
	clientB, _ := cStore.Create(ctx, clB[0].ClinicID, actorB, clients.Input{Name: "Bia"})

	return billingFixture{
		db: db, store: NewStore(db, nil), catStore: catStore,
		clinicA: clA[0].ClinicID, clinicB: clB[0].ClinicID,
		actorA: actorA, actorB: actorB,
		profA: profA, profB: profB,
		clientA: clientA, clientB: clientB,
		pkgA: pkgA, svcA: svcA,
		tz: "America/Manaus",
	}
}

func TestSplitInstallments(t *testing.T) {
	parts, err := SplitInstallments(10000, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 3 || parts[0] != 3333 || parts[1] != 3333 || parts[2] != 3334 {
		t.Fatalf("unexpected split: %v", parts)
	}
	for _, bad := range []int{0, -1, 25} {
		if _, err := SplitInstallments(10000, bad); err == nil {
			t.Errorf("expected error for count=%d", bad)
		}
	}
}

func TestMandatoryPackageAccountingExample(t *testing.T) {
	fx := openBillingFixture(t, "studio_billing_example")
	ctx := context.Background()

	mar10 := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	mar31 := time.Date(2026, 3, 31, 23, 0, 0, 0, time.UTC)
	apr05 := time.Date(2026, 4, 5, 15, 0, 0, 0, time.UTC)
	apr20 := time.Date(2026, 4, 20, 15, 0, 0, 0, time.UTC)
	apr30 := time.Date(2026, 4, 30, 23, 0, 0, 0, time.UTC)

	// March: confirm R$ 600 package (3 installments of R$ 200), pay R$ 200 in March.
	saleID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: fx.pkgA, Quantity: 1}},
		Installments: 3, FirstDueOn: "2026-03-10", ConfirmedAt: mar10,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Mutating/archiving catalog item must NOT affect frozen sale snapshot.
	if err := fx.catStore.SetItemActive(ctx, fx.clinicA, fx.actorA, fx.pkgA, false); err != nil {
		t.Fatal(err)
	}
	det, err := fx.store.GetDetail(ctx, fx.clinicA, saleID)
	if err != nil || len(det.Installments) != 3 || len(det.Entitlements) != 1 || det.Items[0].UnitPriceCents != 60000 {
		t.Fatalf("unexpected confirmed package detail: %+v err=%v", det, err)
	}
	if _, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, det.Installments[0].ID, 20000, "pix", mar10, "pay-mar"); err != nil {
		t.Fatal(err)
	}

	// March indicators as of March 31: billed 60000, received 20000, receivable 40000, buyers 1, ticket 60000.
	zone, err := time.LoadLocation(fx.tz)
	if err != nil {
		t.Fatal(err)
	}
	checkOverview := func(at time.Time, purchases, balance, sessions int64, due string) {
		t.Helper()
		snap, err := fx.store.Overview(ctx, fx.clinicA, fx.clientA, at.In(zone))
		if err != nil || snap.Purchased != purchases || snap.Open != balance || snap.Remaining != sessions || snap.Overdue != 0 || snap.NextDue != due || snap.NextSale != saleID {
			t.Fatalf("overview at %s: %+v %v", at, snap, err)
		}
	}
	checkOverview(mar31, 60000, 40000, 5, "10/04/2026")
	checkOverview(time.Date(2026, 4, 1, 0, 0, 0, 0, zone), 0, 40000, 5, "10/04/2026")
	marInd, err := fx.store.Indicators(ctx, fx.clinicA, fx.tz, "2026-03", mar31)
	if err != nil {
		t.Fatal(err)
	}
	if marInd.BilledCents != 60000 || marInd.ReceivedCents != 20000 || marInd.ReceivableCents != 40000 || marInd.DistinctBuyers != 1 || !marInd.HasAverageTicket || marInd.AverageTicketCents != 60000 {
		t.Fatalf("march indicators mismatch: %+v", marInd)
	}

	// April: consume 1 package session (0 new billing), pay 2nd R$ 200 in April.
	if err := fx.store.ConsumePackageSession(ctx, fx.clinicA, fx.actorA, det.Entitlements[0].ID, 0, apr05, "use-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, det.Installments[1].ID, 20000, "pix", apr05, "pay-apr"); err != nil {
		t.Fatal(err)
	}
	checkOverview(apr05, 0, 20000, 4, "10/05/2026")
	aprBefore, err := fx.store.Indicators(ctx, fx.clinicA, fx.tz, "2026-04", apr05.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if aprBefore.BilledCents != 0 || aprBefore.ReceivedCents != 20000 || aprBefore.ReceivableCents != 20000 || aprBefore.DistinctBuyers != 0 || aprBefore.HasAverageTicket {
		t.Fatalf("april (before new sale) indicators mismatch: %+v", aprBefore)
	}

	// Verify March historical as-of snapshot was NOT mutated by April payment!
	marAgain, err := fx.store.Indicators(ctx, fx.clinicA, fx.tz, "2026-03", mar31)
	if err != nil || marAgain.ReceivableCents != 40000 {
		t.Fatalf("as-of march receivable drifted after april payment: %+v err=%v", marAgain, err)
	}

	// April: new R$ 50 sale -> billed 5000, received 20000, receivable 25000, buyers 1, ticket 5000.
	if _, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: fx.svcA, Quantity: 1}},
		Installments: 1, FirstDueOn: "2026-05-10", ConfirmedAt: apr20,
	}); err != nil {
		t.Fatal(err)
	}
	checkOverview(apr30, 5000, 25000, 4, "10/05/2026")
	aprAfter, err := fx.store.Indicators(ctx, fx.clinicA, fx.tz, "2026-04", apr30)
	if err != nil {
		t.Fatal(err)
	}
	if aprAfter.BilledCents != 5000 || aprAfter.ReceivedCents != 20000 || aprAfter.ReceivableCents != 25000 || aprAfter.DistinctBuyers != 1 || !aprAfter.HasAverageTicket || aprAfter.AverageTicketCents != 5000 {
		t.Fatalf("april (after R$50 sale) indicators mismatch: %+v", aprAfter)
	}
}

func TestConcurrentPaymentsAndIdempotency(t *testing.T) {
	fx := openBillingFixture(t, "studio_billing_pay_race")
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)

	saleID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: fx.pkgA, Quantity: 1}},
		Installments: 3, FirstDueOn: "2026-12-19", ConfirmedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	det, _ := fx.store.GetDetail(ctx, fx.clinicA, saleID)
	instID := det.Installments[0].ID // 20000

	// Idempotent replay returns same payment ID without duplicating.
	pay1, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, instID, 12000, "pix", now, "idem-12k")
	if err != nil {
		t.Fatal(err)
	}
	payReplay, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, instID, 12000, "pix", now, "idem-12k")
	if err != nil || payReplay != pay1 {
		t.Fatalf("expected idempotent replay %d, got %d err=%v", pay1, payReplay, err)
	}
	if _, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, instID, 8001, "pix", now, ""); err == nil {
		t.Fatal("expected PAYMENT_EXCEEDS_BALANCE paying 8001 on remaining 8000")
	}
	if _, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, instID, 8000, "cash", now, ""); err != nil {
		t.Fatalf("expected paying remaining 8000 to succeed: %v", err)
	}

	// Race two 15000 payments on second 20000 installment.
	inst2 := det.Installments[1].ID
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, key := range []string{"race-1", "race-2"} {
		wg.Add(1)
		go func(k string) {
			defer wg.Done()
			<-start
			_, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, inst2, 15000, "pix", now, k)
			errs <- err
		}(key)
	}
	close(start)
	wg.Wait()
	close(errs)
	var okCount, exceedCount int
	for err := range errs {
		if err == nil {
			okCount++
			continue
		}
		var fe *fault.Error
		if errors.As(err, &fe) && fe.Code == fault.CodePaymentExceedsBalance {
			exceedCount++
			continue
		}
		t.Fatalf("unexpected concurrent payment error: %v", err)
	}
	if okCount != 1 || exceedCount != 1 {
		t.Fatalf("expected 1 success and 1 PAYMENT_EXCEEDS_BALANCE, got ok=%d exceed=%d", okCount, exceedCount)
	}
}

func TestReturnCancellationAndRefund(t *testing.T) {
	fx := openBillingFixture(t, "studio_billing_return")
	ctx := context.Background()
	mar := time.Date(2026, 3, 10, 15, 0, 0, 0, time.UTC)
	apr := time.Date(2026, 4, 10, 15, 0, 0, 0, time.UTC)

	saleID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: fx.pkgA, Quantity: 1}},
		Installments: 3, FirstDueOn: "2026-03-10", ConfirmedAt: mar,
	})
	if err != nil {
		t.Fatal(err)
	}
	det, _ := fx.store.GetDetail(ctx, fx.clinicA, saleID)
	if _, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, det.Installments[0].ID, 20000, "pix", mar, "p1"); err != nil {
		t.Fatal(err)
	}

	// Return 50000 of 60000 sale with 20000 already paid -> cancels 40000 open balance + refunds 10000.
	if err := fx.store.RecordReturn(ctx, fx.clinicA, fx.actorA, saleID, 50000, apr, "Desistência", "ret-1"); err != nil {
		t.Fatal(err)
	}
	// Idempotent replay succeeds without double-adjusting.
	if err := fx.store.RecordReturn(ctx, fx.clinicA, fx.actorA, saleID, 50000, apr, "Desistência", "ret-1"); err != nil {
		t.Fatal(err)
	}
	// Exceeding remaining net (10000) returns ADJUSTMENT_EXCEEDS_LIMIT.
	err = fx.store.RecordReturn(ctx, fx.clinicA, fx.actorA, saleID, 10001, apr, "Excesso", "ret-2")
	var fe *fault.Error
	if !errors.As(err, &fe) || fe.Code != fault.CodeAdjustmentExceedsLimit {
		t.Fatalf("expected ADJUSTMENT_EXCEEDS_LIMIT, got %v", err)
	}

	detAfter, err := fx.store.GetDetail(ctx, fx.clinicA, saleID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detAfter.Payments) != 1 || detAfter.Payments[0].AmountCents != 20000 {
		t.Fatalf("original payment must remain untouched: %+v", detAfter.Payments)
	}
	var retSum, refSum int64
	for _, adj := range detAfter.Adjustments {
		if adj.Kind == "return" {
			retSum += adj.AmountCents
		} else if adj.Kind == "refund" {
			refSum += adj.AmountCents
		}
	}
	if retSum != 50000 || refSum != 10000 {
		t.Fatalf("expected return=50000 refund=10000, got return=%d refund=%d", retSum, refSum)
	}

	aprInd, err := fx.store.Indicators(ctx, fx.clinicA, fx.tz, "2026-04", apr.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if aprInd.ReceivableCents != 0 || aprInd.ReceivedCents != -10000 {
		t.Fatalf("expected april receivable=0 received=-10000 (refund), got %+v", aprInd)
	}
	marAfter, err := fx.store.Indicators(ctx, fx.clinicA, fx.tz, "2026-03", apr.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if marAfter.BilledCents != 10000 || marAfter.ReceivedCents != 20000 {
		t.Fatalf("expected march revised billed=10000 received=20000, got %+v", marAfter)
	}
}

func TestConcurrentPackageConsume(t *testing.T) {
	fx := openBillingFixture(t, "studio_billing_pkg_race")
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)

	onePkg, err := fx.catStore.CreateItem(ctx, fx.clinicA, fx.actorA, catalog.ItemInput{
		Kind: catalog.KindPackage, Name: "Pacote 1 Sessão", PriceCents: 10000, SessionCount: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	saleID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: onePkg, Quantity: 1}},
		Installments: 1, FirstDueOn: "2026-12-19", ConfirmedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	det, _ := fx.store.GetDetail(ctx, fx.clinicA, saleID)
	entID := det.Entitlements[0].ID

	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, key := range []string{"use-a", "use-b"} {
		wg.Add(1)
		go func(k string) {
			defer wg.Done()
			<-start
			errs <- fx.store.ConsumePackageSession(ctx, fx.clinicA, fx.actorA, entID, 0, now, k)
		}(key)
	}
	close(start)
	wg.Wait()
	close(errs)
	var okCount, emptyCount int
	for err := range errs {
		if err == nil {
			okCount++
			continue
		}
		var fe *fault.Error
		if errors.As(err, &fe) && fe.Code == fault.CodeInsufficientCredits {
			emptyCount++
			continue
		}
		t.Fatalf("unexpected package consume error: %v", err)
	}
	if okCount != 1 || emptyCount != 1 {
		t.Fatalf("expected 1 success and 1 INSUFFICIENT_CREDITS, got ok=%d empty=%d", okCount, emptyCount)
	}
	pkgs, _ := fx.store.ListClientPackages(ctx, fx.clinicA, fx.clientA)
	if len(pkgs) != 1 || pkgs[0].RemainingSessions != 0 {
		t.Fatalf("expected 0 remaining sessions, got %+v", pkgs)
	}
}

func TestBillingCursorPaginationAndIsolation(t *testing.T) {
	fx := openBillingFixture(t, "studio_billing_page")
	ctx := context.Background()
	tied := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	codec := pagination.NewCodec([]byte("01234567890123456789012345678901"), time.Now)

	for range 30 {
		if _, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
			ClientID: fx.clientA, ProfessionalID: fx.profA,
			Items:        []SaleItemInput{{CatalogItemID: fx.svcA, Quantity: 1}},
			Installments: 1, FirstDueOn: "2026-12-20", ConfirmedAt: tied,
		}); err != nil {
			t.Fatal(err)
		}
	}
	p1, err := fx.store.ListPage(ctx, codec, fx.clinicA, "finance", Filter{Limit: 25})
	if err != nil || len(p1.Items) != 25 || !p1.HasNext || p1.HasPrev {
		t.Fatalf("unexpected page 1: len=%d next=%v prev=%v err=%v", len(p1.Items), p1.HasNext, p1.HasPrev, err)
	}
	p2, err := fx.store.ListPage(ctx, codec, fx.clinicA, "finance", Filter{Limit: 25, Dir: "after", Cursor: p1.NextCursor})
	if err != nil || len(p2.Items) != 5 || p2.HasNext || !p2.HasPrev {
		t.Fatalf("unexpected page 2: len=%d next=%v prev=%v err=%v", len(p2.Items), p2.HasNext, p2.HasPrev, err)
	}
	other, err := fx.store.ListPage(ctx, codec, fx.clinicB, "finance", Filter{Limit: 25})
	if err != nil || len(other.Items) != 0 {
		t.Fatalf("clinic B leaked sales: %+v err=%v", other, err)
	}
}

func TestIdempotencyConflictAndConcurrentReplay(t *testing.T) {
	fx := openBillingFixture(t, "studio_billing_idem")
	ctx := context.Background()
	now := time.Date(2026, 12, 19, 15, 0, 0, 0, time.UTC)

	// 1. Concurrent sale creation with identical key produces exactly 1 sale.
	in := CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: fx.svcA, Quantity: 1}},
		Installments: 2, FirstDueOn: "2026-12-20", ConfirmedAt: now,
		IdempotencyKey: "sale-concurrent-key",
	}
	start := make(chan struct{})
	type result struct {
		id  int64
		err error
	}
	results := make(chan result, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			id, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, in)
			results <- result{id: id, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	var saleID int64
	for r := range results {
		if r.err != nil {
			t.Fatalf("concurrent idempotent sale failed: %v", r.err)
		}
		if saleID == 0 {
			saleID = r.id
		} else if saleID != r.id {
			t.Fatalf("concurrent idempotent sale created distinct IDs: %d vs %d", saleID, r.id)
		}
	}

	// 2. Reusing same key with different payload returns IDEMPOTENCY_CONFLICT (409).
	conflictSale := in
	conflictSale.DiscountCents = 100
	_, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, conflictSale)
	var fe *fault.Error
	if !errors.As(err, &fe) || fe.Code != fault.CodeIdempotencyConflict || fe.Status != 409 {
		t.Fatalf("expected sale IDEMPOTENCY_CONFLICT (409), got %v", err)
	}

	det, err := fx.store.GetDetail(ctx, fx.clinicA, saleID)
	if err != nil {
		t.Fatal(err)
	}
	instID := det.Installments[0].ID

	// 3. Payment replay succeeds; different amount with same key returns IDEMPOTENCY_CONFLICT.
	payID1, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, instID, 1000, "pix", now, "pay-idem-1")
	if err != nil {
		t.Fatal(err)
	}
	payID2, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, instID, 1000, "pix", now.Add(time.Minute), "pay-idem-1")
	if err != nil || payID2 != payID1 {
		t.Fatalf("expected payment replay id=%d, got id=%d err=%v", payID1, payID2, err)
	}
	_, err = fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, instID, 2000, "pix", now, "pay-idem-1")
	if !errors.As(err, &fe) || fe.Code != fault.CodeIdempotencyConflict {
		t.Fatalf("expected payment IDEMPOTENCY_CONFLICT, got %v", err)
	}

	// 4. Return replay succeeds; different amount with same key returns IDEMPOTENCY_CONFLICT.
	if err := fx.store.RecordReturn(ctx, fx.clinicA, fx.actorA, saleID, 1000, now, "Ajuste", "ret-idem-1"); err != nil {
		t.Fatal(err)
	}
	if err := fx.store.RecordReturn(ctx, fx.clinicA, fx.actorA, saleID, 1000, now.Add(time.Minute), "Ajuste", "ret-idem-1"); err != nil {
		t.Fatalf("expected return replay to succeed, got %v", err)
	}
	err = fx.store.RecordReturn(ctx, fx.clinicA, fx.actorA, saleID, 1500, now, "Ajuste", "ret-idem-1")
	if !errors.As(err, &fe) || fe.Code != fault.CodeIdempotencyConflict {
		t.Fatalf("expected return IDEMPOTENCY_CONFLICT, got %v", err)
	}

	// 5. Package consume replay succeeds; different entitlement with same key returns IDEMPOTENCY_CONFLICT.
	pkgID, err := fx.catStore.CreateItem(ctx, fx.clinicA, fx.actorA, catalog.ItemInput{
		Kind: catalog.KindPackage, Name: "Pacote 2 Sessões", PriceCents: 20000, SessionCount: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	pkgSale, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: pkgID, Quantity: 1}},
		Installments: 1, FirstDueOn: "2026-12-20", ConfirmedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	pkgDet, err := fx.store.GetDetail(ctx, fx.clinicA, pkgSale)
	if err != nil {
		t.Fatal(err)
	}
	entID := pkgDet.Entitlements[0].ID
	if err := fx.store.ConsumePackageSession(ctx, fx.clinicA, fx.actorA, entID, 0, now, "pkg-idem-1"); err != nil {
		t.Fatal(err)
	}
	if err := fx.store.ConsumePackageSession(ctx, fx.clinicA, fx.actorA, entID, 0, now.Add(time.Minute), "pkg-idem-1"); err != nil {
		t.Fatalf("expected package consume replay to succeed, got %v", err)
	}
	err = fx.store.ConsumePackageSession(ctx, fx.clinicA, fx.actorA, entID, 999, now, "pkg-idem-1")
	if !errors.As(err, &fe) || fe.Code != fault.CodeIdempotencyConflict {
		t.Fatalf("expected package IDEMPOTENCY_CONFLICT, got %v", err)
	}
}

func TestConcurrentFullPaymentReplaySameKey(t *testing.T) {
	fx := openBillingFixture(t, "studio_billing_full_pay_race")
	ctx := context.Background()
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	saleID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: fx.svcA, Quantity: 1}},
		Installments: 1, FirstDueOn: "2026-12-20", ConfirmedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	det, err := fx.store.GetDetail(ctx, fx.clinicA, saleID)
	if err != nil {
		t.Fatal(err)
	}
	inst := det.Installments[0]
	const fullKey = "0123456789abcdef0123456789abcdef"

	// Repeat several rounds to expose the pre-lock check race reliably.
	start := make(chan struct{})
	type out struct {
		id  int64
		err error
	}
	res := make(chan out, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			pid, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, inst.ID, inst.AmountCents, "pix", now, fullKey)
			res <- out{id: pid, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(res)

	var firstID int64
	for r := range res {
		if r.err != nil {
			t.Fatalf("concurrent full-payment replay with identical key failed: %v", r.err)
		}
		if firstID == 0 {
			firstID = r.id
		} else if firstID != r.id {
			t.Fatalf("expected identical payment ID, got %d vs %d", firstID, r.id)
		}
	}

	var payCount int
	if err := fx.db.QueryRowContext(ctx, `SELECT count(*) FROM payments WHERE clinic_id=$1 AND installment_id=$2`, fx.clinicA, inst.ID).Scan(&payCount); err != nil || payCount != 1 {
		t.Fatalf("expected 1 payment row, got %d err=%v", payCount, err)
	}
	after, err := fx.store.GetDetail(ctx, fx.clinicA, saleID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Installments[0].PaidCents != inst.AmountCents || after.Installments[0].OpenCents() != 0 {
		t.Fatalf("unexpected installment balance: %+v", after.Installments[0])
	}

	// Same key concurrently with DIFFERENT payload on a second installment -> 409 IDEMPOTENCY_CONFLICT.
	sale2ID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: fx.svcA, Quantity: 1}},
		Installments: 2, FirstDueOn: "2026-12-20", ConfirmedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	det2, _ := fx.store.GetDetail(ctx, fx.clinicA, sale2ID)
	const conflictKey = "abcdef0123456789abcdef0123456789"
	start2 := make(chan struct{})
	res2 := make(chan error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start2
			instID := det2.Installments[idx].ID
			amt := det2.Installments[idx].AmountCents
			_, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, instID, amt, "pix", now, conflictKey)
			res2 <- err
		}(i)
	}
	close(start2)
	wg.Wait()
	close(res2)
	var okN, conflictN int
	for err := range res2 {
		if err == nil {
			okN++
			continue
		}
		var fe *fault.Error
		if errors.As(err, &fe) && fe.Code == fault.CodeIdempotencyConflict && fe.Status == 409 {
			conflictN++
			continue
		}
		t.Fatalf("expected 1 success + 1 IDEMPOTENCY_CONFLICT (409), got %v", err)
	}
	if okN != 1 || conflictN != 1 {
		t.Fatalf("expected ok=1 conflict=1, got ok=%d conflict=%d", okN, conflictN)
	}
}

func TestParsePercentBps(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want int
		ok   bool
	}{
		{"0", 0, true},
		{"10", 1000, true},
		{"10,5", 1050, true},
		{"12.25", 1225, true},
		{"100", 10000, true},
		{"100,00", 10000, true},
		{"-1", 0, false},
		{"100,01", 0, false},
		{"10,123", 0, false},
		{"abc", 0, false},
	} {
		got, err := ParsePercentBps(tc.raw)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("ParsePercentBps(%q) = (%d, %v), want (%d, ok=%v)", tc.raw, got, err, tc.want, tc.ok)
		}
	}
}

func TestSalePaidNowPercentDiscountAndPaymentStatus(t *testing.T) {
	fx := openBillingFixture(t, "studio_billing_paid_now")
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)

	serumID, err := fx.catStore.CreateItem(ctx, fx.clinicA, fx.actorA, catalog.ItemInput{
		Kind: catalog.KindProduct, Name: "Sérum Vitamina C", PriceCents: 18500,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Reject paid_now with installments > 1.
	if _, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:             []SaleItemInput{{CatalogItemID: serumID, Quantity: 1}},
		SettleImmediately: true, PaymentMethod: "credit_card", Installments: 3, ConfirmedAt: now,
	}); err == nil {
		t.Fatal("expected error for paid_now with installments > 1")
	}

	// Reject paid_now with missing/invalid payment method.
	if _, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:             []SaleItemInput{{CatalogItemID: serumID, Quantity: 1}},
		SettleImmediately: true, PaymentMethod: "crypto", Installments: 1, ConfirmedAt: now,
	}); err == nil {
		t.Fatal("expected error for invalid payment method")
	}

	// Paid now with debit_card + 15% discount (18500 * 1500 / 10000 = 2775 -> net 15725).
	paidID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:              []SaleItemInput{{CatalogItemID: serumID, Quantity: 1}},
		DiscountPercentBps: 1500, SettleImmediately: true, PaymentMethod: "debit_card",
		Installments: 1, ConfirmedAt: now, IdempotencyKey: "sale-paid-now-key",
	})
	if err != nil {
		t.Fatalf("expected paid_now debit_card sale to succeed, got %v", err)
	}
	det, err := fx.store.GetDetail(ctx, fx.clinicA, paidID)
	if err != nil {
		t.Fatal(err)
	}
	if det.DiscountCents != 2775 || det.NetCents != 15725 || len(det.Installments) != 1 || det.Installments[0].PaidCents != 15725 || det.Installments[0].OpenCents() != 0 {
		t.Fatalf("unexpected paid_now detail: %+v", det)
	}
	if len(det.Payments) != 1 || det.Payments[0].Method != "debit_card" || det.Payments[0].AmountCents != 15725 {
		t.Fatalf("unexpected paid_now payments: %+v", det.Payments)
	}

	// Idempotency replay with same payload returns same sale ID.
	replayID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:              []SaleItemInput{{CatalogItemID: serumID, Quantity: 1}},
		DiscountPercentBps: 1500, SettleImmediately: true, PaymentMethod: "debit_card",
		Installments: 1, ConfirmedAt: now, IdempotencyKey: "sale-paid-now-key",
	})
	if err != nil || replayID != paidID {
		t.Fatalf("expected idempotent replay %d, got %d err=%v", paidID, replayID, err)
	}
	// Idempotency conflict when changing payment method.
	_, err = fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:              []SaleItemInput{{CatalogItemID: serumID, Quantity: 1}},
		DiscountPercentBps: 1500, SettleImmediately: true, PaymentMethod: "pix",
		Installments: 1, ConfirmedAt: now, IdempotencyKey: "sale-paid-now-key",
	})
	var fe *fault.Error
	if !errors.As(err, &fe) || fe.Code != fault.CodeIdempotencyConflict {
		t.Fatalf("expected IDEMPOTENCY_CONFLICT on method mismatch, got %v", err)
	}

	// Open fiado sale (future due), partial fiado sale, and overdue fiado sale.
	openID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: serumID, Quantity: 1}},
		Installments: 2, FirstDueOn: "2027-01-10", ConfirmedAt: now.Add(-3 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	partialID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: serumID, Quantity: 1}},
		Installments: 2, FirstDueOn: "2027-01-10", ConfirmedAt: now.Add(-2 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	pDet, _ := fx.store.GetDetail(ctx, fx.clinicA, partialID)
	if _, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, pDet.Installments[0].ID, pDet.Installments[0].AmountCents, "credit_card", now, "part-cc-1"); err != nil {
		t.Fatal(err)
	}
	overdueID, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA,
		Items:        []SaleItemInput{{CatalogItemID: serumID, Quantity: 1}},
		Installments: 1, FirstDueOn: "2026-12-01", ConfirmedAt: now.Add(-1 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}

	fx.store.now = func() time.Time { return now }
	codec := pagination.NewCodec([]byte("01234567890123456789012345678901"), func() time.Time { return now })
	page, err := fx.store.ListPage(ctx, codec, fx.clinicA, "finance", Filter{Limit: 25})
	if err != nil {
		t.Fatal(err)
	}
	gotStatus := map[int64]string{}
	gotMethod := map[int64]string{}
	for _, it := range page.Items {
		gotStatus[it.ID] = it.PaymentStatus
		gotMethod[it.ID] = it.PaymentMethod
	}
	if gotStatus[paidID] != "paid" || gotMethod[paidID] != "debit_card" {
		t.Fatalf("paid sale status/method wrong: %q/%q", gotStatus[paidID], gotMethod[paidID])
	}
	if gotStatus[openID] != "open" {
		t.Fatalf("open sale status wrong: %q", gotStatus[openID])
	}
	if gotStatus[partialID] != "partial" || gotMethod[partialID] != "credit_card" {
		t.Fatalf("partial sale status/method wrong: %q/%q", gotStatus[partialID], gotMethod[partialID])
	}
	if gotStatus[overdueID] != "overdue" {
		t.Fatalf("overdue sale status wrong: %q", gotStatus[overdueID])
	}
}
