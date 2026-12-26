package care_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
	"time"

	"estetica/internal/care"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
)

func syntheticSignaturePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 600, 200))
	for y := range 200 {
		for x := range 600 {
			img.Set(x, y, color.White)
		}
	}
	for x := 50; x < 350; x++ {
		img.Set(x, 100, color.Black)
		img.Set(x, 101, color.Black)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	ink, err := care.NormalizeInk(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return ink
}

func TestRemoteIntakeInviteLifecycleEvidenceAndAlerts(t *testing.T) {
	db, idStore := openCareFeatureDB(t, "care_bl04_invites_test")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := idStore.Create(ctx, "Clínica Remota", "owner-rem@example.test", pass); err != nil {
		t.Fatal(err)
	}
	ownerID, _ := idStore.AccountByEmail(ctx, "owner-rem@example.test")
	clinics, _ := idStore.ListAccountClinics(ctx, ownerID)
	clinicID := clinics[0].ClinicID

	specID, err := idStore.CreateMember(ctx, clinicID, ownerID, "spec-rem@example.test", pass, identity.Roles{Clinical: true})
	if err != nil {
		t.Fatal(err)
	}
	rawTok := make([]byte, 32)
	_, _ = rand.Read(rawTok)
	if _, err := db.ExecContext(ctx, `INSERT INTO sessions(token,account,clinic_id,pending,expires) VALUES($1,$2,$3,false,now()+interval '1 hour')`, rawTok, specID, clinicID); err != nil {
		t.Fatal(err)
	}
	svcID, err := catalog.NewStore(db).CreateItem(ctx, clinicID, ownerID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Harmonização", PriceCents: 90000, DurationMinutes: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	const clientName = "Cliente Ultra Privada"
	clientID, err := clients.NewStore(db).Create(ctx, clinicID, ownerID, clients.Input{Name: clientName, Phone: "+5592999998888"})
	if err != nil {
		t.Fatal(err)
	}

	s := care.Store{DB: db}
	preset, _ := care.PresetByKey("injectables")
	if _, _, err := s.PublishQuestionnaire(ctx, clinicID, specID, svcID, preset.Questions); err != nil {
		t.Fatal(err)
	}

	// Commercial owner without role_clinical cannot create invite.
	if _, err := s.CreateRemoteInvite(ctx, clinicID, ownerID, clientID, 0, svcID, "", "Termo teste", time.Hour); err == nil {
		t.Fatal("expected commercial owner to be denied invite creation")
	}

	created, err := s.CreateRemoteInvite(ctx, clinicID, specID, clientID, 0, svcID, "", "Declaro ciência dos riscos.", 24*time.Hour)
	if err != nil {
		t.Fatalf("CreateRemoteInvite: %v", err)
	}

	// Public invite MUST NOT expose client PII.
	pub, err := s.LoadPublicInvite(ctx, created.Token)
	if err != nil {
		t.Fatalf("LoadPublicInvite: %v", err)
	}
	if pub.ClinicName != "Clínica Remota" || pub.ServiceName != "Harmonização" {
		t.Fatalf("unexpected public invite metadata: %+v", pub)
	}
	if strings.Contains(pub.TermBody, clientName) {
		t.Fatal("public invite leaked client name")
	}

	// Invalid token returns error.
	if _, err := s.LoadPublicInvite(ctx, strings.Repeat("a", 48)); err == nil {
		t.Fatal("expected invalid token to fail")
	}

	// Submit single-use invite with blocker answer.
	fields := map[string]string{
		"answer_pregnancy":          "no",
		"answer_anesthetic_allergy": "yes",
		"detail_anesthetic_allergy": "Lidocaína",
		"answer_anticoagulants":     "no",
		"answer_autoimmune":         "no",
		"answer_prior_fillers":      "no",
		"answer_herpes":             "no",
	}
	res, err := s.SubmitPublicInvite(ctx, created.Token, fields, "Assinante Fictícia", syntheticSignaturePNG(t), "127.0.0.1", "TestUA")
	if err != nil {
		t.Fatalf("SubmitPublicInvite: %v", err)
	}
	if len(res.EvidenceShort) != 12 {
		t.Fatalf("expected 12-char short evidence digest, got %q", res.EvidenceShort)
	}

	// Single-use: second load or submit must fail.
	if _, err := s.LoadPublicInvite(ctx, created.Token); err == nil {
		t.Fatal("expected consumed token to be rejected")
	}
	if _, err := s.SubmitPublicInvite(ctx, created.Token, fields, "Replay", syntheticSignaturePNG(t), "127.0.0.1", "TestUA"); err == nil {
		t.Fatal("expected replay submit to fail")
	}

	// Immutability trigger blocks updating submitted invite.
	if _, err := db.ExecContext(ctx, `UPDATE care_intake_invites SET signer_name='Tampered' WHERE id=$1`, created.ID); err == nil {
		t.Fatal("expected immutability trigger to reject UPDATE on submitted invite")
	}

	// Clinic invite list shows submitted status, evidence digest, and red-flag count.
	invs, err := s.ListClientInvites(ctx, clinicID, specID, clientID)
	if err != nil || len(invs) != 1 || invs[0].Status != care.InviteStatusSubmitted || invs[0].RedFlagCount != 1 {
		t.Fatalf("unexpected invites list: %+v err=%v", invs, err)
	}

	// Red flag from remote invite surfaces inside opened case.
	actor := care.Actor{Clinic: clinicID, Account: specID, Client: clientID, Session: rawTok}
	if _, err := s.Apply(ctx, actor, care.Command{
		Action: "open", Key: strings.Repeat("o", 32),
		Concerns: []care.Intake{{Title: "Lábios", Category: "Facial", OnsetKind: "unknown"}},
	}); err != nil {
		t.Fatal(err)
	}
	page, err := s.Read(ctx, actor, "", "intake", time.Time{}, "", 0, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Alerts) != 1 || page.Alerts[0].Key != "anesthetic_allergy" || page.Alerts[0].Severity != care.SeverityBlocker {
		t.Fatalf("expected remote invite blocker surfaced in care page alerts, got %+v", page.Alerts)
	}
}

