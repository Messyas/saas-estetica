package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
)

func TestPaymentsHTTPAuthorizationAndBoundaries(t *testing.T) {
	keyBytes := make([]byte, 32)
	if _, err := rand.Read(keyBytes); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PAYMENTS_KEY", hex.EncodeToString(keyBytes))
	t.Setenv("APP_ENV", "production")

	db, store, _ := openWebTestDB(t, "studio_web_payments_auth")
	h := New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)), false)

	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := store.Create(ctx, "Clínica Pagamentos", "owner-pay@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner-pay@example.test", pass)
	sumOwner, err := store.Account(ctx, identity.Digest(cOwner.Value))
	if err != nil {
		t.Fatal(err)
	}

	// Operator without finance role cannot open /settings/payments or create charges.
	if _, err := store.CreateMember(ctx, sumOwner.ClinicID, sumOwner.AccountID, "op-pay@example.test", pass, identity.Roles{Operator: true}); err != nil {
		t.Fatal(err)
	}
	cOp := loginCookie(t, h, "op-pay@example.test", pass)

	if w := webReq(h, "GET", "/settings/payments", nil, cOp, false); w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for operator on /settings/payments, got %d", w.Code)
	}

	// Owner can open /settings/payments as full page or HTMX modal fragment.
	if w := webReq(h, "GET", "/settings/payments", nil, cOwner, false); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<!doctype html>") {
		t.Fatalf("expected 200 full page for owner on /settings/payments, got %d", w.Code)
	}
	wModal := webReq(h, "GET", "/settings/payments", nil, cOwner, true)
	if wModal.Code != http.StatusOK || strings.Contains(wModal.Body.String(), "<!doctype html>") || !strings.Contains(wModal.Body.String(), `data-dialog-title="Pagamentos online"`) || !strings.Contains(wModal.Body.String(), "choice-card") {
		t.Fatalf("expected HTMX modal fragment for /settings/payments, got %d", wModal.Code)
	}

	// HTMX invalid POST returns 400 + X-Error-Fragment without closing dialog.
	wBad := webReq(h, "POST", "/settings/payments", url.Values{
		"provider":       {"infinitepay"},
		"account_handle": {"x"},
	}, cOwner, true)
	if wBad.Code != http.StatusBadRequest || wBad.Header().Get("X-Error-Fragment") != "1" {
		t.Fatalf("expected 400 X-Error-Fragment for invalid modal save, got %d xErr=%q", wBad.Code, wBad.Header().Get("X-Error-Fragment"))
	}

	// HTMX valid POST returns HX-Trigger-After-Swap closing dialog with toast.
	wSave := webReq(h, "POST", "/settings/payments", url.Values{
		"provider":       {"infinitepay"},
		"account_handle": {"clinica-modal"},
		"methods":        {"pix_and_card"},
		"active":         {"1"},
	}, cOwner, true)
	if wSave.Code != http.StatusOK || !strings.Contains(wSave.Header().Get("HX-Trigger-After-Swap"), "closeOverlay") {
		t.Fatalf("expected 200 with HX-Trigger-After-Swap closeOverlay, got %d hdr=%q", wSave.Code, wSave.Header().Get("HX-Trigger-After-Swap"))
	}

	// Owner without idempotency_key is rejected with 400.
	if w := webReq(h, "POST", "/installments/1/charges", url.Values{"sale_id": {"1"}}, cOwner, false); w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without idempotency_key, got %d", w.Code)
	}

	// Fake checkout simulator must be 404 outside APP_ENV=local.
	req := httptest.NewRequest(http.MethodGet, "/dev/fake-checkout/cl1-abc", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for fake checkout in production, got %d", rec.Code)
	}

	// Webhook with unknown charge/token returns 404 without auth.
	req = httptest.NewRequest(http.MethodPost, "/webhooks/payments/infinitepay/999999/badtoken", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for invalid webhook, got %d", rec.Code)
	}
}

