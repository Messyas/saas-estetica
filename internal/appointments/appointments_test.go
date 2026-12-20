package appointments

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
	_ "github.com/lib/pq"
)

type apptFixture struct {
	db                    *sql.DB
	store                 Store
	clinicA, clinicB      int64
	actorA, actorB        int64
	profA1, profA2, profB int64
	svcA, prodA, svcB     int64
	clientA, clientB      int64
	now                   time.Time
}

func openApptFixture(t *testing.T, schema string) apptFixture {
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
	now := time.Date(2026, 12, 20, 14, 0, 0, 0, time.UTC)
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
	profA1, _ := catStore.CreateProfessional(ctx, clA[0].ClinicID, actorA, "Dra. Ana", 0)
	profA2, _ := catStore.CreateProfessional(ctx, clA[0].ClinicID, actorA, "Dra. Bia", 0)
	profB, _ := catStore.CreateProfessional(ctx, clB[0].ClinicID, actorB, "Dra. Ana", 0)
	svcA, _ := catStore.CreateItem(ctx, clA[0].ClinicID, actorA, catalog.ItemInput{Kind: catalog.KindService, Name: "Limpeza", PriceCents: 18000, DurationMinutes: 60})
	prodA, _ := catStore.CreateItem(ctx, clA[0].ClinicID, actorA, catalog.ItemInput{Kind: catalog.KindProduct, Name: "Sérum", PriceCents: 9000})
	svcB, _ := catStore.CreateItem(ctx, clB[0].ClinicID, actorB, catalog.ItemInput{Kind: catalog.KindService, Name: "Limpeza", PriceCents: 18000, DurationMinutes: 60})

	cStore := clients.NewStore(db)
	clientA, _ := cStore.Create(ctx, clA[0].ClinicID, actorA, clients.Input{Name: "Júlia"})
	clientB, _ := cStore.Create(ctx, clB[0].ClinicID, actorB, clients.Input{Name: "Maria"})

	return apptFixture{
		db: db, store: NewStore(db, func() time.Time { return now }),
		clinicA: clA[0].ClinicID, clinicB: clB[0].ClinicID,
		actorA: actorA, actorB: actorB,
		profA1: profA1, profA2: profA2, profB: profB,
		svcA: svcA, prodA: prodA, svcB: svcB,
		clientA: clientA, clientB: clientB,
		now: now,
	}
}

func TestCanTransition(t *testing.T) {
	allowed := [][2]string{
		{StatusScheduled, StatusConfirmed},
		{StatusScheduled, StatusWaiting},
		{StatusScheduled, StatusCancelled},
		{StatusScheduled, StatusNoShow},
		{StatusConfirmed, StatusWaiting},
		{StatusConfirmed, StatusCancelled},
		{StatusConfirmed, StatusNoShow},
		{StatusWaiting, StatusInProgress},
		{StatusWaiting, StatusCancelled},
		{StatusInProgress, StatusCompleted},
	}
	for _, pair := range allowed {
		if !CanTransition(pair[0], pair[1]) {
			t.Errorf("expected transition %s -> %s to be allowed", pair[0], pair[1])
		}
	}
	forbidden := [][2]string{
		{StatusScheduled, StatusCompleted},
		{StatusScheduled, StatusInProgress},
		{StatusCompleted, StatusCancelled},
		{StatusCancelled, StatusConfirmed},
		{StatusNoShow, StatusWaiting},
		{StatusRescheduled, StatusConfirmed},
		{StatusWaiting, StatusNoShow},
		{StatusInProgress, StatusCancelled},
	}
	for _, pair := range forbidden {
		if CanTransition(pair[0], pair[1]) {
			t.Errorf("expected transition %s -> %s to be forbidden", pair[0], pair[1])
		}
	}
}

func TestBookValidationCollisionsAndIdempotency(t *testing.T) {
	fx := openApptFixture(t, "studio_appt_book")
	ctx := context.Background()
	s1 := fx.now.Add(2 * time.Hour)
	e1 := s1.Add(time.Hour)

	// Invalid range end <= start.
	_, err := fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA1, ServiceID: fx.svcA, StartAt: e1, EndAt: s1,
	})
	var issue *fault.Error
	if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidSchedule {
		t.Fatalf("expected INVALID_SCHEDULE, got %v", err)
	}

	// Non-service item rejected.
	_, err = fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA1, ServiceID: fx.prodA, StartAt: s1, EndAt: e1,
	})
	if !errors.As(err, &issue) || issue.Code != fault.CodeInactiveReference {
		t.Fatalf("expected INACTIVE_REFERENCE for product, got %v", err)
	}

	// Book first appointment with idempotency key.
	id1, err := fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA1, ServiceID: fx.svcA, StartAt: s1, EndAt: e1, IdempotencyKey: "book-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Replay returns existing ID without duplicate.
	idReplay, err := fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA1, ServiceID: fx.svcA, StartAt: s1, EndAt: e1, IdempotencyKey: "book-1",
	})
	if err != nil || idReplay != id1 {
		t.Fatalf("expected idempotent replay %d, got %d err=%v", id1, idReplay, err)
	}

	// Overlapping slot for same professional rejected.
	_, err = fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA1, ServiceID: fx.svcA, StartAt: s1.Add(30 * time.Minute), EndAt: e1.Add(30 * time.Minute),
	})
	if !errors.As(err, &issue) || issue.Code != fault.CodeScheduleConflict {
		t.Fatalf("expected SCHEDULE_CONFLICT, got %v", err)
	}

	// Adjacent slot [e1, e1+1h) allowed.
	if _, err := fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA1, ServiceID: fx.svcA, StartAt: e1, EndAt: e1.Add(time.Hour),
	}); err != nil {
		t.Fatalf("adjacent slot must succeed: %v", err)
	}
	// Different professional same slot allowed.
	if _, err := fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA2, ServiceID: fx.svcA, StartAt: s1, EndAt: e1,
	}); err != nil {
		t.Fatalf("different professional same slot must succeed: %v", err)
	}
	// Different clinic same slot allowed.
	if _, err := fx.store.Book(ctx, fx.clinicB, fx.actorB, BookInput{
		ClientID: fx.clientB, ProfessionalID: fx.profB, ServiceID: fx.svcB, StartAt: s1, EndAt: e1,
	}); err != nil {
		t.Fatalf("different clinic same slot must succeed: %v", err)
	}

	// Dirty queue must contain clinic A bucket.
	var dirty int
	if err := fx.db.QueryRowContext(ctx, "SELECT count(*) FROM dashboard_dirty WHERE projection_kind='clinic_daily'").Scan(&dirty); err != nil || dirty == 0 {
		t.Fatalf("expected dashboard_dirty entries after booking, got %d err=%v", dirty, err)
	}
}

