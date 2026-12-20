package clients_test

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"testing"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
	_ "github.com/lib/pq"
)

type trackingFixture struct {
	db                *sql.DB
	clients           clients.Store
	catalog           catalog.Store
	appts             appointments.Store
	billing           billing.Store
	pager             pagination.Codec
	clinicA, clinicB  int64
	actorA, actorB    int64
	profA, svcA, pkgA int64
	tz                string
}

func openTrackingFixture(t *testing.T, schema string) trackingFixture {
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
	const pass = "uma-frase-longa-unica"
	if err := idStore.Create(ctx, "Clínica Igual", "ta@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := idStore.Create(ctx, "Clínica Igual", "tb@example.test", pass); err != nil {
		t.Fatal(err)
	}
	accA, _ := idStore.AccountByEmail(ctx, "ta@example.test")
	accB, _ := idStore.AccountByEmail(ctx, "tb@example.test")
	clA, _ := idStore.ListAccountClinics(ctx, accA)
	clB, _ := idStore.ListAccountClinics(ctx, accB)
	const tz = "America/Manaus"
	if _, err := db.ExecContext(ctx, `UPDATE clinics SET timezone=$2 WHERE id IN ($1,$3)`, clA[0].ClinicID, tz, clB[0].ClinicID); err != nil {
		t.Fatal(err)
	}
	catStore := catalog.NewStore(db)
	profA, err := catStore.CreateProfessional(ctx, clA[0].ClinicID, accA, "Dra. Ana", 0)
	if err != nil {
		t.Fatal(err)
	}
	svcA, err := catStore.CreateItem(ctx, clA[0].ClinicID, accA, catalog.ItemInput{Kind: catalog.KindService, Name: "Limpeza", PriceCents: 15000, DurationMinutes: 60})
	if err != nil {
		t.Fatal(err)
	}
	pkgA, err := catStore.CreateItem(ctx, clA[0].ClinicID, accA, catalog.ItemInput{Kind: catalog.KindPackage, Name: "Pacote", PriceCents: 60000, SessionCount: 3})
	if err != nil {
		t.Fatal(err)
	}
	fixedNow := func() time.Time { return time.Date(2026, 4, 20, 15, 0, 0, 0, time.UTC) }
	return trackingFixture{
		db:      db,
		clients: clients.NewStore(db),
		catalog: catStore,
		appts:   appointments.NewStore(db, fixedNow),
		billing: billing.NewStore(db, fixedNow),
		pager:   pagination.NewCodec([]byte("0123456789abcdef0123456789abcdef"), fixedNow),
		clinicA: clA[0].ClinicID,
		clinicB: clB[0].ClinicID,
		actorA:  accA,
		actorB:  accB,
		profA:   profA,
		svcA:    svcA,
		pkgA:    pkgA,
		tz:      tz,
	}
}

func rowNames(page clients.TrackingPage) map[string]clients.TrackingRow {
	out := make(map[string]clients.TrackingRow, len(page.Items))
	for _, r := range page.Items {
		out[r.Name] = r
	}
	return out
}

