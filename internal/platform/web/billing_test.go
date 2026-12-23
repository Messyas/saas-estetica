package web

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func TestBillingHTTPFlowsRoleAndClinicIsolation(t *testing.T) {
	db, store, h, _ := openWebTestDBWithLogs(t, "studio_web_billing")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"

	if err := store.Create(ctx, "Clínica Igual", "ownerA@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, "Clínica Igual", "ownerB@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cA := loginCookie(t, h, "ownerA@example.test", pass)
	cB := loginCookie(t, h, "ownerB@example.test", pass)
	sumA, _ := store.Account(ctx, identity.Digest(cA.Value))

	if _, err := store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "op@example.test", pass, identity.Roles{Operator: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "fin@example.test", pass, identity.Roles{Finance: true}); err != nil {
		t.Fatal(err)
	}
	cOp := loginCookie(t, h, "op@example.test", pass)
	cFin := loginCookie(t, h, "fin@example.test", pass)

	catStore := catalog.NewStore(db)
	profID, _ := catStore.CreateProfessional(ctx, sumA.ClinicID, sumA.AccountID, "Dra. Bia", 0)
	pkgID, _ := catStore.CreateItem(ctx, sumA.ClinicID, sumA.AccountID, catalog.ItemInput{
		Kind: catalog.KindPackage, Name: "Pacote 1 Sessão", PriceCents: 60000, SessionCount: 1,
	})
	clStore := clients.NewStore(db)
	clientID, _ := clStore.Create(ctx, sumA.ClinicID, sumA.AccountID, clients.Input{Name: "Clara <script>x</script>"})

	// Operator must NOT see /billing link and gets 403 on GET /billing and POST /sales.
	opHome := webReq(h, "GET", "/", nil, cOp, false)
	if strings.Contains(opHome.Body.String(), `href="/billing"`) {
		t.Fatal("operator must not see /billing link in navigation")
	}
	if w := webReq(h, "GET", "/billing", nil, cOp, false); w.Code != 403 || w.Header().Get("X-Error-Code") != string(fault.CodeForbidden) {
		t.Fatalf("operator expected 403 FORBIDDEN on /billing, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
	if w := webReq(h, "GET", "/billing", nil, cOp, true); w.Code != 403 {
		t.Fatalf("operator HTMX expected 403 on /billing, got %d", w.Code)
	}

	// Owner and finance can view /billing.
	for name, ck := range map[string]*http.Cookie{"owner": cA, "finance": cFin} {
		w := webReq(h, "GET", "/billing", nil, ck, false)
		if w.Code != 200 {
			t.Fatalf("%s GET /billing expected 200, got %d", name, w.Code)
		}
	}

	// Finance creates R$ 600 package sale in 3 installments.
	saleForm := url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"catalog_item_id": {strconv.FormatInt(pkgID, 10)},
		"quantity":        {"1"},
		"discount":        {"0,00"},
		"installments":    {"3"},
		"first_due_on":    {"2026-12-20"},
		"idempotency_key": {"11111111111111111111111111111111"},
	}
	if w := webReq(h, "POST", "/sales", saleForm, cOp, false); w.Code != 403 {
		t.Fatalf("operator expected 403 on POST /sales, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/sales", saleForm, cFin, false); w.Code != 303 {
		t.Fatalf("finance expected 303 creating sale, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	var saleID, inst1ID, entID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM sales WHERE clinic_id=$1 LIMIT 1", sumA.ClinicID).Scan(&saleID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT id FROM installments WHERE clinic_id=$1 AND sale_id=$2 AND sequence_no=1", sumA.ClinicID, saleID).Scan(&inst1ID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT id FROM package_entitlements WHERE clinic_id=$1 AND sale_id=$2 LIMIT 1", sumA.ClinicID, saleID).Scan(&entID); err != nil {
		t.Fatal(err)
	}

	// Record R$ 200 payment on 1st installment.
	payForm := url.Values{"amount": {"200,00"}, "method": {"pix"}, "idempotency_key": {"22222222222222222222222222222222"}}
	if w := webReq(h, "POST", "/installments/"+strconv.FormatInt(inst1ID, 10)+"/payments", payForm, cB, false); w.Code != 404 {
		t.Fatalf("expected 404 cross-clinic payment, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/installments/"+strconv.FormatInt(inst1ID, 10)+"/payments", payForm, cOp, false); w.Code != 403 {
		t.Fatalf("expected 403 operator payment, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/installments/"+strconv.FormatInt(inst1ID, 10)+"/payments", payForm, cFin, false); w.Code != 303 {
		t.Fatalf("expected 303 recording payment, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	// Verify /billing displays R$ 600,00 / R$ 200,00 / R$ 400,00 and escapes XSS.
	billW := webReq(h, "GET", "/billing", nil, cA, false)
	body := billW.Body.String()
	if billW.Code != 200 || !strings.Contains(body, "R$ 600,00") || !strings.Contains(body, "R$ 200,00") || !strings.Contains(body, "R$ 400,00") {
		t.Fatalf("expected R$ 600/200/400 on /billing, status=%d", billW.Code)
	}
	if strings.Contains(body, "<script>x</script>") || !strings.Contains(body, "Clara &lt;script&gt;x&lt;/script&gt;") {
		t.Fatal("XSS not escaped on /billing")
	}

	// Lazy detail fragment vs full page vs cross-clinic 404 vs operator 403.
	sIDStr := strconv.FormatInt(saleID, 10)
	if w := webReq(h, "GET", "/sales/"+sIDStr+"/detail", nil, cOp, true); w.Code != 403 {
		t.Fatalf("operator expected 403 on sale detail fragment, got %d", w.Code)
	}
	if w := webReq(h, "GET", "/sales/"+sIDStr+"/detail", nil, cB, true); w.Code != 404 {
		t.Fatalf("clinic B expected 404 on foreign sale detail, got %d", w.Code)
	}
	fragW := webReq(h, "GET", "/sales/"+sIDStr+"/detail", nil, cFin, true)
	if fragW.Code != 200 || strings.Contains(fragW.Body.String(), `id="shell"`) || !strings.Contains(fragW.Body.String(), "R$ 600,00") {
		t.Fatalf("expected sale detail fragment, status=%d", fragW.Code)
	}
	fullW := webReq(h, "GET", "/sales/"+sIDStr, nil, cA, false)
	if fullW.Code != 200 || strings.Count(fullW.Body.String(), `id="shell"`) != 1 {
		t.Fatalf("expected full sale detail page, status=%d", fullW.Code)
	}

	// Package consume: finance forbidden, foreign clinic 404, operator succeeds once then 409.
	entStr := strconv.FormatInt(entID, 10)
	if w := webReq(h, "POST", "/packages/"+entStr+"/consume", url.Values{"idempotency_key": {"33333333333333333333333333333333"}}, cFin, false); w.Code != 403 {
		t.Fatalf("finance expected 403 consuming package, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/packages/"+entStr+"/consume", url.Values{"idempotency_key": {"33333333333333333333333333333333"}}, cB, false); w.Code != 404 {
		t.Fatalf("clinic B expected 404 consuming foreign package, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/packages/"+entStr+"/consume", url.Values{"idempotency_key": {"33333333333333333333333333333333"}}, cOp, false); w.Code != 303 {
		t.Fatalf("operator expected 303 consuming package, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
	for _, key := range []string{strings.Repeat("3", 32), strings.Repeat("5", 32)} {
		w := webReq(h, "POST", "/packages/"+entStr+"/consume", url.Values{"idempotency_key": {key}, "sale_id": {sIDStr}}, cOp, true)
		if strings.Contains(w.Body.String(), "R$") || strings.Contains(w.Body.String(), "sale-detail") {
			t.Fatal("financial fragment returned to operator")
		}
	}
	if w := webReq(h, "POST", "/packages/"+entStr+"/consume", url.Values{"idempotency_key": {"44444444444444444444444444444444"}}, cA, false); w.Code != 409 || w.Header().Get("X-Error-Code") != string(fault.CodeInsufficientCredits) {
		t.Fatalf("expected 409 INSUFFICIENT_CREDITS on empty package, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	// Cross-clinic adjustment rejected 404.
	if w := webReq(h, "POST", "/sales/"+sIDStr+"/adjustments", url.Values{"amount": {"50,00"}, "reason": {"Teste"}, "idempotency_key": {"55555555555555555555555555555555"}}, cB, false); w.Code != 404 {
		t.Fatalf("clinic B expected 404 on foreign sale adjustment, got %d", w.Code)
	}
}

func TestSaleCreateFormPaidNowFiadoPercentAndStatusBadge(t *testing.T) {
	db, store, h, _ := openWebTestDBWithLogs(t, "studio_web_billing_paidnow")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"

	if err := store.Create(ctx, "Clínica Venda", "owner@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner@example.test", pass)
	sum, _ := store.Account(ctx, identity.Digest(cOwner.Value))

	catStore := catalog.NewStore(db)
	profID, _ := catStore.CreateProfessional(ctx, sum.ClinicID, sum.AccountID, "Dra. Bia", 0)
	itemID, _ := catStore.CreateItem(ctx, sum.ClinicID, sum.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Limpeza Profunda", PriceCents: 20000, DurationMinutes: 60,
	})
	clStore := clients.NewStore(db)
	clientID, _ := clStore.Create(ctx, sum.ClinicID, sum.AccountID, clients.Input{Name: "Marina Souza"})

	// 1. GET /sales/new (HTMX) renders full-width catalog item, discount toggle, payment timing & card options.
	newW := webReq(h, "GET", "/sales/new", nil, cOwner, true)
	if newW.Code != 200 {
		t.Fatalf("GET /sales/new expected 200, got %d", newW.Code)
	}
	formHTML := newW.Body.String()
	for _, want := range []string{
		`id="sale-item"`,
		`name="discount_kind" value="amount"`,
		`name="discount_kind" value="percent"`,
		`name="payment_timing" value="paid_now"`,
		`name="payment_timing" value="credit"`,
		`value="debit_card"`,
		`Cartão de débito`,
		`value="credit_card"`,
		`Cartão de crédito`,
	} {
		if !strings.Contains(formHTML, want) {
			t.Fatalf("GET /sales/new missing %q", want)
		}
	}
	// Catalog item select must appear before the Profissional/Quantidade form-grid.
	itemIdx := strings.Index(formHTML, `id="sale-item"`)
	profIdx := strings.Index(formHTML, `id="sale-prof"`)
	if itemIdx < 0 || profIdx < 0 || itemIdx >= profIdx {
		t.Fatalf("expected catalog item (%d) on its own row before professional (%d)", itemIdx, profIdx)
	}

	// 2. Invalid percent discount returns 400 error fragment keeping form values.
	for _, badPct := range []string{"150", "abc"} {
		badForm := url.Values{
			"client_id":       {strconv.FormatInt(clientID, 10)},
			"professional_id": {strconv.FormatInt(profID, 10)},
			"catalog_item_id": {strconv.FormatInt(itemID, 10)},
			"quantity":        {"1"},
			"discount_kind":   {"percent"},
			"discount":        {badPct},
			"payment_timing":  {"paid_now"},
			"payment_method":  {"credit_card"},
			"idempotency_key": {"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		}
		bw := webReq(h, "POST", "/sales", badForm, cOwner, true)
		if bw.Code != 400 || bw.Header().Get("X-Error-Fragment") != "1" {
			t.Fatalf("percent=%q expected 400 error fragment, got %d", badPct, bw.Code)
		}
		bBody := bw.Body.String()
		if !strings.Contains(bBody, `value="`+badPct+`"`) || !strings.Contains(bBody, `value="percent" checked`) {
			t.Fatalf("percent=%q error fragment did not preserve submitted values", badPct)
		}
	}

	// 3. Paid-now sale with 10% discount and credit_card settles atomically in 1 installment even if installments=3 is posted.
	paidForm := url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"catalog_item_id": {strconv.FormatInt(itemID, 10)},
		"quantity":        {"1"},
		"discount_kind":   {"percent"},
		"discount":        {"10"},
		"payment_timing":  {"paid_now"},
		"payment_method":  {"credit_card"},
		"installments":    {"3"},
		"idempotency_key": {"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},
	}
	pw := webReq(h, "POST", "/sales", paidForm, cOwner, true)
	if pw.Code != 200 {
		t.Fatalf("paid_now POST /sales expected 200, got %d %s", pw.Code, pw.Header().Get("X-Error-Code"))
	}
	pwBody := pw.Body.String()
	if !strings.Contains(pwBody, "R$ 180,00") || !strings.Contains(pwBody, "Quitada") || !strings.Contains(pwBody, "Cartão de crédito") {
		t.Fatalf("expected R$ 180,00, Quitada and Cartão de crédito in billing workspace")
	}

	var paidInstCount int
	var paidAmt, paidCents int64
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(amount_cents),0), COALESCE(SUM(paid_cents),0)
		FROM installments WHERE clinic_id=$1`, sum.ClinicID).Scan(&paidInstCount, &paidAmt, &paidCents); err != nil {
		t.Fatal(err)
	}
	if paidInstCount != 1 || paidAmt != 18000 || paidCents != 18000 {
		t.Fatalf("paid_now must create 1 fully settled installment of 18000, got count=%d amt=%d paid=%d", paidInstCount, paidAmt, paidCents)
	}

	// Idempotency replay with different payment method or timing returns 409 IDEMPOTENCY_CONFLICT.
	conflictMethod := url.Values{}
	for k, v := range paidForm {
		conflictMethod[k] = append([]string(nil), v...)
	}
	conflictMethod.Set("payment_method", "pix")
	if cw := webReq(h, "POST", "/sales", conflictMethod, cOwner, true); cw.Code != 409 || cw.Header().Get("X-Error-Code") != string(fault.CodeIdempotencyConflict) {
		t.Fatalf("expected 409 IDEMPOTENCY_CONFLICT on method change, got %d %s", cw.Code, cw.Header().Get("X-Error-Code"))
	}
	conflictTiming := url.Values{}
	for k, v := range paidForm {
		conflictTiming[k] = append([]string(nil), v...)
	}
	conflictTiming.Set("payment_timing", "credit")
	if cw := webReq(h, "POST", "/sales", conflictTiming, cOwner, true); cw.Code != 409 || cw.Header().Get("X-Error-Code") != string(fault.CodeIdempotencyConflict) {
		t.Fatalf("expected 409 IDEMPOTENCY_CONFLICT on timing change, got %d %s", cw.Code, cw.Header().Get("X-Error-Code"))
	}

	// 4. Open fiado sale shows "Em aberto".
	openForm := url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"catalog_item_id": {strconv.FormatInt(itemID, 10)},
		"quantity":        {"1"},
		"discount_kind":   {"amount"},
		"discount":        {"0,00"},
		"payment_timing":  {"credit"},
		"installments":    {"2"},
		"first_due_on":    {"2027-06-15"},
		"idempotency_key": {"cccccccccccccccccccccccccccccccc"},
	}
	ow := webReq(h, "POST", "/sales", openForm, cOwner, true)
	if ow.Code != 200 || !strings.Contains(ow.Body.String(), "Em aberto") {
		t.Fatalf("expected 200 with Em aberto badge, got %d", ow.Code)
	}

	// 5. Partial payment with debit_card on a fiado sale shows "Parcial" and "Cartão de débito".
	partialKey := "dddddddddddddddddddddddddddddddd"
	partialForm := url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"catalog_item_id": {strconv.FormatInt(itemID, 10)},
		"quantity":        {"1"},
		"discount_kind":   {"amount"},
		"discount":        {"0,00"},
		"payment_timing":  {"credit"},
		"installments":    {"2"},
		"first_due_on":    {"2027-07-15"},
		"idempotency_key": {partialKey},
	}
	if w := webReq(h, "POST", "/sales", partialForm, cOwner, false); w.Code != 303 {
		t.Fatalf("partial sale expected 303, got %d", w.Code)
	}
	var partialSaleID, partialInstID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM sales WHERE clinic_id=$1 ORDER BY id DESC LIMIT 1", sum.ClinicID).Scan(&partialSaleID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT id FROM installments WHERE clinic_id=$1 AND sale_id=$2 AND sequence_no=1", sum.ClinicID, partialSaleID).Scan(&partialInstID); err != nil {
		t.Fatal(err)
	}
	payW := webReq(h, "POST", "/installments/"+strconv.FormatInt(partialInstID, 10)+"/payments", url.Values{
		"amount":          {"100,00"},
		"method":          {"debit_card"},
		"idempotency_key": {"eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"},
	}, cOwner, false)
	if payW.Code != 303 {
		t.Fatalf("debit_card payment expected 303, got %d %s", payW.Code, payW.Header().Get("X-Error-Code"))
	}

	// 6. Overdue fiado sale shows "Vencida".
	overdueForm := url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"catalog_item_id": {strconv.FormatInt(itemID, 10)},
		"quantity":        {"1"},
		"discount_kind":   {"amount"},
		"discount":        {"0,00"},
		"payment_timing":  {"credit"},
		"installments":    {"1"},
		"first_due_on":    {"2026-01-01"},
		"idempotency_key": {"ffffffffffffffffffffffffffffffff"},
	}
	if w := webReq(h, "POST", "/sales", overdueForm, cOwner, false); w.Code != 303 {
		t.Fatalf("overdue sale expected 303, got %d", w.Code)
	}

	// 7. Full /billing page shows all 4 statuses and both card labels.
	listW := webReq(h, "GET", "/billing", nil, cOwner, false)
	if listW.Code != 200 {
		t.Fatalf("GET /billing expected 200, got %d", listW.Code)
	}
	listBody := listW.Body.String()
	for _, want := range []string{"Quitada", "Parcial", "Em aberto", "Vencida", "Cartão de crédito", "Cartão de débito"} {
		if !strings.Contains(listBody, want) {
			t.Fatalf("GET /billing missing %q", want)
		}
	}
}
