package care_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/care"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/platform/database"
	_ "github.com/lib/pq"
)

func openCareFeatureDB(t *testing.T, schema string) (*sql.DB, identity.Store) {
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
	return db, identity.NewStore(db)
}

func TestPresetsValid(t *testing.T) {
	presets := care.Presets()
	if len(presets) < 6 {
		t.Fatalf("expected at least 6 presets, got %d", len(presets))
	}
	for _, p := range presets {
		if p.Key == "" || p.Name == "" || len(p.Questions) == 0 || len(p.Questions) > 12 {
			t.Fatalf("invalid preset: %+v", p)
		}
		if _, ok := care.PresetByKey(p.Key); !ok {
			t.Fatalf("PresetByKey(%q) failed", p.Key)
		}
	}
}

func TestClinicalRolePresetsAndRedFlags(t *testing.T) {
	db, idStore := openCareFeatureDB(t, "care_bl01_03_test")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := idStore.Create(ctx, "Clínica Teste", "owner-care@example.test", pass); err != nil {
		t.Fatal(err)
	}
	ownerID, err := idStore.AccountByEmail(ctx, "owner-care@example.test")
	if err != nil {
		t.Fatal(err)
	}
	clinics, err := idStore.ListAccountClinics(ctx, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	clinicID := clinics[0].ClinicID

	// Owner starts WITHOUT clinical access (LGPD separation).
	if clinics[0].Roles.Clinical {
		t.Fatal("owner must not receive role_clinical by default")
	}

	// Create a clinical-only specialist member (valid under BL-01 constraint).
	specID, err := idStore.CreateMember(ctx, clinicID, ownerID, "esteticista@example.test", pass, identity.Roles{Clinical: true})
	if err != nil {
		t.Fatalf("CreateMember clinical-only failed: %v", err)
	}

	// Seed session for specialist.
	rawTok := make([]byte, 32)
	if _, err := rand.Read(rawTok); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO sessions(token,account,clinic_id,pending,expires) VALUES($1,$2,$3,false,now()+interval '1 hour')`, rawTok, specID, clinicID); err != nil {
		t.Fatal(err)
	}

	catStore := catalog.NewStore(db)
	profID, err := catStore.CreateProfessional(ctx, clinicID, ownerID, "Dra. Clara", 0)
	if err != nil {
		t.Fatal(err)
	}
	svcID, err := catStore.CreateItem(ctx, clinicID, ownerID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Limpeza Facial", PriceCents: 18000, DurationMinutes: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	clientID, err := clients.NewStore(db).Create(ctx, clinicID, ownerID, clients.Input{Name: "Maria"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	apptStore := appointments.NewStore(db, func() time.Time { return now })
	apptID, err := apptStore.Book(ctx, clinicID, ownerID, appointments.BookInput{
		ClientID: clientID, ProfessionalID: profID, ServiceID: svcID,
		StartAt: now.Add(-time.Hour), EndAt: now, IdempotencyKey: "appt-care-001",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := apptStore.Transition(ctx, clinicID, ownerID, apptID, appointments.StatusWaiting, "chegou"); err != nil {
		t.Fatal(err)
	}

	// Care store has NO Members env list; access comes purely from memberships.role_clinical.
	careStore := care.Store{DB: db}

	// Owner without role_clinical is denied.
	if _, err := careStore.ListClinicQuestionnaires(ctx, clinicID, ownerID); err == nil {
		t.Fatal("expected commercial owner without role_clinical to be denied")
	}

	// Specialist with role_clinical installs facial preset (rev 1) and publishes custom rev 2.
	facial, ok := care.PresetByKey("facial")
	if !ok {
		t.Fatal("missing facial preset")
	}
	_, rev1, err := careStore.PublishQuestionnaire(ctx, clinicID, specID, svcID, facial.Questions)
	if err != nil || rev1 != 1 {
		t.Fatalf("PublishQuestionnaire rev1 = (%d, %v)", rev1, err)
	}
	sum, err := careStore.GetServiceQuestionnaire(ctx, clinicID, specID, svcID)
	if err != nil || !sum.Custom || sum.Revision != 1 || sum.RedFlagCount == 0 {
		t.Fatalf("unexpected questionnaire summary: %+v err=%v", sum, err)
	}

	// Open case linked to visit and answer blocker + warning questions.
	actor := care.Actor{Clinic: clinicID, Account: specID, Client: clientID, Session: rawTok}
	if _, err := careStore.Apply(ctx, actor, care.Command{
		Action:      "open",
		Key:         hex.EncodeToString(rawTok[:16]),
		Appointment: apptID,
		Concerns: []care.Intake{{
			Title: "Manchas", Category: "Facial", OnsetKind: "unknown", Report: "Melasma",
		}},
	}); err != nil {
		t.Fatalf("open case: %v", err)
	}
	opened, err := careStore.Read(ctx, actor, "", "intake", time.Time{}, "", 0, apptID, false)
	if err != nil || opened.ID == "" {
		t.Fatalf("read opened case: id=%q err=%v", opened.ID, err)
	}
	caseID := opened.ID
	fields := map[string]string{
		"answer_pregnancy":    "yes",
		"detail_pregnancy":    "20 semanas",
		"answer_isotretinoin": "no",
		"answer_allergies":    "yes",
		"detail_allergies":    "Ácido glicólico",
		"answer_skin_history": "no",
		"answer_sun_exposure": "no",
		"answer_skincare":     "unknown",
	}
	if _, err := careStore.Apply(ctx, actor, care.Command{
		Action:      "answer",
		Key:         "answer-key-00000000000001",
		Case:        caseID,
		Appointment: apptID,
		Submission:  &care.Submission{Service: svcID, Model: sum.ModelID, Fields: fields},
	}); err != nil {
		t.Fatalf("answer survey: %v", err)
	}

	// Read case and verify blocker is returned BEFORE warning.
	page, err := careStore.Read(ctx, actor, caseID, "intake", time.Time{}, "", 0, apptID, false)
	if err != nil {
		t.Fatalf("read case: %v", err)
	}
	if len(page.Alerts) != 2 {
		t.Fatalf("expected 2 clinical red flags, got %+v", page.Alerts)
	}
	if page.Alerts[0].Severity != care.SeverityBlocker || page.Alerts[0].Key != "pregnancy" || page.Alerts[0].Detail != "20 semanas" {
		t.Fatalf("expected pregnancy blocker first, got %+v", page.Alerts[0])
	}
	if page.Alerts[1].Severity != care.SeverityWarning || page.Alerts[1].Key != "allergies" {
		t.Fatalf("expected allergies warning second, got %+v", page.Alerts[1])
	}
}