func TestTrackMonthMatrixAndCrossFilters(t *testing.T) {
	fx := openTrackingFixture(t, "studio_clients_track")
	ctx := context.Background()
	loc, _ := time.LoadLocation(fx.tz)

	now := time.Date(2026, 4, 20, 15, 0, 0, 0, time.UTC) // 11:00 local in April
	mar10 := time.Date(2026, 3, 10, 14, 0, 0, 0, time.UTC)
	apr05 := time.Date(2026, 4, 5, 14, 0, 0, 0, time.UTC)
	apr10 := time.Date(2026, 4, 10, 14, 0, 0, 0, time.UTC)
	apr12 := time.Date(2026, 4, 12, 14, 0, 0, 0, time.UTC)
	apr25 := time.Date(2026, 4, 25, 14, 0, 0, 0, time.UTC)

	makeClient := func(clinicID, actorID int64, name string) int64 {
		t.Helper()
		id, err := fx.clients.Create(ctx, clinicID, actorID, clients.Input{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	cA := makeClient(fx.clinicA, fx.actorA, "A Came No Buy")
	cB := makeClient(fx.clinicA, fx.actorA, "B Bought No Come")
	cC := makeClient(fx.clinicA, fx.actorA, "C Future Only")
	cD := makeClient(fx.clinicA, fx.actorA, "D Paid Old Debt")
	cE := makeClient(fx.clinicA, fx.actorA, "E Came And Bought")
	cF := makeClient(fx.clinicA, fx.actorA, "F No Show")
	_ = makeClient(fx.clinicA, fx.actorA, "G Idle Active")
	_ = makeClient(fx.clinicB, fx.actorB, "B Clinic Secret")

	apptsNow := fx.appts
	// A: came in April, no buy.
	apA, err := apptsNow.Book(ctx, fx.clinicA, fx.actorA, appointments.BookInput{ClientID: cA, ProfessionalID: fx.profA, ServiceID: fx.svcA, StartAt: apr05, EndAt: apr05.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err := apptsNow.Transition(ctx, fx.clinicA, fx.actorA, apA, "waiting", ""); err != nil {
		t.Fatal(err)
	}
	// Force came_at inside April.
	if _, err := fx.db.ExecContext(ctx, `UPDATE appointments SET came_at=$2 WHERE clinic_id=$1 AND id=$3`, fx.clinicA, apr05, apA); err != nil {
		t.Fatal(err)
	}

	// B: bought in April, never came.
	if _, err := fx.billing.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, billing.CreateSaleInput{
		ClientID: cB, ProfessionalID: fx.profA, Items: []billing.SaleItemInput{{CatalogItemID: fx.svcA, Quantity: 1}},
		Installments: 1, FirstDueOn: "2026-04-15", ConfirmedAt: apr10,
	}); err != nil {
		t.Fatal(err)
	}

	// C: future appointment on Apr 25 only.
	if _, err := apptsNow.Book(ctx, fx.clinicA, fx.actorA, appointments.BookInput{ClientID: cC, ProfessionalID: fx.profA, ServiceID: fx.svcA, StartAt: apr25, EndAt: apr25.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	// D: bought R$ 600 in March, paid R$ 200 in March (overdue remaining R$ 400 on 2026-04-01? let's set due 2026-03-10 / 2026-04-10 / 2026-05-10) and paid R$ 200 in April -> NOT a buyer in April!
	saleD, err := fx.billing.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, billing.CreateSaleInput{
		ClientID: cD, ProfessionalID: fx.profA, Items: []billing.SaleItemInput{{CatalogItemID: fx.pkgA, Quantity: 1}},
		Installments: 3, FirstDueOn: "2026-03-10", ConfirmedAt: mar10,
	})
	if err != nil {
		t.Fatal(err)
	}
	detD, _ := fx.billing.GetDetail(ctx, fx.clinicA, saleD)
	if _, err := fx.billing.RecordPayment(ctx, fx.clinicA, fx.actorA, detD.Installments[0].ID, 20000, "pix", mar10, "d-mar"); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.billing.RecordPayment(ctx, fx.clinicA, fx.actorA, detD.Installments[1].ID, 20000, "pix", apr12, "d-apr"); err != nil {
		t.Fatal(err)
	}

	// E: came AND bought in April.
	apE, err := apptsNow.Book(ctx, fx.clinicA, fx.actorA, appointments.BookInput{ClientID: cE, ProfessionalID: fx.profA, ServiceID: fx.svcA, StartAt: apr12, EndAt: apr12.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err := apptsNow.Transition(ctx, fx.clinicA, fx.actorA, apE, "waiting", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.db.ExecContext(ctx, `UPDATE appointments SET came_at=$2 WHERE clinic_id=$1 AND id=$3`, fx.clinicA, apr12, apE); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.billing.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, billing.CreateSaleInput{
		ClientID: cE, ProfessionalID: fx.profA, Items: []billing.SaleItemInput{{CatalogItemID: fx.svcA, Quantity: 1}},
		Installments: 1, FirstDueOn: "2026-05-10", ConfirmedAt: apr12,
	}); err != nil {
		t.Fatal(err)
	}

	// F: no_show in April.
	apF, err := apptsNow.Book(ctx, fx.clinicA, fx.actorA, appointments.BookInput{ClientID: cF, ProfessionalID: fx.profA, ServiceID: fx.svcA, StartAt: apr05.Add(3 * time.Hour), EndAt: apr05.Add(4 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err := apptsNow.Transition(ctx, fx.clinicA, fx.actorA, apF, "no_show", ""); err != nil {
		t.Fatal(err)
	}

	// Midnight boundary client: came at 2026-04-01 00:00 America/Manaus = 2026-04-01 04:00Z -> April only, NOT March!
	cM := makeClient(fx.clinicA, fx.actorA, "M Midnight April")
	midLocal := time.Date(2026, 4, 1, 0, 0, 0, 0, loc)
	apM, err := apptsNow.Book(ctx, fx.clinicA, fx.actorA, appointments.BookInput{ClientID: cM, ProfessionalID: fx.profA, ServiceID: fx.svcA, StartAt: midLocal, EndAt: midLocal.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err := apptsNow.Transition(ctx, fx.clinicA, fx.actorA, apM, "waiting", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.db.ExecContext(ctx, `UPDATE appointments SET came_at=$2 WHERE clinic_id=$1 AND id=$3`, fx.clinicA, midLocal.UTC(), apM); err != nil {
		t.Fatal(err)
	}

	// Full April listing (finance allowed).
	aprPage, err := fx.clients.TrackMonth(ctx, fx.pager, fx.clinicA, fx.tz, "owner", now, true, clients.TrackingFilter{Month: "2026-04", Limit: 25, Sort: "name"})
	if err != nil {
		t.Fatal(err)
	}
	if aprPage.IsFuture || aprPage.Month != "2026-04" {
		t.Fatalf("unexpected april header: %+v", aprPage)
	}
	if len(aprPage.Items) != 8 {
		t.Fatalf("expected 8 clinic A active clients, got %d", len(aprPage.Items))
	}
	m := rowNames(aprPage)
	if _, leaked := m["B Clinic Secret"]; leaked {
		t.Fatal("clinic B client leaked into clinic A")
	}
	if !m["A Came No Buy"].CameInMonth || m["A Came No Buy"].BoughtInMonth {
		t.Fatalf("client A wrong: %+v", m["A Came No Buy"])
	}
	if m["B Bought No Come"].CameInMonth || !m["B Bought No Come"].BoughtInMonth || m["B Bought No Come"].PurchasedCents != 15000 || m["B Bought No Come"].OverdueCents != 15000 {
		t.Fatalf("client B wrong: %+v", m["B Bought No Come"])
	}
	if m["C Future Only"].CameInMonth || m["C Future Only"].BoughtInMonth || m["C Future Only"].NextAppointmentAt == nil {
		t.Fatalf("client C wrong: %+v", m["C Future Only"])
	}
	if m["D Paid Old Debt"].BoughtInMonth || m["D Paid Old Debt"].PurchasedCents != 0 || m["D Paid Old Debt"].OpenBalanceCents != 20000 || m["D Paid Old Debt"].UpcomingCents != 20000 {
		t.Fatalf("client D (paid old debt) wrong: %+v", m["D Paid Old Debt"])
	}
	if !m["E Came And Bought"].CameInMonth || !m["E Came And Bought"].BoughtInMonth || m["E Came And Bought"].PurchasedCents != 15000 {
		t.Fatalf("client E wrong: %+v", m["E Came And Bought"])
	}
	if !m["F No Show"].NoShowInMonth || m["F No Show"].CameInMonth {
		t.Fatalf("client F wrong: %+v", m["F No Show"])
	}
	if !m["M Midnight April"].CameInMonth {
		t.Fatalf("client M midnight boundary missing in April: %+v", m["M Midnight April"])
	}

	// March historical cutoff: M must NOT be present in March; D bought 60000 with open 40000.
	marPage, err := fx.clients.TrackMonth(ctx, fx.pager, fx.clinicA, fx.tz, "owner", now, true, clients.TrackingFilter{Month: "2026-03", Limit: 25, Sort: "name"})
	if err != nil {
		t.Fatal(err)
	}
	marMap := rowNames(marPage)
	if marMap["M Midnight April"].CameInMonth {
		t.Fatalf("client M midnight leaked into March: %+v", marMap["M Midnight April"])
	}
	if !marMap["D Paid Old Debt"].BoughtInMonth || marMap["D Paid Old Debt"].PurchasedCents != 60000 || marMap["D Paid Old Debt"].OpenBalanceCents != 40000 {
		t.Fatalf("client D march as-of wrong: %+v", marMap["D Paid Old Debt"])
	}

	// Cross-filters.
	for _, tc := range []struct {
		activity string
		want     []string
	}{
		{"came_without_buy", []string{"A Came No Buy", "M Midnight April"}},
		{"bought_without_come", []string{"B Bought No Come"}},
		{"no_show", []string{"F No Show"}},
		{"bought", []string{"B Bought No Come", "E Came And Bought"}},
	} {
		p, err := fx.clients.TrackMonth(ctx, fx.pager, fx.clinicA, fx.tz, "owner", now, true, clients.TrackingFilter{Month: "2026-04", Activity: tc.activity, Limit: 25, Sort: "name"})
		if err != nil {
			t.Fatalf("activity=%s err=%v", tc.activity, err)
		}
		if len(p.Items) != len(tc.want) {
			t.Fatalf("activity=%s got %d (%+v), want %v", tc.activity, len(p.Items), p.Items, tc.want)
		}
		for i, w := range tc.want {
			if p.Items[i].Name != w {
				t.Fatalf("activity=%s item[%d]=%q want %q", tc.activity, i, p.Items[i].Name, w)
			}
		}
	}

	// Overdue filter allowed for finance, rejected for operator.
	ovPage, err := fx.clients.TrackMonth(ctx, fx.pager, fx.clinicA, fx.tz, "finance", now, true, clients.TrackingFilter{Month: "2026-04", Overdue: "overdue", Limit: 25, Sort: "name"})
	if err != nil || len(ovPage.Items) != 1 || ovPage.Items[0].Name != "B Bought No Come" {
		t.Fatalf("overdue filter wrong: %+v err=%v", ovPage.Items, err)
	}
	_, err = fx.clients.TrackMonth(ctx, fx.pager, fx.clinicA, fx.tz, "operator", now, false, clients.TrackingFilter{Month: "2026-04", Overdue: "overdue", Limit: 25})
	var fe *fault.Error
	if !errors.As(err, &fe) || fe.Status != 403 {
		t.Fatalf("expected 403 for operator overdue filter, got %v", err)
	}

	// Non-finance zeroes monetary columns.
	opPage, err := fx.clients.TrackMonth(ctx, fx.pager, fx.clinicA, fx.tz, "operator", now, false, clients.TrackingFilter{Month: "2026-04", Limit: 25, Sort: "name"})
	if err != nil {
		t.Fatal(err)
	}
	opMap := rowNames(opPage)
	if opMap["B Bought No Come"].PurchasedCents != 0 || opMap["B Bought No Come"].OpenBalanceCents != 0 || opMap["B Bought No Come"].OverdueCents != 0 {
		t.Fatalf("operator must not receive monetary values: %+v", opMap["B Bought No Come"])
	}

	// Future month must NOT report realized data.
	futPage, err := fx.clients.TrackMonth(ctx, fx.pager, fx.clinicA, fx.tz, "owner", now, true, clients.TrackingFilter{Month: "2026-05", Limit: 25, Sort: "name"})
	if err != nil || !futPage.IsFuture {
		t.Fatalf("expected future month flag, got %+v err=%v", futPage, err)
	}
	for _, r := range futPage.Items {
		if r.CameInMonth || r.NoShowInMonth || r.BoughtInMonth || r.PurchasedCents != 0 || r.OpenBalanceCents != 0 {
			t.Fatalf("future month leaked realized metrics: %+v", r)
		}
	}

	// Cursor pagination stability (limit 25 vs limit 2 -> here test direct Store limit=3).
	p1, err := fx.clients.TrackMonth(ctx, fx.pager, fx.clinicA, fx.tz, "owner", now, true, clients.TrackingFilter{Month: "2026-04", Limit: 3, Sort: "name"})
	if err != nil || len(p1.Items) != 3 || !p1.HasNext || p1.HasPrev {
		t.Fatalf("page 1 wrong: %+v err=%v", p1, err)
	}
	p2, err := fx.clients.TrackMonth(ctx, fx.pager, fx.clinicA, fx.tz, "owner", now, true, clients.TrackingFilter{Month: "2026-04", Limit: 3, Sort: "name", Dir: "after", Cursor: p1.NextCursor})
	if err != nil || len(p2.Items) != 3 || !p2.HasNext || !p2.HasPrev {
		t.Fatalf("page 2 wrong: %+v err=%v", p2, err)
	}
	pBack, err := fx.clients.TrackMonth(ctx, fx.pager, fx.clinicA, fx.tz, "owner", now, true, clients.TrackingFilter{Month: "2026-04", Limit: 3, Sort: "name", Dir: "before", Cursor: p2.PrevCursor})
	if err != nil || len(pBack.Items) != 3 || pBack.Items[0].ID != p1.Items[0].ID {
		t.Fatalf("backward page mismatch: %+v vs %+v err=%v", pBack.Items, p1.Items, err)
	}
}
