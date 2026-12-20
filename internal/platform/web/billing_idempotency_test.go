package web

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"testing"
	"time"

	"estetica/internal/identity"
)

var hiddenIdemKeyRe = regexp.MustCompile(`name="idempotency_key"\s+value="([0-9a-f]{32})"`)

func TestBillingFormsEmitAndEnforceIdempotencyKeys(t *testing.T) {
	db, store, h, _ := openWebTestDBWithLogs(t, "studio_web_billing_idem")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	today := time.Now().UTC().Format("2006-01-02")

	if err := store.Create(ctx, "Clínica Idem", "idem@example.test", pass); err != nil {
		t.Fatal(err)
	}
	c := loginCookie(t, h, "idem@example.test", pass)
	sum, err := store.Account(ctx, identity.Digest(c.Value))
	if err != nil {
		t.Fatal(err)
	}

	if w := webReq(h, "POST", "/catalog/professionals", url.Values{"name": {"Dra. Idem"}}, c, false); w.Code != 303 {
		t.Fatalf("create prof failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/catalog/items", url.Values{"kind": {"service"}, "name": {"Limpeza"}, "price": {"300,00"}, "duration_minutes": {"60"}}, c, false); w.Code != 303 {
		t.Fatalf("create service failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/clients", url.Values{"name": {"Cliente Idem"}, "phone": {"+5592999992222"}}, c, false); w.Code != 303 {
		t.Fatalf("create client failed: %d", w.Code)
	}

	var profID, svcID, clientID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM professionals WHERE clinic_id=$1 LIMIT 1`, sum.ClinicID).Scan(&profID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM catalog_items WHERE clinic_id=$1 LIMIT 1`, sum.ClinicID).Scan(&svcID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM clients WHERE clinic_id=$1 LIMIT 1`, sum.ClinicID).Scan(&clientID); err != nil {
		t.Fatal(err)
	}

	// Render /sales/new and verify hidden idempotency_key is emitted in the sale form.
	wPage := webReq(h, "GET", "/sales/new", nil, c, false)
	if wPage.Code != 200 {
		t.Fatalf("GET /sales/new failed: %d", wPage.Code)
	}
	m := hiddenIdemKeyRe.FindStringSubmatch(wPage.Body.String())
	if len(m) != 2 {
		t.Fatalf("expected /sales/new form to emit 32-hex idempotency_key")
	}
	saleKey := m[1]

	// Double-submit identical sale form -> exactly 1 sale created.
	saleForm := url.Values{
		"idempotency_key": {saleKey},
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"catalog_item_id": {strconv.FormatInt(svcID, 10)},
		"quantity":        {"1"},
		"discount":        {"0,00"},
		"installments":    {"2"},
		"first_due_on":    {today},
	}
	if w := webReq(h, "POST", "/sales", saleForm, c, false); w.Code != 303 {
		t.Fatalf("first POST /sales failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/sales", saleForm, c, false); w.Code != 303 {
		t.Fatalf("replay POST /sales failed: %d", w.Code)
	}
	var saleCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sales WHERE clinic_id=$1`, sum.ClinicID).Scan(&saleCount); err != nil || saleCount != 1 {
		t.Fatalf("expected exactly 1 sale after double-submit, got %d err=%v", saleCount, err)
	}

	// Reusing same key with modified discount -> 409 conflict.
	conflictForm := url.Values{}
	for k, v := range saleForm {
		conflictForm[k] = append([]string(nil), v...)
	}
	conflictForm.Set("discount", "10,00")
	if w := webReq(h, "POST", "/sales", conflictForm, c, false); w.Code != 409 {
		t.Fatalf("expected 409 IDEMPOTENCY_CONFLICT on mutated sale payload, got %d", w.Code)
	}

	var saleID, instID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM sales WHERE clinic_id=$1 LIMIT 1`, sum.ClinicID).Scan(&saleID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM installments WHERE clinic_id=$1 AND sale_id=$2 ORDER BY sequence_no LIMIT 1`, sum.ClinicID, saleID).Scan(&instID); err != nil {
		t.Fatal(err)
	}

	// Render /sales/{id} and verify both payment and adjustment forms emit distinct keys.
	wDet := webReq(h, "GET", "/sales/"+strconv.FormatInt(saleID, 10), nil, c, false)
	if wDet.Code != 200 {
		t.Fatalf("GET /sales/{id} failed: %d", wDet.Code)
	}
	allKeys := hiddenIdemKeyRe.FindAllStringSubmatch(wDet.Body.String(), -1)
	if len(allKeys) < 3 {
		t.Fatalf("expected at least 3 idempotency keys on sale detail (2 installments + 1 adjustment), got %d", len(allKeys))
	}
	payKey := allKeys[0][1]
	adjKey := allKeys[len(allKeys)-1][1]

	payForm := url.Values{
		"idempotency_key": {payKey},
		"amount":          {"100,00"},
		"method":          {"pix"},
	}
	if w := webReq(h, "POST", "/installments/"+strconv.FormatInt(instID, 10)+"/payments", payForm, c, false); w.Code != 303 {
		t.Fatalf("first payment failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/installments/"+strconv.FormatInt(instID, 10)+"/payments", payForm, c, false); w.Code != 303 {
		t.Fatalf("replay payment failed: %d", w.Code)
	}
	var payCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM payments WHERE clinic_id=$1`, sum.ClinicID).Scan(&payCount); err != nil || payCount != 1 {
		t.Fatalf("expected 1 payment after double-submit, got %d err=%v", payCount, err)
	}

	adjForm := url.Values{
		"idempotency_key": {adjKey},
		"amount":          {"50,00"},
		"reason":          {"Desistência parcial"},
	}
	if w := webReq(h, "POST", "/sales/"+strconv.FormatInt(saleID, 10)+"/adjustments", adjForm, c, false); w.Code != 303 {
		t.Fatalf("first adjustment failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/sales/"+strconv.FormatInt(saleID, 10)+"/adjustments", adjForm, c, false); w.Code != 303 {
		t.Fatalf("replay adjustment failed: %d", w.Code)
	}
	var adjCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM financial_adjustments WHERE clinic_id=$1 AND kind='return'`, sum.ClinicID).Scan(&adjCount); err != nil || adjCount != 1 {
		t.Fatalf("expected 1 return adjustment after double-submit, got %d err=%v", adjCount, err)
	}

	// Missing or invalid (non-32-hex) idempotency_key MUST be rejected with 400 before writing.
	for _, badKey := range []string{"", "short", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz", "0123456789abcdef0123456789abcde"} {
		badSale := url.Values{
			"idempotency_key": {badKey},
			"client_id":       {strconv.FormatInt(clientID, 10)},
			"professional_id": {strconv.FormatInt(profID, 10)},
			"catalog_item_id": {strconv.FormatInt(svcID, 10)},
		}
		if w := webReq(h, "POST", "/sales", badSale, c, false); w.Code != 400 {
			t.Fatalf("POST /sales with bad key %q: expected 400, got %d", badKey, w.Code)
		}
		if w := webReq(h, "POST", "/installments/"+strconv.FormatInt(instID, 10)+"/payments", url.Values{"idempotency_key": {badKey}, "amount": {"10,00"}, "method": {"pix"}}, c, false); w.Code != 400 {
			t.Fatalf("POST payment with bad key %q: expected 400, got %d", badKey, w.Code)
		}
		if w := webReq(h, "POST", "/sales/"+strconv.FormatInt(saleID, 10)+"/adjustments", url.Values{"idempotency_key": {badKey}, "amount": {"10,00"}}, c, false); w.Code != 400 {
			t.Fatalf("POST adjustment with bad key %q: expected 400, got %d", badKey, w.Code)
		}
		if w := webReq(h, "POST", "/packages/1/consume", url.Values{"idempotency_key": {badKey}}, c, false); w.Code != 400 {
			t.Fatalf("POST package consume with bad key %q: expected 400, got %d", badKey, w.Code)
		}
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sales WHERE clinic_id=$1`, sum.ClinicID).Scan(&saleCount); err != nil || saleCount != 1 {
		t.Fatalf("invalid keys must not create sales: count=%d err=%v", saleCount, err)
	}
}
