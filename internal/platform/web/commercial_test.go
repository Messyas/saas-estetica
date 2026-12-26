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
	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
)

func TestCommercialEpic4HTTPFlows(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_URL", "https://estudio.example")
	t.Setenv("PAYMENTS_KEY", strings.Repeat("ef", 32))

	db, store, _ := openWebTestDB(t, "studio_web_epico4")
	h := New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)), false)

	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := store.Create(ctx, "Clínica Comercial", "owner-c4@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner-c4@example.test", pass)
	sum, err := store.Account(ctx, identity.Digest(cOwner.Value))
	if err != nil {
		t.Fatal(err)
	}

	// Configure static Pix for automatic charge generation when converting proposal.
	if w := webReq(h, "POST", "/settings/payments", url.Values{
		"provider": {"pix_static"}, "account_handle": {"clinica@pix.com.br"},
		"merchant_name": {"Clinica Comercial"}, "merchant_city": {"Sao Paulo"}, "methods": {"pix_only"}, "active": {"1"},
	}, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("save pix_static: %d", w.Code)
	}

	catStore := catalog.NewStore(db)
	profID, _ := catStore.CreateProfessional(ctx, sum.ClinicID, sum.AccountID, "Dra. Helena", 0)
	svcID, _ := catStore.CreateItem(ctx, sum.ClinicID, sum.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Bioestimulador", PriceCents: 120000, DurationMinutes: 60,
	})
	clientID, _ := clients.NewStore(db).Create(ctx, sum.ClinicID, sum.AccountID, clients.Input{
		Name: "Fernanda Costa", Phone: "+5511988887777", PreferredChannel: "whatsapp",
	})

	// 1. Proposals (BL-13): create -> public view -> client approve -> 1-click convert + auto charge.
	wPropNew := webReq(h, "GET", "/proposals/new", nil, cOwner, false)
	if wPropNew.Code != http.StatusOK || !strings.Contains(wPropNew.Body.String(), "data-combobox") {
		t.Fatalf("GET /proposals/new failed or missing combobox: %d", wPropNew.Code)
	}
	wPropCreate := webReq(h, "POST", "/proposals", url.Values{
		"title":           {"Protocolo Colágeno"},
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"catalog_item_id": {strconv.FormatInt(svcID, 10)},
		"quantity":        {"1"},
		"discount":        {"200,00"},
		"installments":    {"2"},
		"valid_until":     {time.Now().AddDate(0, 0, 10).Format("2006-01-02")},
	}, cOwner, false)
	if wPropCreate.Code != http.StatusSeeOther {
		t.Fatalf("POST /proposals: %d %s", wPropCreate.Code, wPropCreate.Body.String())
	}
	propLoc := wPropCreate.Header().Get("Location")
	propPath := strings.Split(propLoc, "?")[0]
	propIDStr := strings.TrimPrefix(propPath, "/proposals/")
	propID, _ := strconv.ParseInt(propIDStr, 10, 64)

	detail, err := billing.NewStore(db, time.Now).GetProposal(ctx, sum.ClinicID, sum.Timezone, propID)
	if err != nil {
		t.Fatal(err)
	}
	wPub := webReq(h, "GET", "/proposals/p/"+detail.PublicToken, nil, nil, false)
	if wPub.Code != http.StatusOK || !strings.Contains(wPub.Body.String(), "Protocolo Colágeno") || !strings.Contains(wPub.Body.String(), "R$ 1.000,00") {
		t.Fatalf("public proposal GET failed: %d", wPub.Code)
	}
	wApprove := webReq(h, "POST", "/proposals/p/"+detail.PublicToken+"/approve", url.Values{
		"approver_name": {"Fernanda Costa"},
	}, nil, false)
	if wApprove.Code != http.StatusSeeOther {
		t.Fatalf("public proposal approve: %d", wApprove.Code)
	}
	convKey, _ := newIdempotencyKey()
	wConvert := webReq(h, "POST", "/proposals/"+propIDStr+"/convert", url.Values{
		"idempotency_key": {convKey},
		"first_due_on":    {time.Now().Format("2006-01-02")},
		"create_charge":   {"1"},
	}, cOwner, false)
	if wConvert.Code != http.StatusSeeOther || !strings.HasPrefix(wConvert.Header().Get("Location"), "/sales/") {
		t.Fatalf("proposal convert: %d loc=%s", wConvert.Code, wConvert.Header().Get("Location"))
	}
	wSale := webReq(h, "GET", wConvert.Header().Get("Location"), nil, cOwner, false)
	if wSale.Code != http.StatusOK || !strings.Contains(wSale.Body.String(), "Copiar Pix") {
		t.Fatalf("expected converted sale with auto-generated Pix charge, got %d", wSale.Code)
	}

	// 2. Commissions (BL-14): save rule -> preview -> close month -> mark paid.
	month := time.Now().Format("2006-01")
	wRule := webReq(h, "POST", "/commissions/rules", url.Values{
		"professional_id": {strconv.FormatInt(profID, 10)},
		"calc_mode":       {"percent"},
		"basis":           {"accrual"},
		"rate_percent":    {"25"},
		"month":           {month},
	}, cOwner, false)
	if wRule.Code != http.StatusSeeOther {
		t.Fatalf("save commission rule: %d", wRule.Code)
	}
	wComm := webReq(h, "GET", "/commissions?month="+month, nil, cOwner, false)
	if wComm.Code != http.StatusOK || !strings.Contains(wComm.Body.String(), "R$ 250,00") {
		t.Fatalf("expected R$ 250,00 commission (25%% of R$ 1.000,00), got %d", wComm.Code)
	}
	wClose := webReq(h, "POST", "/commissions/close", url.Values{"month": {month}}, cOwner, false)
	if wClose.Code != http.StatusSeeOther {
		t.Fatalf("close commission month: %d", wClose.Code)
	}

	// 3. Supplies (BL-15): create supply -> add lot -> consume inside appointment.
	wSup := webReq(h, "POST", "/catalog/supplies", url.Values{
		"name": {"Agulha 30G"}, "unit": {"un"}, "min_quantity": {"2"},
	}, cOwner, false)
	if wSup.Code != http.StatusSeeOther {
		t.Fatalf("create supply: %d", wSup.Code)
	}
	today := time.Now().Format("2006-01-02")
	supList, _ := catStore.ListSupplies(ctx, sum.ClinicID, today, true)
	if len(supList) != 1 {
		t.Fatalf("expected 1 supply, got %d", len(supList))
	}
	supIDStr := strconv.FormatInt(supList[0].ID, 10)
	wLot := webReq(h, "POST", "/catalog/supplies/"+supIDStr+"/lots", url.Values{
		"lot_code": {"AG-2026"}, "expires_on": {time.Now().AddDate(0, 6, 0).Format("2006-01-02")}, "quantity": {"3"}, "unit_cost": {"5,00"},
	}, cOwner, false)
	if wLot.Code != http.StatusSeeOther {
		t.Fatalf("add supply lot: %d", wLot.Code)
	}
	lots, _ := catStore.ListAvailableLots(ctx, sum.ClinicID, today)
	if len(lots) != 1 {
		t.Fatalf("expected 1 lot, got %d", len(lots))
	}
	// Book an appointment, move to waiting, and consume 1 unit (dropping remaining to 2 <= min 2, triggering alert).
	apptStore := appointments.NewStore(db, time.Now)
	startAt := time.Now().Add(2 * time.Hour).UTC()
	apptID, err := apptStore.Book(ctx, sum.ClinicID, sum.AccountID, appointments.BookInput{
		ClientID: clientID, ProfessionalID: profID, ServiceID: svcID,
		StartAt: startAt, EndAt: startAt.Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = apptStore.Transition(ctx, sum.ClinicID, sum.AccountID, apptID, appointments.StatusWaiting, "")
	supKey, _ := newIdempotencyKey()
	wApptSup := webReq(h, "POST", "/appointments/"+strconv.FormatInt(apptID, 10)+"/supplies/consume", url.Values{
		"idempotency_key": {supKey},
		"lot_id":          {strconv.FormatInt(lots[0].ID, 10)},
		"quantity":        {"1"},
	}, cOwner, false)
	if wApptSup.Code != http.StatusSeeOther {
		t.Fatalf("consume supply on appointment: %d", wApptSup.Code)
	}
	wApptDetail := webReq(h, "GET", "/appointments/"+strconv.FormatInt(apptID, 10), nil, cOwner, false)
	if wApptDetail.Code != http.StatusOK || !strings.Contains(wApptDetail.Body.String(), "AG-2026") {
		t.Fatalf("expected lot AG-2026 in appointment detail, got %d", wApptDetail.Code)
	}
	wSupPage := webReq(h, "GET", "/catalog/supplies", nil, cOwner, false)
	if wSupPage.Code != http.StatusOK || !strings.Contains(wSupPage.Body.String(), "Estoque baixo") {
		t.Fatalf("expected low stock badge after consumption, got %d", wSupPage.Code)
	}
}

