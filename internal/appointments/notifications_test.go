package appointments_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/platform/database"
	_ "github.com/lib/pq"
)

func TestAppointmentNotificationHooksAndRollback(t *testing.T) {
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
	const schema = "studio_appt_notif_hooks"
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

	now := time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	idStore := identity.NewStore(db)
	if err := idStore.Create(ctx, "Clínica Notif", "notif@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	acc, _ := idStore.AccountByEmail(ctx, "notif@example.test")
	cl, _ := idStore.ListAccountClinics(ctx, acc)
	clinicID := cl[0].ClinicID

	cat := catalog.NewStore(db)
	profID, _ := cat.CreateProfessional(ctx, clinicID, acc, "Dra. Luz", 0)
	svcID, _ := cat.CreateItem(ctx, clinicID, acc, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Peeling", PriceCents: 18000, DurationMinutes: 60,
	})
	clStore := clients.NewStore(db)
	withEmailID, _ := clStore.Create(ctx, clinicID, acc, clients.Input{Name: "Ana", Email: "ana@example.test"})
	noEmailID, _ := clStore.Create(ctx, clinicID, acc, clients.Input{Name: "Bia"})

	ms := messaging.NewStore(db, clock)
	for _, kind := range []string{"appointment_confirm", "appointment_reminder", "appointment_change", "appointment_cancel"} {
		if err := ms.UpsertNotificationRule(ctx, clinicID, messaging.NotificationRule{
			TriggerKind: kind, LeadMinutes: 120, Enabled: true, DailyQuota: 50,
		}); err != nil {
			t.Fatal(err)
		}
	}

	apStore := appointments.NewStore(db, clock)
	start := now.Add(24 * time.Hour)
	apID, err := apStore.Book(ctx, clinicID, acc, appointments.BookInput{
		ClientID: withEmailID, ProfessionalID: profID, ServiceID: svcID,
		StartAt: start, EndAt: start.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Expect confirm + reminder queued.
	var queued int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_outbox WHERE clinic_id=$1 AND entity_id=$2 AND status='queued'`, clinicID, apID).Scan(&queued)
	if queued != 2 {
		t.Fatalf("expected 2 queued outbox rows after book, got %d", queued)
	}

	// Conflicting booking must roll back without leaving orphan outbox rows.
	if _, err := apStore.Book(ctx, clinicID, acc, appointments.BookInput{
		ClientID: withEmailID, ProfessionalID: profID, ServiceID: svcID,
		StartAt: start, EndAt: start.Add(time.Hour),
	}); err == nil {
		t.Fatal("expected conflict error")
	}
	var totalOutbox int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_outbox WHERE clinic_id=$1`, clinicID).Scan(&totalOutbox)
	if totalOutbox != 2 {
		t.Fatalf("conflict rollback left orphan outbox rows: got %d", totalOutbox)
	}

	// Reschedule cancels old queued rows and enqueues change + reminder for new appointment.
	newStart := now.Add(48 * time.Hour)
	newID, err := apStore.Reschedule(ctx, clinicID, acc, apID, profID, newStart, newStart.Add(time.Hour), "ajuste")
	if err != nil {
		t.Fatal(err)
	}
	var oldCancelled, newQueued int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_outbox WHERE clinic_id=$1 AND entity_id=$2 AND status='cancelled'`, clinicID, apID).Scan(&oldCancelled)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_outbox WHERE clinic_id=$1 AND entity_id=$2 AND status='queued'`, clinicID, newID).Scan(&newQueued)
	if oldCancelled != 2 || newQueued != 2 {
		t.Fatalf("reschedule outbox mismatch: oldCancelled=%d newQueued=%d", oldCancelled, newQueued)
	}

	// Cancel cancels new queued rows and enqueues appointment_cancel.
	if err := apStore.Transition(ctx, clinicID, acc, newID, appointments.StatusCancelled, "cliente desistiu"); err != nil {
		t.Fatal(err)
	}
	var cancelQueued, cancelIntent int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_outbox WHERE clinic_id=$1 AND entity_id=$2 AND status='cancelled'`, clinicID, newID).Scan(&cancelQueued)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_outbox WHERE clinic_id=$1 AND entity_id=$2 AND status='queued' AND idempotency_key LIKE '%:appointment_cancel'`, clinicID, newID).Scan(&cancelIntent)
	if cancelQueued != 2 || cancelIntent != 1 {
		t.Fatalf("cancel outbox mismatch: oldCancelled=%d cancelIntent=%d", cancelQueued, cancelIntent)
	}

	// Client without email books successfully, records failed outbox rows and opens missing_email alert.
	noEmailStart := now.Add(72 * time.Hour)
	noEmailApID, err := apStore.Book(ctx, clinicID, acc, appointments.BookInput{
		ClientID: noEmailID, ProfessionalID: profID, ServiceID: svcID,
		StartAt: noEmailStart, EndAt: noEmailStart.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("booking client without email should succeed: %v", err)
	}
	var failedCount, missingAlerts int
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM email_outbox WHERE clinic_id=$1 AND entity_id=$2 AND status='failed' AND last_error_code='missing_email'`, clinicID, noEmailApID).Scan(&failedCount)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM alerts WHERE clinic_id=$1 AND rule_key='missing_email' AND entity_id=$2`, clinicID, noEmailApID).Scan(&missingAlerts)
	if failedCount != 2 || missingAlerts != 2 {
		t.Fatalf("expected 2 failed rows and 2 missing_email alerts, got failed=%d alerts=%d", failedCount, missingAlerts)
	}
}