func TestFakeCheckoutLocalEndToEnd(t *testing.T) {
	keyBytes := make([]byte, 32)
	if _, err := rand.Read(keyBytes); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PAYMENTS_KEY", hex.EncodeToString(keyBytes))
	t.Setenv("APP_ENV", "local")
	t.Setenv("APP_URL", "http://localhost:8080")

	db, store, _ := openWebTestDB(t, "studio_web_payments_fake_e2e")
	h := New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)), false)

	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := store.Create(ctx, "Estúdio E2E Pix", "owner-e2e@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner-e2e@example.test", pass)
	sumOwner, err := store.Account(ctx, identity.Digest(cOwner.Value))
	if err != nil {
		t.Fatal(err)
	}

	// Save fake provider in /settings/payments.
	wSave := webReq(h, "POST", "/settings/payments", url.Values{
		"provider":       {"fake"},
		"account_handle": {"estudio-local"},
		"methods":        {"pix_and_card"},
		"active":         {"1"},
	}, cOwner, false)
	if wSave.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 saving fake provider, got %d: %s", wSave.Code, wSave.Body.String())
	}

	// Seed catalog, client, and confirmed sale.
	catStore := catalog.NewStore(db)
	profID, err := catStore.CreateProfessional(ctx, sumOwner.ClinicID, sumOwner.AccountID, "Dra. Bia", 0)
	if err != nil {
		t.Fatal(err)
	}
	svcID, err := catStore.CreateItem(ctx, sumOwner.ClinicID, sumOwner.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Peeling", PriceCents: 18000, DurationMinutes: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	const clientName = "Cliente Privada E2E"
	clientID, err := clients.NewStore(db).Create(ctx, sumOwner.ClinicID, sumOwner.AccountID, clients.Input{
		Name: clientName, Phone: "+5592999991234",
	})
	if err != nil {
		t.Fatal(err)
	}
	billStore := billing.NewStore(db, time.Now)
	saleID, err := billStore.CreateAndConfirmSale(ctx, sumOwner.ClinicID, sumOwner.AccountID, billing.CreateSaleInput{
		ClientID:       clientID,
		ProfessionalID: profID,
		Items:          []billing.SaleItemInput{{CatalogItemID: svcID, Quantity: 1}},
		Installments:   1,
		FirstDueOn:     time.Now().Format("2006-01-02"),
		IdempotencyKey: "e2e-sale-key-0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	det, err := billStore.GetDetail(ctx, sumOwner.ClinicID, saleID)
	if err != nil {
		t.Fatal(err)
	}
	instID := det.Installments[0].ID

	// Generate online charge via POST /installments/{id}/charges.
	idemKey, err := newIdempotencyKey()
	if err != nil {
		t.Fatal(err)
	}
	wCharge := webReq(h, "POST", "/installments/"+strconv.FormatInt(instID, 10)+"/charges", url.Values{
		"idempotency_key": {idemKey},
		"sale_id":         {strconv.FormatInt(saleID, 10)},
	}, cOwner, false)
	if wCharge.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 creating charge, got %d: %s", wCharge.Code, wCharge.Body.String())
	}

	// Read order_nsu from the rendered sale detail page.
	var orderNSU string
	var chargeID int64
	if err := db.QueryRowContext(ctx, `SELECT id, order_nsu FROM payment_charges WHERE clinic_id=$1 AND installment_id=$2`, sumOwner.ClinicID, instID).Scan(&chargeID, &orderNSU); err != nil {
		t.Fatal(err)
	}

	// Simulate Pix payment on the local fake checkout page.
	wPay := webReq(h, "POST", "/dev/fake-checkout/"+orderNSU, url.Values{"method": {"pix"}}, nil, false)
	if wPay.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 from fake checkout, got %d: %s", wPay.Code, wPay.Body.String())
	}
	wantLoc := "/payments/return/" + strconv.FormatInt(chargeID, 10)
	if loc := wPay.Header().Get("Location"); loc != wantLoc {
		t.Fatalf("expected redirect to %q, got %q", wantLoc, loc)
	}

	// Public return page confirms payment WITHOUT leaking client PII.
	wRet := webReq(h, "GET", wantLoc, nil, nil, false)
	retBody := wRet.Body.String()
	if wRet.Code != http.StatusOK || !strings.Contains(retBody, "Pago online") {
		t.Fatalf("expected confirmed return page, got %d", wRet.Code)
	}
	if strings.Contains(retBody, clientName) {
		t.Fatalf("public return page leaked client name")
	}

	// Installment is settled in billing with 1 pix payment.
	after, err := billStore.GetDetail(ctx, sumOwner.ClinicID, saleID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Payments) != 1 || after.Payments[0].Method != "pix" || after.Installments[0].OpenCents() != 0 {
		t.Fatalf("expected installment settled via 1 pix payment, got payments=%+v open=%d", after.Payments, after.Installments[0].OpenCents())
	}
}

