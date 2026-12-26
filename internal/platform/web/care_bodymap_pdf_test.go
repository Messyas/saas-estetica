package web

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/care"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/payments"
)

func webTestInkPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 600, 200))
	for y := range 200 {
		for x := range 600 {
			img.Set(x, y, color.White)
		}
	}
	for x := 60; x < 360; x++ {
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

func TestPDFExportBodyMapAndDepositPreFillHTTP(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("APP_URL", "http://localhost:8080")
	t.Setenv("PAYMENTS_KEY", strings.Repeat("ab", 32))

	db, store, _ := openWebTestDB(t, "studio_web_bl05_09")
	h := New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)), false)

	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := store.Create(ctx, "Clínica Completa", "owner-full@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner-full@example.test", pass)
	sumOwner, err := store.Account(ctx, identity.Digest(cOwner.Value))
	if err != nil {
		t.Fatal(err)
	}
	if w := webReq(h, "POST", "/team/"+strconv.FormatInt(sumOwner.AccountID, 10)+"/roles", url.Values{
		"role_owner": {"on"}, "role_operator": {"on"}, "role_finance": {"on"}, "role_clinical": {"on"},
	}, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("grant clinical: %d", w.Code)
	}

	profID, _ := catalog.NewStore(db).CreateProfessional(ctx, sumOwner.ClinicID, sumOwner.AccountID, "Dra. Bia", 0)
	svcID, _ := catalog.NewStore(db).CreateItem(ctx, sumOwner.ClinicID, sumOwner.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Harmonização", PriceCents: 100000, DurationMinutes: 60,
	})
	clientID, _ := clients.NewStore(db).Create(ctx, sumOwner.ClinicID, sumOwner.AccountID, clients.Input{Name: "Lara"})

	// Create + submit invite then download PDF via HTTP (BL-06).
	cs := care.Store{DB: db}
	inv, err := cs.CreateRemoteInvite(ctx, sumOwner.ClinicID, sumOwner.AccountID, clientID, 0, svcID, "", "Termo teste PDF", 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{
		"answer_allergies": "no", "answer_medications": "no", "answer_interventions": "no",
		"answer_restrictions": "no", "answer_onset": "unknown", "answer_course": "unknown",
	}
	if _, err := cs.SubmitPublicInvite(ctx, inv.Token, fields, "Lara", webTestInkPNG(t), "127.0.0.1", "TestUA"); err != nil {
		t.Fatal(err)
	}
	wPDF := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10)+"/care/invites/"+inv.ID+"/pdf", nil, cOwner, false)
	if wPDF.Code != http.StatusOK || wPDF.Header().Get("Content-Type") != "application/pdf" || !bytes.HasPrefix(wPDF.Body.Bytes(), []byte("%PDF-")) {
		t.Fatalf("expected valid PDF download, got code=%d ct=%q", wPDF.Code, wPDF.Header().Get("Content-Type"))
	}

	// Book appointment, pay deposit online using fake gateway, and verify /sales/new pre-fills deduction (BL-09).
	if w := webReq(h, "POST", "/settings/payments", url.Values{
		"provider": {"fake"}, "account_handle": {"clinica-bl09"}, "methods": {"pix_and_card"}, "active": {"1"},
	}, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("save fake provider: %d", w.Code)
	}
	now := time.Now().UTC()
	apptID, err := appointments.NewStore(db, func() time.Time { return now }).Book(ctx, sumOwner.ClinicID, sumOwner.AccountID, appointments.BookInput{
		ClientID: clientID, ProfessionalID: profID, ServiceID: svcID,
		StartAt: now.Add(24 * time.Hour), EndAt: now.Add(25 * time.Hour), IdempotencyKey: "appt-bl09-001",
	})
	if err != nil {
		t.Fatal(err)
	}
	depKey, _ := newIdempotencyKey()
	if w := webReq(h, "POST", "/appointments/"+strconv.FormatInt(apptID, 10)+"/charges", url.Values{
		"idempotency_key": {depKey}, "amount": {"150,00"},
	}, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("create deposit charge: %d", w.Code)
	}
	var orderNSU string
	if err := db.QueryRowContext(ctx, `SELECT order_nsu FROM payment_charges WHERE clinic_id=$1 AND appointment_id=$2`, sumOwner.ClinicID, apptID).Scan(&orderNSU); err != nil {
		t.Fatal(err)
	}
	if w := webReq(h, "POST", "/dev/fake-checkout/"+orderNSU, url.Values{"method": {payments.MethodPix}}, nil, false); w.Code != http.StatusSeeOther {
		t.Fatalf("pay fake deposit: %d", w.Code)
	}

	wSale := webReq(h, "GET", "/sales/new?appointment_id="+strconv.FormatInt(apptID, 10), nil, cOwner, false)
	saleBody := wSale.Body.String()
	if wSale.Code != http.StatusOK || !strings.Contains(saleBody, "Sinal online já pago neste agendamento") || !strings.Contains(saleBody, `value="150,00"`) {
		t.Fatalf("expected /sales/new to pre-fill paid deposit deduction, got %d", wSale.Code)
	}
}

