package campaigns

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
)

func TestGenerateOccurrencesDay31AndLeapYear(t *testing.T) {
	occs, err := GenerateOccurrences("2026-01-31", "2026-06-30", "2026-06-30", RecurrenceMonthly, 31)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"2026-01-31", "2026-03-31", "2026-05-31"}
	if len(occs) != len(want) {
		t.Fatalf("got %+v want %v", occs, want)
	}
	for i, d := range want {
		if occs[i].Date != d {
			t.Fatalf("occ[%d]=%q want %q", i, occs[i].Date, d)
		}
	}

	yOccs, err := GenerateOccurrences("2024-02-29", "2028-12-31", "2028-12-31", RecurrenceYearly, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(yOccs) != 2 || yOccs[0].Date != "2024-02-29" || yOccs[1].Date != "2028-02-29" {
		t.Fatalf("leap yearly occurrences wrong: %+v", yOccs)
	}
}

type campaignFixture struct {
	db               *sql.DB
	store            Store
	msg              messaging.Store
	clients          clients.Store
	catalog          catalog.Store
	appts            appointments.Store
	billing          billing.Store
	clinicA, clinicB int64
	actorA, actorB   int64
	profA, svcA      int64
	tplA             int64
	now              time.Time
}

func openCampaignFixture(t *testing.T, schema string) campaignFixture {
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
	db.SetMaxOpenConns(6)
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 4, 15, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	idStore := identity.NewStore(db)
	_ = idStore.Create(ctx, "Clínica Igual", "ca@example.test", "uma-frase-longa-unica")
	_ = idStore.Create(ctx, "Clínica Igual", "cb@example.test", "uma-frase-longa-unica")
	accA, _ := idStore.AccountByEmail(ctx, "ca@example.test")
	accB, _ := idStore.AccountByEmail(ctx, "cb@example.test")
	clA, _ := idStore.ListAccountClinics(ctx, accA)
	clB, _ := idStore.ListAccountClinics(ctx, accB)
	cat := catalog.NewStore(db)
	profA, _ := cat.CreateProfessional(ctx, clA[0].ClinicID, accA, "Dra. Sol", 0)
	svcA, _ := cat.CreateItem(ctx, clA[0].ClinicID, accA, catalog.ItemInput{Kind: catalog.KindService, Name: "Facial", PriceCents: 20000, DurationMinutes: 60})
	ms := messaging.NewStore(db, clock)
	tplA, err := ms.CreateTemplate(ctx, clA[0].ClinicID, accA, messaging.TemplateInput{
		Title: "Recompra", Channel: "whatsapp", Purpose: "repurchase", Body: "Oi, {nome}!",
	})
	if err != nil {
		t.Fatal(err)
	}
	return campaignFixture{
		db: db, store: NewStore(db, clock), msg: ms,
		clients: clients.NewStore(db), catalog: cat,
		appts:   appointments.NewStore(db, clock),
		billing: billing.NewStore(db, clock),
		clinicA: clA[0].ClinicID, clinicB: clB[0].ClinicID,
		actorA: accA, actorB: accB, profA: profA, svcA: svcA, tplA: tplA, now: now,
	}
}