func TestConcurrentBooking(t *testing.T) {
	fx := openApptFixture(t, "studio_appt_concurrent")
	ctx := context.Background()
	s1 := fx.now.Add(3 * time.Hour)
	e1 := s1.Add(time.Hour)

	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
				ClientID: fx.clientA, ProfessionalID: fx.profA1, ServiceID: fx.svcA, StartAt: s1, EndAt: e1,
			})
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	var okCount, conflictCount int
	for err := range errs {
		if err == nil {
			okCount++
			continue
		}
		var fe *fault.Error
		if errors.As(err, &fe) && fe.Code == fault.CodeScheduleConflict {
			conflictCount++
			continue
		}
		t.Fatalf("unexpected concurrent booking error: %v", err)
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("expected 1 success and 1 SCHEDULE_CONFLICT, got ok=%d conflict=%d", okCount, conflictCount)
	}
}

func TestTransitionsAndReschedule(t *testing.T) {
	fx := openApptFixture(t, "studio_appt_transitions")
	ctx := context.Background()
	future := fx.now.Add(2 * time.Hour)

	id, err := fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA1, ServiceID: fx.svcA, StartAt: future, EndAt: future.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}

	// no_show before start_at rejected.
	err = fx.store.Transition(ctx, fx.clinicA, fx.actorA, id, StatusNoShow, "")
	var issue *fault.Error
	if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidTransition {
		t.Fatalf("expected INVALID_TRANSITION for early no_show, got %v", err)
	}

	// Cross-clinic transition rejected 404.
	err = fx.store.Transition(ctx, fx.clinicB, fx.actorB, id, StatusConfirmed, "")
	if !errors.As(err, &issue) || issue.Code != fault.CodeResourceNotFound {
		t.Fatalf("expected RESOURCE_NOT_FOUND for cross-clinic transition, got %v", err)
	}

	// Arrive (waiting) sets came_at; cancelling afterwards preserves came_at.
	if err := fx.store.Transition(ctx, fx.clinicA, fx.actorA, id, StatusWaiting, "Chegou"); err != nil {
		t.Fatal(err)
	}
	if err := fx.store.Transition(ctx, fx.clinicA, fx.actorA, id, StatusCancelled, "Desistiu"); err != nil {
		t.Fatal(err)
	}
	det, events, err := fx.store.GetDetail(ctx, fx.clinicA, id)
	if err != nil {
		t.Fatal(err)
	}
	if det.Status != StatusCancelled || det.CameAt == nil || len(events) != 3 {
		t.Fatalf("expected cancelled with preserved came_at and 3 events, got status=%s came_at=%v events=%d", det.Status, det.CameAt, len(events))
	}

	// Reschedule: create blocker and free target, test rollback on conflict then success.
	origID, _ := fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA1, ServiceID: fx.svcA, StartAt: future.Add(4 * time.Hour), EndAt: future.Add(5 * time.Hour),
	})
	blockerStart := future.Add(6 * time.Hour)
	_, _ = fx.store.Book(ctx, fx.clinicA, fx.actorA, BookInput{
		ClientID: fx.clientA, ProfessionalID: fx.profA1, ServiceID: fx.svcA, StartAt: blockerStart, EndAt: blockerStart.Add(time.Hour),
	})
	if _, err := fx.store.Reschedule(ctx, fx.clinicA, fx.actorA, origID, fx.profA1, blockerStart, blockerStart.Add(time.Hour), "Conflito"); !errors.As(err, &issue) || issue.Code != fault.CodeScheduleConflict {
		t.Fatalf("expected SCHEDULE_CONFLICT on reschedule, got %v", err)
	}
	origDet, _, _ := fx.store.GetDetail(ctx, fx.clinicA, origID)
	if origDet.Status != StatusScheduled {
		t.Fatalf("original appointment must remain scheduled after failed reschedule, got %s", origDet.Status)
	}

	// Reschedule overlapping only itself (+15 min) succeeds and links previous_id.
	newID, err := fx.store.Reschedule(ctx, fx.clinicA, fx.actorA, origID, fx.profA1, future.Add(4*time.Hour+15*time.Minute), future.Add(5*time.Hour+15*time.Minute), "Ajuste")
	if err != nil {
		t.Fatalf("reschedule overlapping only itself should succeed: %v", err)
	}
	origDet, _, _ = fx.store.GetDetail(ctx, fx.clinicA, origID)
	newDet, _, _ := fx.store.GetDetail(ctx, fx.clinicA, newID)
	if origDet.Status != StatusRescheduled || newDet.PreviousID != origID {
		t.Fatalf("reschedule linkage invalid: orig=%s prev=%d want=%d", origDet.Status, newDet.PreviousID, origID)
	}
}