func TestStaticPixQRCodeAndAsaasSettingsHTTP(t *testing.T) {
	keyBytes := make([]byte, 32)
	if _, err := rand.Read(keyBytes); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PAYMENTS_KEY", hex.EncodeToString(keyBytes))
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_URL", "https://estudio.example")

	db, store, _ := openWebTestDB(t, "studio_web_payments_v2")
	h := New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)), false)

	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := store.Create(ctx, "Estúdio Aurora", "owner-v2@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner-v2@example.test", pass)
	sumOwner, err := store.Account(ctx, identity.Digest(cOwner.Value))
	if err != nil {
		t.Fatal(err)
	}

	// Save static Pix provider without API key.
	if w := webReq(h, "POST", "/settings/payments", url.Values{
		"provider":       {"pix_static"},
		"account_handle": {"clinica@exemplo.com.br"},
		"merchant_name":  {"Estúdio Aurora"},
		"merchant_city":  {"São Paulo"},
		"methods":        {"pix_only"},
		"active":         {"1"},
	}, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("save pix_static: %d %s", w.Code, w.Body.String())
	}

	profID, _ := catalog.NewStore(db).CreateProfessional(ctx, sumOwner.ClinicID, sumOwner.AccountID, "Dra. Bia", 0)
	svcID, _ := catalog.NewStore(db).CreateItem(ctx, sumOwner.ClinicID, sumOwner.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Limpeza", PriceCents: 12000, DurationMinutes: 50,
	})
	const clientName = "Cliente Sigilosa Pix"
	clientID, _ := clients.NewStore(db).Create(ctx, sumOwner.ClinicID, sumOwner.AccountID, clients.Input{
		Name: clientName, Phone: "+5511999990000",
	})
	billStore := billing.NewStore(db, time.Now)
	saleID, err := billStore.CreateAndConfirmSale(ctx, sumOwner.ClinicID, sumOwner.AccountID, billing.CreateSaleInput{
		ClientID: clientID, ProfessionalID: profID,
		Items:        []billing.SaleItemInput{{CatalogItemID: svcID, Quantity: 1}},
		Installments: 1, FirstDueOn: time.Now().Format("2006-01-02"), IdempotencyKey: "pix-static-sale-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	det, _ := billStore.GetDetail(ctx, sumOwner.ClinicID, saleID)
	instID := det.Installments[0].ID
	idemKey, _ := newIdempotencyKey()
	if w := webReq(h, "POST", "/installments/"+strconv.FormatInt(instID, 10)+"/charges", url.Values{
		"idempotency_key": {idemKey}, "sale_id": {strconv.FormatInt(saleID, 10)},
	}, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("create static pix charge: %d %s", w.Code, w.Body.String())
	}

	var chargeID int64
	var pixEMV string
	if err := db.QueryRowContext(ctx, `SELECT id, pix_emv FROM payment_charges WHERE clinic_id=$1 AND installment_id=$2`, sumOwner.ClinicID, instID).Scan(&chargeID, &pixEMV); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pixEMV, "000201") || !strings.Contains(pixEMV, "clinica@exemplo.com.br") {
		t.Fatalf("unexpected pix_emv: %q", pixEMV)
	}

	// QR code endpoint returns valid PNG.
	wQR := webReq(h, "GET", "/payments/charges/"+strconv.FormatInt(chargeID, 10)+"/qr.png", nil, nil, false)
	if wQR.Code != http.StatusOK || wQR.Header().Get("Content-Type") != "image/png" || len(wQR.Body.Bytes()) < 100 {
		t.Fatalf("expected valid PNG QR code, got code=%d ct=%q len=%d", wQR.Code, wQR.Header().Get("Content-Type"), len(wQR.Body.Bytes()))
	}

	// Public return page displays QR + Copy Pix without leaking client PII.
	wRet := webReq(h, "GET", "/payments/return/"+strconv.FormatInt(chargeID, 10), nil, nil, false)
	retBody := wRet.Body.String()
	if wRet.Code != http.StatusOK || !strings.Contains(retBody, "/qr.png") || !strings.Contains(retBody, "Copiar código Pix") {
		t.Fatalf("expected QR + Copy Pix on return page, got %d", wRet.Code)
	}
	if strings.Contains(retBody, clientName) {
		t.Fatal("return page leaked client name")
	}

	// Save Asaas sandbox provider and confirm API key is redacted in rendered form.
	const asaasSecret = "$aact_very_secret_key_9988"
	if w := webReq(h, "POST", "/settings/payments", url.Values{
		"provider":       {"asaas"},
		"account_handle": {"estudio-asaas"},
		"api_key":        {asaasSecret},
		"sandbox":        {"1"},
		"methods":        {"pix_and_card"},
		"active":         {"1"},
	}, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("save asaas sandbox: %d %s", w.Code, w.Body.String())
	}
	wSet := webReq(h, "GET", "/settings/payments", nil, cOwner, true)
	setBody := wSet.Body.String()
	if wSet.Code != http.StatusOK || !strings.Contains(setBody, "9988") || strings.Contains(setBody, asaasSecret) {
		t.Fatalf("expected Asaas hint saved without leaking plaintext key, got %d", wSet.Code)
	}
}
