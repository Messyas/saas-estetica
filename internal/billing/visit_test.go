package billing

import (
	"errors"
	"testing"
	"time"

	"estetica/internal/platform/fault"
)

func TestPackageVisitGuard(t *testing.T) {
	fx := openBillingFixture(t, "visit_guard")
	ctx := t.Context()
	now := time.Now().UTC()
	var other int64
	if err := fx.db.QueryRow("INSERT INTO clients(clinic_id,name) VALUES($1,'Other') RETURNING id", fx.clinicA).Scan(&other); err != nil {
		t.Fatal(err)
	}
	visit := func(client int64, status string) int64 {
		var id int64
		if err := fx.db.QueryRow(`INSERT INTO appointments(clinic_id,client_id,professional_id,service_id,start_at,end_at,status)
 VALUES($1,$2,$3,$4,now()-interval '1 hour',now(),$5) RETURNING id`, fx.clinicA, client, fx.profA, fx.svcA, status).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	in := CreateSaleInput{ClientID: fx.clientA, ProfessionalID: fx.profA, Items: []SaleItemInput{{CatalogItemID: fx.pkgA, Quantity: 1}}, Installments: 1, FirstDueOn: now.Format(time.DateOnly), ConfirmedAt: now}
	sale, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, in)
	if err != nil {
		t.Fatal(err)
	}
	detail, err := fx.store.GetDetail(ctx, fx.clinicA, sale)
	if err != nil {
		t.Fatal(err)
	}
	consume := func(appt int64, key string) error {
		return fx.store.ConsumePackageSession(ctx, fx.clinicA, fx.actorA, detail.Entitlements[0].ID, appt, now, key)
	}
	for key, appt := range map[string]int64{"other": visit(other, "completed"), "cancelled": visit(fx.clientA, "cancelled"), "absent": visit(fx.clientA, "no_show")} {
		if consume(appt, key) == nil {
			t.Errorf("invalid visit accepted: %s", key)
		}
		in.AppointmentID = appt
		if _, err = fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, in); err == nil {
			t.Errorf("invalid sale link: %s", key)
		}
	}
	appt := visit(fx.clientA, "completed")
	results := make(chan error, 2)
	for _, key := range []string{"one", "two"} {
		go func() { results <- consume(appt, key) }()
	}
	success := 0
	for range 2 {
		err := <-results
		if err == nil {
			success++
			continue
		}
		var fe *fault.Error
		if !errors.As(err, &fe) || fe.Status != 409 {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("successful debits %d", success)
	}
	var replay string
	if err := fx.db.QueryRow("SELECT idempotency_key FROM package_uses WHERE appointment_id=$1", appt).Scan(&replay); err != nil {
		t.Fatal(err)
	}
	if err := consume(appt, replay); err != nil {
		t.Fatal(err)
	}
	detail, err = fx.store.GetDetail(ctx, fx.clinicA, sale)
	if err != nil || detail.Entitlements[0].RemainingSessions != 4 {
		t.Fatal("balance drift", err)
	}
}

func TestOverviewLocalMonthAndReturn(t *testing.T) {
	fx := openBillingFixture(t, "overview_history")
	ctx := t.Context()
	zone, err := time.LoadLocation("America/Manaus")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 4, 1, 3, 59, 0, 0, time.UTC).In(zone)
	if _, err := fx.db.Exec(`INSERT INTO sales(clinic_id,client_id,professional_id,status,gross_cents,discount_cents,net_cents,confirmed_at)
 SELECT $1,$2,$3,'confirmed',50,0,50,$4::timestamptz - i*interval '1 day' FROM generate_series(40,5039) i`, fx.clinicA, fx.clientA, fx.profA, now); err != nil {
		t.Fatal(err)
	}
	id, err := fx.store.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, CreateSaleInput{ClientID: fx.clientA, ProfessionalID: fx.profA, Items: []SaleItemInput{{CatalogItemID: fx.svcA, Quantity: 1}}, Installments: 1, FirstDueOn: "2026-03-30", ConfirmedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := fx.store.Overview(ctx, fx.clinicA, fx.clientA, now)
	if err != nil || snap.Month != "03/2026" || snap.Overdue != 5000 || snap.OverdueSale != id || snap.NextSale != 0 || snap.Purchased != 5000 {
		t.Fatalf("unexpected overdue %+v %v", snap, err)
	}
	sale, err := fx.store.GetDetail(ctx, fx.clinicA, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fx.store.RecordPayment(ctx, fx.clinicA, fx.actorA, sale.Installments[0].ID, 5000, "pix", now, "paid"); err != nil {
		t.Fatal(err)
	}
	if err := fx.store.RecordReturn(ctx, fx.clinicA, fx.actorA, id, 3000, now, "Correction", "returned"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	for i := 0; i < 20; i++ {
		snap, err = fx.store.Overview(ctx, fx.clinicA, fx.clientA, now)
		if err != nil || snap.Purchased != 2000 || snap.Open != 0 || snap.OverdueSale != 0 {
			t.Fatalf("unexpected adjusted total %+v %v", snap, err)
		}
	}
	t.Logf("5001 sales, 20 snapshots, mean %s", time.Since(start)/20)
	for _, clinic := range []int64{fx.clinicA, fx.clinicB} {
		at := now
		if clinic == fx.clinicA {
			at = now.Add(time.Minute)
		}
		snap, err = fx.store.Overview(ctx, clinic, fx.clientA, at)
		if err != nil || snap != (ClientOverview{Month: at.Format("01/2006")}) {
			t.Fatalf("unexpected carryover %+v %v", snap, err)
		}
	}
}
