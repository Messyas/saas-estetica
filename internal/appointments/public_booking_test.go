package appointments_test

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
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
)

func openPubBookFixture(t *testing.T, schema string) (*sql.DB, identity.Store, appointments.Store, int64, int64, int64, int64, time.Time) {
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
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	idStore := identity.NewStore(db)
	if err := idStore.Create(ctx, "Estúdio Público", "pub@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	ownerID, _ := idStore.AccountByEmail(ctx, "pub@example.test")
	cl, _ := idStore.ListAccountClinics(ctx, ownerID)
	clinicID := cl[0].ClinicID
	profID, _ := catalog.NewStore(db).CreateProfessional(ctx, clinicID, ownerID, "Dra. Paula", 0)
	svcID, _ := catalog.NewStore(db).CreateItem(ctx, clinicID, ownerID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Limpeza", PriceCents: 18000, DurationMinutes: 60,
	})
	now := time.Date(2026, 6, 1, 13, 0, 0, 0, time.UTC) // Monday 09:00 America/Manaus
	apStore := appointments.NewStore(db, func() time.Time { return now })
	return db, idStore, apStore, clinicID, ownerID, profID, svcID, now
}

func TestPublicBookingSlotsConcurrencyAndClientReuse(t *testing.T) {
	db, _, apStore, clinicID, ownerID, profID, svcID, _ := openPubBookFixture(t, "appt_bl11_pub_book")
	ctx := context.Background()

	// Disabled / unknown slug returns 404.
	if _, err := apStore.GetPublicClinicBySlug(ctx, "estudio-pub"); err == nil {
		t.Fatal("expected 404 when slug not configured")
	}

	if _, err := apStore.UpsertBookingSettings(ctx, clinicID, ownerID, appointments.BookingSettings{
		Slug:           "Estudio-Pub",
		Enabled:        true,
		WorkStartMin:   540, // 09:00
		WorkEndMin:     660, // 11:00
		SlotStepMin:    60,
		WorkWeekdays:   []int{1, 2, 3, 4, 5}, // Mon-Fri
		RequireDeposit: true,
		DepositCents:   5000,
	}); err != nil {
		t.Fatalf("UpsertBookingSettings: %v", err)
	}

	// Sunday (2026-06-07) has zero slots.
	sunSlots, err := apStore.AvailableSlots(ctx, clinicID, profID, svcID, "2026-06-07")
	if err != nil || len(sunSlots) != 0 {
		t.Fatalf("expected 0 slots on Sunday, got %v err=%v", sunSlots, err)
	}
	// Tuesday (2026-06-02) 09:00-11:00 with 60m duration & 60m step => 09:00 and 10:00.
	tueSlots, err := apStore.AvailableSlots(ctx, clinicID, profID, svcID, "2026-06-02")
	if err != nil || len(tueSlots) != 2 || tueSlots[0].StartValue != "09:00" || tueSlots[1].StartValue != "10:00" {
		t.Fatalf("unexpected Tuesday slots: %+v err=%v", tueSlots, err)
	}

	// Two concurrent public bookings for the exact same slot -> 1 succeeds, 1 conflicts (or idempotent replay by same idem key).
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			phone := "+5592999990001"
			if idx == 1 {
				phone = "+5592999990002"
			}
			_, err := apStore.BookPublic(ctx, "estudio-pub", appointments.PublicBookInput{
				ServiceID: svcID, ProfessionalID: profID, Date: "2026-06-02", StartTime: "09:00",
				ClientName: "Cliente", ClientPhone: phone,
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			var fe *fault.Error
			if !errors.As(err, &fe) || fe.Code != fault.CodeScheduleConflict {
				t.Fatalf("unexpected concurrent error: %v", err)
			}
		}
	}

	// 09:00 is now busy -> only 10:00 remains.
	afterSlots, err := apStore.AvailableSlots(ctx, clinicID, profID, svcID, "2026-06-02")
	if err != nil || len(afterSlots) != 1 || afterSlots[0].StartValue != "10:00" {
		t.Fatalf("expected only 10:00 remaining, got %+v err=%v", afterSlots, err)
	}

	// Re-booking 10:00 with existing phone reuses client row without duplication.
	_, err = apStore.BookPublic(ctx, "estudio-pub", appointments.PublicBookInput{
		ServiceID: svcID, ProfessionalID: profID, Date: "2026-06-02", StartTime: "10:00",
		ClientName: "Cliente Repetida", ClientPhone: "+5592999990001",
	})
	if err != nil {
		t.Fatalf("second booking: %v", err)
	}
	var clientCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM clients WHERE clinic_id=$1 AND phone_e164='5592999990001'`, clinicID).Scan(&clientCount); err != nil || clientCount != 1 {
		t.Fatalf("expected reused client row (1), got %d err=%v", clientCount, err)
	}
}

func TestPostCareTasksAndDelayedOutboxOnCompleted(t *testing.T) {
	db, _, apStore, clinicID, ownerID, profID, svcID, now := openPubBookFixture(t, "appt_bl12_postcare")
	ctx := context.Background()

	clientID, err := clients.NewStore(db).Create(ctx, clinicID, ownerID, clients.Input{
		Name: "Ana", Phone: "+5592988887777", Email: "ana@example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := apStore.UpsertPostCareSettings(ctx, clinicID, ownerID, appointments.PostCareSettings{
		Enabled: true, PostCareDelayHours: 3, ReturnReminderDays: 20, PostCareMessage: "Evite sol por 48h!",
	}); err != nil {
		t.Fatal(err)
	}
	msgStore := messaging.NewStore(db, func() time.Time { return now })
	if err := msgStore.UpsertNotificationRule(ctx, clinicID, messaging.NotificationRule{
		TriggerKind: "post_procedure_care", LeadMinutes: 120, Enabled: true, DailyQuota: 50,
	}); err != nil {
		t.Fatal(err)
	}
	if err := msgStore.UpsertNotificationRule(ctx, clinicID, messaging.NotificationRule{
		TriggerKind: "return_reminder", LeadMinutes: 20 * 1440, Enabled: true, DailyQuota: 50,
	}); err != nil {
		t.Fatal(err)
	}

	apptID, err := apStore.Book(ctx, clinicID, ownerID, appointments.BookInput{
		ClientID: clientID, ProfessionalID: profID, ServiceID: svcID,
		StartAt: now.Add(time.Hour), EndAt: now.Add(2 * time.Hour), IdempotencyKey: "pc-001",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []string{appointments.StatusWaiting, appointments.StatusInProgress, appointments.StatusCompleted} {
		if err := apStore.Transition(ctx, clinicID, ownerID, apptID, st, ""); err != nil {
			t.Fatalf("transition %s: %v", st, err)
		}
	}

	tasks, err := apStore.ListPostCareTasksByAppointment(ctx, clinicID, apptID)
	if err != nil || len(tasks) != 2 {
		t.Fatalf("expected 2 post-care tasks, got %+v err=%v", tasks, err)
	}
	if tasks[0].Kind != appointments.PostCareKindCare || tasks[0].Message != "Evite sol por 48h!" {
		t.Fatalf("unexpected care task: %+v", tasks[0])
	}
	if tasks[1].Kind != appointments.PostCareKindReturn {
		t.Fatalf("unexpected return task: %+v", tasks[1])
	}

	// Verify clients.return_due_on was populated automatically.
	var returnDue sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT to_char(return_due_on,'YYYY-MM-DD') FROM clients WHERE clinic_id=$1 AND id=$2`, clinicID, clientID).Scan(&returnDue); err != nil || !returnDue.Valid {
		t.Fatalf("expected return_due_on updated, got %+v err=%v", returnDue, err)
	}

	// Verify delayed email_outbox jobs enqueued.
	var outboxCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_outbox WHERE clinic_id=$1 AND entity_id=$2 AND next_attempt_at > $3`, clinicID, apptID, now.Add(time.Hour)).Scan(&outboxCount); err != nil || outboxCount != 2 {
		t.Fatalf("expected 2 delayed outbox jobs, got %d err=%v", outboxCount, err)
	}

	// Mark task sent.
	updated, err := apStore.UpdatePostCareTaskStatus(ctx, clinicID, ownerID, tasks[0].ID, appointments.PostCareStatusSent)
	if err != nil || updated.Status != appointments.PostCareStatusSent {
		t.Fatalf("UpdatePostCareTaskStatus: %+v err=%v", updated, err)
	}
}

