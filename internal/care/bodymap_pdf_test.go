package care_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"estetica/internal/care"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
)

func TestBodyMapPDFExportAndRevalidation(t *testing.T) {
	db, idStore := openCareFeatureDB(t, "care_bl05_07_test")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := idStore.Create(ctx, "Clínica Mapa PDF", "owner-mp@example.test", pass); err != nil {
		t.Fatal(err)
	}
	ownerID, _ := idStore.AccountByEmail(ctx, "owner-mp@example.test")
	clinics, _ := idStore.ListAccountClinics(ctx, ownerID)
	clinicID := clinics[0].ClinicID
	specID, err := idStore.CreateMember(ctx, clinicID, ownerID, "spec-mp@example.test", pass, identity.Roles{Clinical: true})
	if err != nil {
		t.Fatal(err)
	}
	rawTok := make([]byte, 32)
	_, _ = rand.Read(rawTok)
	if _, err := db.ExecContext(ctx, `INSERT INTO sessions(token,account,clinic_id,pending,expires) VALUES($1,$2,$3,false,now()+interval '1 hour')`, rawTok, specID, clinicID); err != nil {
		t.Fatal(err)
	}
	svcID, err := catalog.NewStore(db).CreateItem(ctx, clinicID, ownerID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Toxina Botulínica", PriceCents: 110000, DurationMinutes: 45,
	})
	if err != nil {
		t.Fatal(err)
	}
	clientID, err := clients.NewStore(db).Create(ctx, clinicID, ownerID, clients.Input{Name: "Beatriz Souza"})
	if err != nil {
		t.Fatal(err)
	}

	s := care.Store{DB: db}
	actor := care.Actor{Clinic: clinicID, Account: specID, Client: clientID, Session: rawTok}

	// Open case.
	if _, err := s.Apply(ctx, actor, care.Command{
		Action: "open", Key: strings.Repeat("m", 32),
		Concerns: []care.Intake{{Title: "Linhas de expressão", Category: "Facial", OnsetKind: "unknown"}},
	}); err != nil {
		t.Fatal(err)
	}
	p, err := s.Read(ctx, actor, "", "intake", time.Time{}, "", 0, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	caseID := p.ID

	// Validate bad markers rejected.
	if _, err := s.SaveBodyMap(ctx, actor, caseID, care.MapFace, []care.BodyMarker{{X: 150, Y: 50, Label: "Fora"}}, ""); err == nil {
		t.Fatal("expected out-of-range marker to be rejected")
	}

	// Save valid face map and confirm immutability trigger.
	mapID, err := s.SaveBodyMap(ctx, actor, caseID, care.MapFace, []care.BodyMarker{
		{X: 50, Y: 38, Label: "Toxina 4U glabela", Note: "Aplicação padrão"},
		{X: 35, Y: 35, Label: "Toxina 2U frontal"},
	}, "Sem intercorrências")
	if err != nil || mapID <= 0 {
		t.Fatalf("SaveBodyMap: id=%d err=%v", mapID, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE care_body_maps SET notes='Tampered' WHERE id=$1`, mapID); err == nil {
		t.Fatal("expected immutability trigger to reject UPDATE on care_body_maps")
	}
	pMap, err := s.Read(ctx, actor, caseID, "bodymap", time.Time{}, "", 0, 0, false)
	if err != nil || len(pMap.BodyMaps) != 1 || len(pMap.BodyMaps[0].Markers) != 2 {
		t.Fatalf("unexpected bodymaps: %+v err=%v", pMap.BodyMaps, err)
	}

	// Create and submit remote invite, then export signed PDF (BL-06).
	preset, _ := care.PresetByKey("injectables")
	if _, _, err := s.PublishQuestionnaire(ctx, clinicID, specID, svcID, preset.Questions); err != nil {
		t.Fatal(err)
	}
	inv, err := s.CreateRemoteInvite(ctx, clinicID, specID, clientID, 0, svcID, caseID, "Termo de ciência assinado.", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{
		"answer_pregnancy":          "no",
		"answer_anesthetic_allergy": "yes",
		"detail_anesthetic_allergy": "Látex",
		"answer_anticoagulants":     "no",
		"answer_autoimmune":         "no",
		"answer_prior_fillers":      "no",
		"answer_herpes":             "no",
	}
	if _, err := s.SubmitPublicInvite(ctx, inv.Token, fields, "Beatriz Souza", syntheticSignaturePNG(t), "127.0.0.1", "TestUA"); err != nil {
		t.Fatal(err)
	}

	// Commercial owner without role_clinical cannot export PDF.
	if _, _, err := s.ExportInvitePDF(ctx, clinicID, ownerID, clientID, inv.ID); err == nil {
		t.Fatal("expected commercial owner denied PDF export")
	}
	pdfBytes, filename, err := s.ExportInvitePDF(ctx, clinicID, specID, clientID, inv.ID)
	if err != nil {
		t.Fatalf("ExportInvitePDF: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) || len(pdfBytes) < 1000 || !strings.HasSuffix(filename, ".pdf") {
		t.Fatalf("unexpected PDF output: len=%d prefix=%q filename=%q", len(pdfBytes), string(pdfBytes[:min(8, len(pdfBytes))]), filename)
	}

	// Verify revalidation flag (BL-07): recent invite does NOT trigger revalidation.
	pRecent, err := s.Read(ctx, actor, caseID, "intake", time.Time{}, "", 0, 0, false)
	if err != nil || pRecent.NeedsRevalidation {
		t.Fatalf("expected NeedsRevalidation=false for fresh invite, got %v err=%v", pRecent.NeedsRevalidation, err)
	}
}

