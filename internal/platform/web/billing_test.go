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
