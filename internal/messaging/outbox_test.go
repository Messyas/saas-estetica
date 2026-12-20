package messaging_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/appointments"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/platform/database"
	_ "github.com/lib/pq"
)

type fakeSender struct {
	mu   sync.Mutex
	sent []messaging.OutgoingEmail
	err  error
}

func (f *fakeSender) Send(_ context.Context, msg messaging.OutgoingEmail) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.sent = append(f.sent, msg)
	return nil
}

func openOutboxDB(t *testing.T, schema string) (*sql.DB, int64, int64, time.Time) {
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
	idStore := identity.NewStore(db)
	_ = idStore.Create(ctx, "Clínica Outbox", "ob@example.test", "uma-frase-longa-unica")
	acc, _ := idStore.AccountByEmail(ctx, "ob@example.test")
	cl, _ := idStore.ListAccountClinics(ctx, acc)
	return db, cl[0].ClinicID, acc, time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
}

func TestOutboxRevalidationAmbiguousStaleAndConcurrency(t *testing.T) {
	db, clinicID, actorID, now := openOutboxDB(t, "studio_outbox_full")
	ctx := context.Background()
	clock := func() time.Time { return now }
	ms := messaging.NewStore(db, clock)
	al := alerts.NewStore(db, clock)

	// 1. Missing email opens alert immediately without sending.
	idMiss, err := ms.Enqueue(ctx, clinicID, al, messaging.EnqueueInput{
		IdempotencyKey: "miss-1", RecipientEmail: "", RecipientKind: "client",
		Subject: "Lembrete", Body: "Corpo", EntityType: "client", EntityID: 1,
	})
	if err != nil || idMiss == 0 {
		t.Fatalf("missing email enqueue failed: %v", err)
	}
	var missStatus string
	_ = db.QueryRowContext(ctx, `SELECT status FROM email_outbox WHERE id=$1`, idMiss).Scan(&missStatus)
	if missStatus != messaging.OutboxFailed {
		t.Fatalf("expected failed status for missing email, got %s", missStatus)
	}

	// 2. Rescheduled appointment invalidates stale reminder version before send!
	cat := catalog.NewStore(db)
	profID, _ := cat.CreateProfessional(ctx, clinicID, actorID, "Dra. Sol", 0)
	svcID, _ := cat.CreateItem(ctx, clinicID, actorID, catalog.ItemInput{Kind: catalog.KindService, Name: "Massagem", PriceCents: 12000, DurationMinutes: 60})
	clStore := clients.NewStore(db)
	clientID, _ := clStore.Create(ctx, clinicID, actorID, clients.Input{Name: "Ana", Email: "ana@example.test"})
	apStore := appointments.NewStore(db, clock)
	apID, err := apStore.Book(ctx, clinicID, actorID, appointments.BookInput{
		ClientID: clientID, ProfessionalID: profID, ServiceID: svcID,
		StartAt: now.Add(24 * time.Hour), EndAt: now.Add(25 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	remID, _ := ms.Enqueue(ctx, clinicID, al, messaging.EnqueueInput{
		IdempotencyKey: "rem-v1", RecipientEmail: "ana@example.test", RecipientKind: "client",
		Subject: "Lembrete", Body: "Seu horário", EntityType: "appointment", EntityID: apID, EntityVersion: 1,
	})
	// Reschedule increments original appointment version -> reminder must be cancelled without sending!
	if _, err := apStore.Reschedule(ctx, clinicID, actorID, apID, profID, now.Add(48*time.Hour), now.Add(49*time.Hour), "mudou"); err != nil {
		t.Fatal(err)
	}
	fs := &fakeSender{}
	_, _ = ms.ProcessBatch(ctx, fs, al, 10, time.Minute)
	if len(fs.sent) != 0 {
		t.Fatalf("stale reminder must NOT be sent after reschedule: %+v", fs.sent)
	}
	var remStatus string
	_ = db.QueryRowContext(ctx, `SELECT status FROM email_outbox WHERE id=$1`, remID).Scan(&remStatus)
	if remStatus != messaging.OutboxCancelled {
		t.Fatalf("expected cancelled reminder, got %s", remStatus)
	}

	// 3. Ambiguous error marks job 'unknown' and NEVER retries blindly.
	ambID, _ := ms.Enqueue(ctx, clinicID, al, messaging.EnqueueInput{
		IdempotencyKey: "amb-1", RecipientEmail: "ana@example.test", RecipientKind: "client",
		Subject: "Teste", Body: "Oi", EntityType: "client", EntityID: clientID,
	})
	ambSender := &fakeSender{err: &messaging.SendError{Kind: messaging.SendErrAmbiguous, Code: "eof_after_accept"}}
	_, _ = ms.ProcessBatch(ctx, ambSender, al, 10, time.Minute)
	var ambStatus string
	_ = db.QueryRowContext(ctx, `SELECT status FROM email_outbox WHERE id=$1`, ambID).Scan(&ambStatus)
	if ambStatus != messaging.OutboxUnknown {
		t.Fatalf("expected unknown status on ambiguous error, got %s", ambStatus)
	}
	// Second tick must NOT pick up 'unknown'.
	fs2 := &fakeSender{}
	_, _ = ms.ProcessBatch(ctx, fs2, al, 10, time.Minute)
	if len(fs2.sent) != 0 {
		t.Fatal("unknown job must never be retried automatically")
	}

	// 4. Stale >24h cutoff cancels without blasting retroactively.
	staleID, _ := ms.Enqueue(ctx, clinicID, al, messaging.EnqueueInput{
		IdempotencyKey: "stale-1", RecipientEmail: "ana@example.test", RecipientKind: "client",
		Subject: "Antigo", Body: "Oi", EntityType: "client", EntityID: clientID,
	})
	_, _ = db.ExecContext(ctx, `UPDATE email_outbox SET created_at=$2 WHERE id=$1`, staleID, now.Add(-48*time.Hour))
	_, _ = ms.ProcessBatch(ctx, fs2, al, 10, time.Minute)
	var staleStatus string
	_ = db.QueryRowContext(ctx, `SELECT status FROM email_outbox WHERE id=$1`, staleID).Scan(&staleStatus)
	if staleStatus != messaging.OutboxCancelled || len(fs2.sent) != 0 {
		t.Fatalf("stale job must be cancelled without sending: status=%s sent=%d", staleStatus, len(fs2.sent))
	}

	// 5. Concurrent claim race: 4 workers competing for 1 queued job -> sent exactly once!
	_, _ = ms.Enqueue(ctx, clinicID, al, messaging.EnqueueInput{
		IdempotencyKey: "race-1", RecipientEmail: "ana@example.test", RecipientKind: "client",
		Subject: "Unico", Body: "Oi", EntityType: "client", EntityID: clientID,
	})
	var sendCount atomic.Int32
	raceSender := &countingSender{count: &sendCount}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, _ = ms.ProcessBatch(ctx, raceSender, al, 10, time.Minute)
		}()
	}
	close(start)
	wg.Wait()
	if got := sendCount.Load(); got != 1 {
		t.Fatalf("expected exactly 1 concurrent send, got %d", got)
	}
}

type countingSender struct{ count *atomic.Int32 }

func (c *countingSender) Send(_ context.Context, _ messaging.OutgoingEmail) error {
	c.count.Add(1)
	return nil
}
