package web

import (
	"context"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/identity"
)

func TestStageDModalSheetAndOOBInteractions(t *testing.T) {
	db, store, h := openWebTestDB(t, "studio_web_interactions_d")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"

	if err := store.Create(ctx, "Clínica Interações", "owner-d@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, "Clínica Isolada", "other-d@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner-d@example.test", pass)
	cOther := loginCookie(t, h, "other-d@example.test", pass)
	sumOwner, err := store.Account(ctx, identity.Digest(cOwner.Value))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateMember(ctx, sumOwner.ClinicID, sumOwner.AccountID, "fin-d@example.test", pass, identity.Roles{Finance: true}); err != nil {
		t.Fatal(err)
	}
	cFin := loginCookie(t, h, "fin-d@example.test", pass)
	if _, err := store.CreateMember(ctx, sumOwner.ClinicID, sumOwner.AccountID, "op-d@example.test", pass, identity.Roles{Operator: true}); err != nil {
		t.Fatal(err)
	}
	cOp := loginCookie(t, h, "op-d@example.test", pass)

	// Role authorization guards on all new /new modal endpoints.
	if w := webReq(h, "GET", "/clients/new", nil, cFin, true); w.Code != 403 {
		t.Fatalf("expected 403 for finance on GET /clients/new, got %d", w.Code)
	}
	if w := webReq(h, "GET", "/appointments/new", nil, cFin, true); w.Code != 403 {
		t.Fatalf("expected 403 for finance on GET /appointments/new, got %d", w.Code)
	}
	if w := webReq(h, "GET", "/sales/new", nil, cOp, true); w.Code != 403 {
		t.Fatalf("expected 403 for operator on GET /sales/new, got %d", w.Code)
	}

	// Seed professional + service.
	if w := webReq(h, "POST", "/catalog/professionals", url.Values{"name": {"Dra. Clara"}}, cOwner, false); w.Code != 303 {
		t.Fatalf("create prof failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/catalog/items", url.Values{"kind": {"service"}, "name": {"Peeling"}, "price": {"250,00"}, "duration_minutes": {"45"}}, cOwner, false); w.Code != 303 {
		t.Fatalf("create service failed: %d", w.Code)
	}
	var profID, svcID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM professionals WHERE clinic_id=$1 LIMIT 1`, sumOwner.ClinicID).Scan(&profID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM catalog_items WHERE clinic_id=$1 LIMIT 1`, sumOwner.ClinicID).Scan(&svcID); err != nil {
		t.Fatal(err)
	}

	// --- CLIENTS: modal fragment, full-page fallback, error keeps modal, out-of-filter toast, sheet edit ---
	wCliFrag := webReq(h, "GET", "/clients/new", nil, cOwner, true)
	if wCliFrag.Code != 200 || strings.Contains(wCliFrag.Body.String(), "<!doctype html>") || !strings.Contains(wCliFrag.Body.String(), `data-dialog-title="Cadastrar cliente"`) {
		t.Fatalf("GET /clients/new HTMX fragment unexpected: code=%d", wCliFrag.Code)
	}
	wCliFull := webReq(h, "GET", "/clients/new", nil, cOwner, false)
	if wCliFull.Code != 200 || !strings.Contains(wCliFull.Body.String(), "<!doctype html>") {
		t.Fatalf("GET /clients/new full page fallback unexpected: code=%d", wCliFull.Code)
	}
	wCliBad := webReq(h, "POST", "/clients", url.Values{"name": {""}, "phone": {"+5592988881111"}}, cOwner, true)
	if wCliBad.Code != 400 || wCliBad.Header().Get("X-Error-Fragment") != "1" || !strings.Contains(wCliBad.Body.String(), `aria-invalid="true"`) || !strings.Contains(html.UnescapeString(wCliBad.Body.String()), "+5592988881111") {
		t.Fatalf("invalid HTMX client create mishandled: code=%d xErr=%q", wCliBad.Code, wCliBad.Header().Get("X-Error-Fragment"))
	}
	// Create client while searching for something else -> toast informs out-of-filter creation.
	wCliOut := webReq(h, "POST", "/clients", url.Values{
		"name":   {"Helena Fora do Filtro"},
		"phone":  {"+5592988881111"},
		"q":      {"zzzz-inexistente"},
		"status": {"active"},
	}, cOwner, true)
	if wCliOut.Code != 200 || !strings.Contains(wCliOut.Header().Get("HX-Trigger-After-Swap"), "fora dos filtros") || !strings.Contains(wCliOut.Header().Get("HX-Trigger-After-Swap"), "closeOverlay") {
		t.Fatalf("expected out-of-filter toast on client create: code=%d trig=%q", wCliOut.Code, wCliOut.Header().Get("HX-Trigger-After-Swap"))
	}
	var clientID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM clients WHERE clinic_id=$1 AND name=$2`, sumOwner.ClinicID, "Helena Fora do Filtro").Scan(&clientID); err != nil {
		t.Fatal(err)
	}
	// Modal edit refreshes #clients-results while preserving the filter.
	wCliEdit := webReq(h, "POST", "/clients/"+strconv.FormatInt(clientID, 10)+"/edit?from=list", url.Values{
		"name":   {"Helena Editada"},
		"phone":  {"+5592988881111"},
		"status": {"active"},
	}, cOwner, true)
	if wCliEdit.Code != 200 || wCliEdit.Header().Get("HX-Retarget") != "#clients-results" || !strings.Contains(wCliEdit.Body.String(), `id="clients-results"`) || !strings.Contains(wCliEdit.Body.String(), "Helena Editada") {
		t.Fatalf("client edit missing list refresh: code=%d", wCliEdit.Code)
	}
	// Cross-clinic client detail is rejected.
	if w := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10)+"/detail", nil, cOther, true); w.Code != 404 {
		t.Fatalf("expected 404 for cross-clinic client detail, got %d", w.Code)
	}

	// --- AGENDA: modal fragment with data-duration, conflict preserves ALL fields, sheet transition ---
	today := time.Now().UTC().Format("2006-01-02")
	wApptFrag := webReq(h, "GET", "/appointments/new?date="+today, nil, cOwner, true)
	if wApptFrag.Code != 200 || !strings.Contains(wApptFrag.Body.String(), `data-duration="45"`) || !strings.Contains(wApptFrag.Body.String(), `data-dialog-title="Novo agendamento"`) {
		t.Fatalf("GET /appointments/new missing data-duration or dialog title: code=%d", wApptFrag.Code)
	}
	wApptOK := webReq(h, "POST", "/appointments", url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"service_id":      {strconv.FormatInt(svcID, 10)},
		"date":            {today},
		"start_time":      {"10:00"},
		"end_time":        {"10:45"},
		"notes":           {"Primeira sessão"},
		"filter_view":     {"day"},
		"filter_date":     {today},
	}, cOwner, true)
	if wApptOK.Code != 200 || !strings.Contains(wApptOK.Header().Get("HX-Trigger-After-Swap"), "closeOverlay") || !strings.Contains(wApptOK.Body.String(), `id="agenda-results"`) {
		t.Fatalf("valid HTMX booking failed: code=%d trig=%q", wApptOK.Code, wApptOK.Header().Get("HX-Trigger-After-Swap"))
	}
	// Conflicting slot returns 409 with X-Error-Fragment: 1 and preserves ALL entered fields.
	wApptConf := webReq(h, "POST", "/appointments", url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"service_id":      {strconv.FormatInt(svcID, 10)},
		"date":            {today},
		"start_time":      {"10:15"},
		"end_time":        {"11:00"},
		"notes":           {"Conflito preservado"},
		"filter_view":     {"day"},
		"filter_date":     {today},
	}, cOwner, true)
	confBody := wApptConf.Body.String()
	if wApptConf.Code != 409 || wApptConf.Header().Get("X-Error-Fragment") != "1" || !strings.Contains(confBody, "Conflito preservado") || !strings.Contains(confBody, "10:15") || !strings.Contains(confBody, "Helena Editada") {
		t.Fatalf("conflict booking did not preserve fields: code=%d xErr=%q", wApptConf.Code, wApptConf.Header().Get("X-Error-Fragment"))
	}
	var apptID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM appointments WHERE clinic_id=$1 LIMIT 1`, sumOwner.ClinicID).Scan(&apptID); err != nil {
		t.Fatal(err)
	}
	wTrans := webReq(h, "POST", "/appointments/"+strconv.FormatInt(apptID, 10)+"/transition", url.Values{
		"status":      {"confirmed"},
		"filter_view": {"day"},
		"filter_date": {today},
	}, cOwner, true)
	if wTrans.Code != 200 || !strings.Contains(wTrans.Body.String(), `id="agenda-results" hx-swap-oob="outerHTML"`) || !strings.Contains(wTrans.Body.String(), "Confirmado") {
		t.Fatalf("appointment sheet transition missing OOB refresh: code=%d", wTrans.Code)
	}

	// --- BILLING: /sales/new modal, HTMX sale create, sheet payment updates OOB summary & emits fresh keys ---
	wSaleFrag := webReq(h, "GET", "/sales/new", nil, cOwner, true)
	if wSaleFrag.Code != 200 || !strings.Contains(wSaleFrag.Body.String(), `data-dialog-title="Registrar venda"`) {
		t.Fatalf("GET /sales/new HTMX fragment failed: %d", wSaleFrag.Code)
	}
	mKey := hiddenIdemKeyRe.FindStringSubmatch(wSaleFrag.Body.String())
	if len(mKey) != 2 {
		t.Fatal("GET /sales/new missing 32-hex idempotency_key")
	}
	month := time.Now().UTC().Format("2006-01")
	wSaleOK := webReq(h, "POST", "/sales", url.Values{
		"idempotency_key": {mKey[1]},
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"catalog_item_id": {strconv.FormatInt(svcID, 10)},
		"quantity":        {"1"},
		"discount":        {"0,00"},
		"installments":    {"1"},
		"filter_month":    {month},
	}, cOwner, true)
	if wSaleOK.Code != 200 || !strings.Contains(wSaleOK.Header().Get("HX-Trigger-After-Swap"), "closeOverlay") || !strings.Contains(wSaleOK.Body.String(), `id="billing-workspace"`) {
		t.Fatalf("HTMX sale create failed: code=%d", wSaleOK.Code)
	}
	var saleID, instID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM sales WHERE clinic_id=$1 LIMIT 1`, sumOwner.ClinicID).Scan(&saleID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM installments WHERE clinic_id=$1 AND sale_id=$2 LIMIT 1`, sumOwner.ClinicID, saleID).Scan(&instID); err != nil {
		t.Fatal(err)
	}
	wDet := webReq(h, "GET", "/sales/"+strconv.FormatInt(saleID, 10)+"/detail?month="+month, nil, cOwner, true)
	payKeyRe := regexp.MustCompile(`/installments/\d+/payments"[\s\S]*?name="idempotency_key"\s+value="([0-9a-f]{32})"`)
	mPay := payKeyRe.FindStringSubmatch(wDet.Body.String())
	if len(mPay) != 2 {
		t.Fatal("sale detail sheet missing payment idempotency_key")
	}
	// Partial payment refreshes sheet (with a FRESH key) + OOB #billing-summary and #sales-results.
	wPay := webReq(h, "POST", "/installments/"+strconv.FormatInt(instID, 10)+"/payments", url.Values{
		"idempotency_key": {mPay[1]},
		"sale_id":         {strconv.FormatInt(saleID, 10)},
		"amount":          {"100,00"},
		"method":          {"pix"},
		"filter_month":    {month},
	}, cOwner, true)
	payBody := wPay.Body.String()
	if wPay.Code != 200 || !strings.Contains(payBody, `id="billing-summary" hx-swap-oob="outerHTML"`) || !strings.Contains(payBody, `id="sales-results" hx-swap-oob="outerHTML"`) || !strings.Contains(payBody, "R$ 100,00") {
		t.Fatalf("HTMX payment missing OOB summary or updated balance: code=%d", wPay.Code)
	}
	mPay2 := payKeyRe.FindStringSubmatch(payBody)
	if len(mPay2) != 2 || mPay2[1] == mPay[1] {
		t.Fatalf("expected fresh payment idempotency_key after partial payment commit")
	}

	// --- ALERTS: HTMX resolve updates #alerts-panel + OOB #nav-alert-badge ---
	alStore := alerts.NewStore(db, time.Now)
	alertID, err := alStore.UpsertOpen(ctx, sumOwner.ClinicID, alerts.UpsertInput{
		RuleKey:       alerts.RuleReturnDue,
		OccurrenceKey: "client:d-test:1",
		EntityType:    "client",
		EntityID:      clientID,
		Reason:        "Retorno pendente",
	})
	if err != nil {
		t.Fatal(err)
	}
	wAlertRes := webReq(h, "POST", "/alerts/"+strconv.FormatInt(alertID, 10)+"/resolve", url.Values{
		"filter_status": {"open"},
	}, cOwner, true)
	alertBody := wAlertRes.Body.String()
	if wAlertRes.Code != 200 || !strings.Contains(alertBody, `id="nav-alert-badge" hx-swap-oob="outerHTML" hidden>0</span>`) || !strings.Contains(wAlertRes.Header().Get("HX-Trigger-After-Swap"), "showToast") {
		t.Fatalf("HTMX alert resolve did not update nav badge OOB: code=%d trig=%q", wAlertRes.Code, wAlertRes.Header().Get("HX-Trigger-After-Swap"))
	}
}
