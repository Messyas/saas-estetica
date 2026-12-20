package web

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func TestClientsMonthlyTrackingHTTPAndRoleGating(t *testing.T) {
	db, store, h, _ := openWebTestDBWithLogs(t, "studio_web_clients_track")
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
	cOp := loginCookie(t, h, "op@example.test", pass)

	catStore := catalog.NewStore(db)
	profID, _ := catStore.CreateProfessional(ctx, sumA.ClinicID, sumA.AccountID, "Dra. Ana", 0)
	svcID, _ := catStore.CreateItem(ctx, sumA.ClinicID, sumA.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Limpeza", PriceCents: 25000, DurationMinutes: 60,
	})
	clStore := clients.NewStore(db)
	clientID, _ := clStore.Create(ctx, sumA.ClinicID, sumA.AccountID, clients.Input{Name: "Maria Buyer"})
	now := time.Now().UTC()
	curMonth := now.Format("2006-01")
	futureMonth := now.AddDate(0, 2, 0).Format("2006-01")
	bStore := billing.NewStore(db, time.Now)
	if _, err := bStore.CreateAndConfirmSale(ctx, sumA.ClinicID, sumA.AccountID, billing.CreateSaleInput{
		ClientID: clientID, ProfessionalID: profID,
		Items:        []billing.SaleItemInput{{CatalogItemID: svcID, Quantity: 1}},
		Installments: 1, FirstDueOn: now.AddDate(0, 0, -2).Format("2006-01-02"), ConfirmedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	// Owner sees money columns and inadimplencia filter.
	ownResp := webReq(h, "GET", "/clients?month="+curMonth, nil, cA, false)
	if ownResp.Code != 200 {
		t.Fatalf("owner GET /clients expected 200, got %d", ownResp.Code)
	}
	ownBody := ownResp.Body.String()
	for _, want := range []string{"Maria Buyer", "R$ 250,00", "Inadimplência", "Acompanhamento mensal"} {
		if !strings.Contains(ownBody, want) {
			t.Fatalf("owner /clients missing %q", want)
		}
	}

	// Operator MUST NOT see monetary values or inadimplencia filter in /clients or /clients/{id}.
	opResp := webReq(h, "GET", "/clients?month="+curMonth, nil, cOp, false)
	if opResp.Code != 200 {
		t.Fatalf("operator GET /clients expected 200, got %d", opResp.Code)
	}
	opBody := opResp.Body.String()
	for _, forbidden := range []string{"R$ 250,00", "Inadimplência", "Saldo aberto"} {
		if strings.Contains(opBody, forbidden) {
			t.Fatalf("operator /clients leaked financial HTML %q", forbidden)
		}
	}
	if w := webReq(h, "GET", "/clients?overdue=overdue", nil, cOp, false); w.Code != 403 || w.Header().Get("X-Error-Code") != string(fault.CodeForbidden) {
		t.Fatalf("operator expected 403 on overdue filter, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	opDet := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10), nil, cOp, false)
	if opDet.Code != 200 || strings.Contains(opDet.Body.String(), "R$ 250,00") {
		t.Fatalf("operator client detail leaked sales: code=%d", opDet.Code)
	}
	ownDet := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10), nil, cA, false)
	if ownDet.Code != 200 || !strings.Contains(ownDet.Body.String(), "R$ 250,00") {
		t.Fatalf("owner client detail missing sales: code=%d", ownDet.Code)
	}

	// Future month hides realized figures.
	futResp := webReq(h, "GET", "/clients?month="+futureMonth, nil, cA, false)
	if futResp.Code != 200 || !strings.Contains(futResp.Body.String(), "Mês futuro selecionado") || strings.Contains(futResp.Body.String(), "R$ 250,00") {
		t.Fatalf("future month wrong: code=%d", futResp.Code)
	}

	// POST search filters without putting q in URL.
	search := webReq(h, "POST", "/clients/search", url.Values{
		"q":        {"Maria"},
		"month":    {curMonth},
		"activity": {"bought_without_come"},
	}, cA, false)
	if search.Code != 200 || !strings.Contains(search.Body.String(), "Maria Buyer") {
		t.Fatalf("POST search failed: code=%d", search.Code)
	}

	// Clinic B does not see Clinic A client.
	bResp := webReq(h, "GET", "/clients?month="+curMonth, nil, cB, false)
	if bResp.Code != 200 || strings.Contains(bResp.Body.String(), "Maria Buyer") {
		t.Fatalf("clinic B leaked clinic A client: code=%d", bResp.Code)
	}
}