func TestCampaignLifecycleConcurrencyOptOutAndAttribution(t *testing.T) {
	fx := openCampaignFixture(t, "studio_campaigns_full")
	ctx := context.Background()

	c1, _ := fx.clients.Create(ctx, fx.clinicA, fx.actorA, clients.Input{Name: "Ana", Phone: "+5592999990001", MarketingConsent: true})
	c2, _ := fx.clients.Create(ctx, fx.clinicA, fx.actorA, clients.Input{Name: "Bia", Phone: "+5592999990002", MarketingConsent: true})
	_, _ = fx.clients.Create(ctx, fx.clinicA, fx.actorA, clients.Input{Name: "NoConsent", Phone: "+5592999990003", MarketingConsent: false})
	_, _ = fx.clients.Create(ctx, fx.clinicB, fx.actorB, clients.Input{Name: "ClinicB", Phone: "+5592999990004", MarketingConsent: true})

	campID, err := fx.store.Create(ctx, fx.clinicA, fx.actorA, CampaignInput{
		Name: "Recompra Abril", Objective: ObjectiveRepurchase,
		StartsOn: "2026-04-01", EndsOn: "2026-04-30", Recurrence: RecurrenceOnce,
		Channel: "whatsapp", TemplateID: fx.tplA,
	})
	if err != nil {
		t.Fatal(err)
	}
	dupID, err := fx.store.Duplicate(ctx, fx.clinicA, fx.actorA, campID)
	if err != nil {
		t.Fatal(err)
	}
	dup, _ := fx.store.Get(ctx, fx.clinicA, dupID)
	if dup.Status != StatusDraft {
		t.Fatalf("duplicate must be draft, got %s", dup.Status)
	}

	// Clinic B cannot read Clinic A campaign.
	if _, err := fx.store.Get(ctx, fx.clinicB, campID); err == nil {
		t.Fatal("clinic B must not read clinic A campaign")
	}

	// Activate campaign.
	if err := fx.store.Transition(ctx, fx.clinicA, fx.actorA, campID, StatusActive); err != nil {
		t.Fatal(err)
	}
	occs, _ := fx.store.ListOccurrences(ctx, fx.clinicA, campID)
	if len(occs) != 1 {
		t.Fatalf("expected 1 occurrence, got %d", len(occs))
	}

	// Concurrent materialization creates unique tasks only (c1 and c2).
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _ = fx.store.MaterializeTasks(ctx, fx.clinicA, "UTC", fx.now, campID, occs[0].ID)
		}()
	}
	close(start)
	wg.Wait()
	tasks, err := fx.store.ListTasks(ctx, fx.clinicA, campID)
	if err != nil || len(tasks) != 2 {
		t.Fatalf("expected 2 unique tasks, got %d err=%v", len(tasks), err)
	}

	// c2 opts out before contact -> reevaluation skips and returns 409 CLIENT_NOT_ELIGIBLE.
	_ = fx.clients.Update(ctx, fx.clinicA, fx.actorA, c2, clients.Input{Name: "Bia", Phone: "+5592999990002", MarketingConsent: true, MarketingOptOut: true})
	var taskC1, taskC2 int64
	for _, tk := range tasks {
		if tk.ClientID == c1 {
			taskC1 = tk.ID
		} else if tk.ClientID == c2 {
			taskC2 = tk.ID
		}
	}
	_, err = fx.store.ReevaluateTask(ctx, fx.clinicA, "UTC", fx.now, taskC2)
	var fe *fault.Error
	if !errors.As(err, &fe) || fe.Code != fault.CodeClientNotEligible {
		t.Fatalf("expected CLIENT_NOT_ELIGIBLE for opt-out, got %v", err)
	}

	// c1: WhatsApp open then mark-sent (idempotent).
	if err := fx.msg.RecordWhatsAppOpen(ctx, fx.clinicA, fx.actorA, taskC1, fx.tplA, 1); err != nil {
		t.Fatal(err)
	}
	if err := fx.msg.RecordWhatsAppOpen(ctx, fx.clinicA, fx.actorA, taskC1, fx.tplA, 1); err != nil {
		t.Fatal(err)
	}
	if err := fx.msg.RecordWhatsAppSent(ctx, fx.clinicA, fx.actorA, taskC1, fx.tplA, 1); err != nil {
		t.Fatal(err)
	}
	if err := fx.msg.RecordWhatsAppSent(ctx, fx.clinicA, fx.actorA, taskC1, fx.tplA, 1); err != nil {
		t.Fatal(err)
	}

	// Attribution: appointment with source_campaign_id -> sale inherits campaign automatically!
	apID, err := fx.appts.Book(ctx, fx.clinicA, fx.actorA, appointments.BookInput{
		ClientID: c1, ProfessionalID: fx.profA, ServiceID: fx.svcA, SourceCampaignID: campID,
		StartAt: fx.now, EndAt: fx.now.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = fx.appts.Transition(ctx, fx.clinicA, fx.actorA, apID, "waiting", "")
	if _, err := fx.billing.CreateAndConfirmSale(ctx, fx.clinicA, fx.actorA, billing.CreateSaleInput{
		ClientID: c1, ProfessionalID: fx.profA, AppointmentID: apID,
		Items:        []billing.SaleItemInput{{CatalogItemID: fx.svcA, Quantity: 1}},
		Installments: 1, FirstDueOn: "2026-04-20", ConfirmedAt: fx.now,
	}); err != nil {
		t.Fatal(err)
	}

	// Check CA-03 results with and without finance.
	resFin, err := fx.store.Results(ctx, fx.clinicA, campID, true)
	if err != nil {
		t.Fatal(err)
	}
	if resFin.WhatsAppOpens != 1 || resFin.DeclaredSends != 1 || resFin.AttributedAppointments != 1 || resFin.AttributedPresences != 1 || resFin.DistinctBuyers != 1 || resFin.AttributedRevenueCents != 20000 {
		t.Fatalf("campaign results mismatch: %+v", resFin)
	}
	resOp, err := fx.store.Results(ctx, fx.clinicA, campID, false)
	if err != nil || resOp.AttributedRevenueCents != 0 {
		t.Fatalf("non-finance must zero attributed revenue: %+v err=%v", resOp, err)
	}

	// Duplicate has zero tasks/results.
	dupRes, _ := fx.store.Results(ctx, fx.clinicA, dupID, true)
	if dupRes.AttributedRevenueCents != 0 || dupRes.WhatsAppOpens != 0 || dupRes.DeclaredSends != 0 {
		t.Fatalf("duplicate must not copy results: %+v", dupRes)
	}

	// Ending cancels pending/opened tasks.
	if err := fx.store.Transition(ctx, fx.clinicA, fx.actorA, campID, StatusPaused); err != nil {
		t.Fatal(err)
	}
	if err := fx.store.Transition(ctx, fx.clinicA, fx.actorA, campID, StatusEnded); err != nil {
		t.Fatal(err)
	}
	if err := fx.store.Transition(ctx, fx.clinicA, fx.actorA, campID, StatusActive); err == nil {
		t.Fatal("ended campaign must not transition back to active")
	}
}
