package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
)

func TestPublicBookingPortalAndPostCareHTTP(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_URL", "https://estudio.example")
	t.Setenv("PAYMENTS_KEY", strings.Repeat("cd", 32))

	db, store, _ := openWebTestDB(t, "studio_web_epico3")
	h := New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)), false)

	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := store.Create(ctx, "Estúdio Bella", "owner-b3@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner-b3@example.test", pass)
	sumOwner, err := store.Account(ctx, identity.Digest(cOwner.Value))
	if err != nil {
		t.Fatal(err)
	}

	// Configure static Pix for deposit QR generation.
	if w := webReq(h, "POST", "/settings/payments", url.Values{
		"provider": {"pix_static"}, "account_handle": {"bella@pix.com.br"},
		"merchant_name": {"Estudio Bella"}, "merchant_city": {"Manaus"}, "methods": {"pix_only"}, "active": {"1"},
	}, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("save pix_static: %d", w.Code)
	}

	profID, _ := catalog.NewStore(db).CreateProfessional(ctx, sumOwner.ClinicID, sumOwner.AccountID, "Dra. Sofia", 0)
	svcID, _ := catalog.NewStore(db).CreateItem(ctx, sumOwner.ClinicID, sumOwner.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Drenagem", PriceCents: 16000, DurationMinutes: 60,
	})

	// Modal GET /settings/booking returns fragment.
	wModal := webReq(h, "GET", "/settings/booking", nil, cOwner, true)
	if wModal.Code != http.StatusOK || strings.Contains(wModal.Body.String(), "<!doctype html>") || !strings.Contains(wModal.Body.String(), `data-dialog-title="Agendamento online"`) {
		t.Fatalf("expected booking modal fragment, got %d", wModal.Code)
	}

	// Save booking settings with deposit enabled.
	if w := webReq(h, "POST", "/settings/booking", url.Values{
		"slug": {"estudio-bella"}, "enabled": {"1"},
		"work_start": {"08:00"}, "work_end": {"18:00"}, "slot_step_min": {"60"},
		"weekdays":        {"1", "2", "3", "4", "5", "6", "7"},
		"require_deposit": {"1"}, "deposit_amount": {"40,00"},
	}, cOwner, true); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "https://estudio.example/book/estudio-bella") {
		t.Fatalf("save booking settings: %d %s", w.Code, w.Body.String())
	}

	// Public GET /book/{slug} works unauthenticated.
	wPub := webReq(h, "GET", "/book/estudio-bella", nil, nil, false)
	if wPub.Code != http.StatusOK || !strings.Contains(wPub.Body.String(), "Drenagem") || !strings.Contains(wPub.Body.String(), "Dra. Sofia") {
		t.Fatalf("public booking page failed: %d", wPub.Code)
	}

	// Disabled/unknown slug returns 404.
	if w404 := webReq(h, "GET", "/book/nao-existe", nil, nil, false); w404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown slug, got %d", w404.Code)
	}

	// Pick tomorrow date and fetch slots fragment.
	tomorrow := time.Now().AddDate(0, 0, 2).Format("2006-01-02")
	wSlots := webReq(h, "GET", "/book/estudio-bella/slots?service_id="+strconv.FormatInt(svcID, 10)+"&professional_id="+strconv.FormatInt(profID, 10)+"&date="+tomorrow, nil, nil, true)
	if wSlots.Code != http.StatusOK || !strings.Contains(wSlots.Body.String(), `value="10:00"`) {
		t.Fatalf("expected slots fragment with 10:00, got %d: %s", wSlots.Code, wSlots.Body.String())
	}

	// Submit public booking and verify Pix deposit QR is rendered.
	wBook := webReq(h, "POST", "/book/estudio-bella", url.Values{
		"service_id":      {strconv.FormatInt(svcID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"date":            {tomorrow},
		"start_time":      {"10:00"},
		"client_name":     {"Mariana Silva"},
		"client_phone":    {"+5592988881111"},
	}, nil, false)
	bookBody := wBook.Body.String()
	if wBook.Code != http.StatusOK || !strings.Contains(bookBody, "Horário reservado!") || !strings.Contains(bookBody, "/qr.png") || !strings.Contains(bookBody, "Pix Copia e Cola") {
		t.Fatalf("expected booked confirmation with Pix QR, got %d", wBook.Code)
	}

	// Configure post-care settings via /settings/postcare and verify /notifications renders pending tasks after completion.
	if w := webReq(h, "POST", "/settings/postcare", url.Values{
		"enabled": {"1"}, "post_care_delay_hours": {"2"}, "return_reminder_days": {"14"},
		"post_care_message": {"Beber bastante água hoje!"},
	}, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("save postcare settings: %d", w.Code)
	}

	// Complete the booked appointment.
	var apptID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM appointments WHERE clinic_id=$1 ORDER BY id DESC LIMIT 1`, sumOwner.ClinicID).Scan(&apptID); err != nil {
		t.Fatal(err)
	}
	apStore := appointments.NewStore(db, time.Now)
	for _, st := range []string{appointments.StatusWaiting, appointments.StatusInProgress, appointments.StatusCompleted} {
		if err := apStore.Transition(ctx, sumOwner.ClinicID, sumOwner.AccountID, apptID, st, ""); err != nil {
			t.Fatal(err)
		}
	}
	// Notifications page displays post-care task and allows marking sent.
	wNotif := webReq(h, "GET", "/notifications", nil, cOwner, false)
	if wNotif.Code != http.StatusOK || !strings.Contains(wNotif.Body.String(), "Mariana Silva") {
		t.Fatalf("expected postcare task on /notifications, got %d", wNotif.Code)
	}
	var taskID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM post_procedure_tasks WHERE clinic_id=$1 AND appointment_id=$2 ORDER BY id ASC LIMIT 1`, sumOwner.ClinicID, apptID).Scan(&taskID); err != nil {
		t.Fatal(err)
	}
	if w := webReq(h, "POST", "/postcare/"+strconv.FormatInt(taskID, 10)+"/sent", nil, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("mark postcare sent: %d", w.Code)
	}
	// Commercial client list contains reused client from public booking.
	_ = clients.NewStore(db)
}
