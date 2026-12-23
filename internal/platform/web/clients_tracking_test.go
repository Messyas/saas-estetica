package web

import (
	"context"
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
	"estetica/internal/platform/fault"
)

func TestClientsMonthlyTrackingHTTPAndRoleGating(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("CARE_LOCAL_MEMBERS", "1:1")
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
	clientID, _ := clStore.Create(ctx, sumA.ClinicID, sumA.AccountID, clients.Input{Name: "Maria Buyer", ReturnDueOn: "2020-01-01"})
	loc, err := time.LoadLocation(sumA.Timezone)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(loc)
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
	if ownDet.Code != 200 || !strings.Contains(ownDet.Body.String(), "R$ 250,00") || strings.Contains(ownDet.Body.String(), "Vendas recentes") || !strings.Contains(ownDet.Body.String(), "Compras do mês") {
		t.Fatalf("incorrect monthly overview: code=%d", ownDet.Code)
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
	historySearch := webReq(h, "POST", "/clients/search", url.Values{"q": {"Maria"}, "month": {curMonth}}, cA, true)
	historyID := historySearch.Header().Get("X-Client-Search-History")
	if historySearch.Code != 200 || historyID == "" || strings.Contains(historyID, "Maria") {
		t.Fatal("expected a confidential search history token")
	}
	restore := url.Values{"history_id": {historyID}, "month": {curMonth}}
	if w := webReq(h, "POST", "/clients/search", restore, cA, true); w.Code != 200 || !strings.Contains(w.Body.String(), "Maria Buyer") {
		t.Fatalf("search history could not be restored: %d", w.Code)
	}
	if w := webReq(h, "POST", "/clients/search", restore, cB, true); w.Code != 400 {
		t.Fatalf("foreign session accepted search history: %d", w.Code)
	}

	// Clinic B does not see Clinic A client.
	bResp := webReq(h, "GET", "/clients?month="+curMonth, nil, cB, false)
	if bResp.Code != 200 || strings.Contains(bResp.Body.String(), "Maria Buyer") {
		t.Fatalf("clinic B leaked clinic A client: code=%d", bResp.Code)
	}
	path := "/clients/" + strconv.FormatInt(clientID, 10)
	if !strings.Contains(ownDet.Body.String(), "Retorno pendente") || !strings.Contains(ownDet.Body.String(), "Nenhuma visita agendada") {
		t.Fatal("missing empty next visit state")
	}
	finID, err := store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "fin@example.test", pass, identity.Roles{Finance: true})
	if err != nil {
		t.Fatal(err)
	}
	fin := loginCookie(t, h, "fin@example.test", pass)
	if r := webReq(h, "POST", path+"/care", url.Values{"action": {"open"}, "key": {strings.Repeat("a", 32)}, "title": {"private-concern"}, "category": {"synthetic"}}, cA, false); r.Code != 303 {
		t.Fatal(r.Code)
	}
	agenda := appointments.NewStore(db, time.Now)
	var first int64
	for i := 1; i <= 12; i++ {
		start := now.AddDate(0, 0, i)
		id, err := agenda.Book(ctx, sumA.ClinicID, sumA.AccountID, appointments.BookInput{ClientID: clientID, ServiceID: svcID, ProfessionalID: profID, StartAt: start, EndAt: start.Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			first = id
		}
	}
	next := "href=\"/appointments/" + strconv.FormatInt(first, 10) + "\""
	for _, suffix := range []string{"", "/detail"} {
		for _, cookie := range []*http.Cookie{cA, cOp, fin} {
			r := webReq(h, "GET", path+suffix, nil, cookie, false)
			body := r.Body.String()
			if r.Code != 200 || !strings.Contains(body, next) || strings.Contains(body, "Retorno pendente") || strings.Contains(body, "private-concern") || strings.Contains(body, "Parcela vencida") != (cookie != cOp) || strings.Contains(body, path+"/care") != (cookie == cA) {
				t.Fatalf("incorrect overview for suffix %q finance=%v care=%v status=%d", suffix, cookie != cOp, cookie == cA, r.Code)
			}
		}
		if r := webReq(h, "GET", path+suffix, nil, cB, false); r.Code != 404 {
			t.Fatal(r.Code)
		}
	}
	for _, suffix := range []string{"", "/detail"} {
		base := path + suffix + "?section="
		for section, text := range map[string]string{"overview": "Próxima visita", "profile": "Dados pessoais", "visits": "Histórico recente", "finance": "R$ 250,00", "packages": "Nenhum pacote", "communication": "Canal preferido"} {
			resp := webReq(h, "GET", base+section, nil, cA, suffix != "")
			html := resp.Body.String()
			if resp.Code != 200 || !strings.Contains(html, text) || strings.Contains(html, "private-concern") || strings.Contains(html, "R$ 250,00") != (section == "finance" || section == "overview") || strings.Contains(html, "Histórico recente") != (section == "visits") || strings.Contains(html, `name="notes"`) || !strings.Contains(html, path+"/edit") {
				t.Fatalf("wrong section %s%s: %d", section, suffix, resp.Code)
			}
			if r := webReq(h, "GET", base+section, nil, cB, false); r.Code != 404 {
				t.Fatalf("cross-clinic %s: %d", section, r.Code)
			}
		}
		for _, section := range []string{"finance", "packages"} {
			if r := webReq(h, "GET", base+section, nil, cOp, false); r.Code != 403 {
				t.Fatalf("operator accessed %s: %d", section, r.Code)
			}
		}
		if r := webReq(h, "GET", base+"unknown", nil, cA, false); r.Code != 400 {
			t.Fatal(r.Code)
		}
	}
	target := "/appointments/new?client_id=" + strconv.FormatInt(clientID, 10)
	if r := webReq(h, "GET", target, nil, cOp, false); r.Code != 200 || !strings.Contains(r.Body.String(), `selected>Maria Buyer</option>`) {
		t.Fatalf("missing selected client: %d", r.Code)
	}
	if r := webReq(h, "GET", target, nil, cB, false); r.Code != 404 {
		t.Fatal(r.Code)
	}
	if err := store.UpdateMemberRoles(ctx, sumA.ClinicID, finID, sumA.AccountID, identity.Roles{Operator: true}); err != nil {
		t.Fatal(err)
	}
	if r := webReq(h, "GET", path+"/detail", nil, fin, false); (r.Code != 200 && r.Code != 303 && r.Code != 403) || strings.Contains(r.Body.String(), "Parcela vencida") || strings.Contains(r.Body.String(), "R$ 250,00") {
		t.Fatal("finance data after revocation")
	}
	if r := webReq(h, "GET", path+"/detail?section=finance", nil, fin, true); r.Code != 403 && r.Code != 401 {
		t.Fatalf("access after revocation: %d", r.Code)
	}
	if err := clStore.SetActive(ctx, sumA.ClinicID, sumA.AccountID, clientID, false); err != nil {
		t.Fatal(err)
	}
	if r := webReq(h, "GET", path, nil, cA, false); r.Code != 200 || !strings.Contains(r.Body.String(), "Cadastro arquivado") {
		t.Fatal("missing archived state")
	}
	if r := webReq(h, "GET", target, nil, cOp, false); r.Code != 404 {
		t.Fatal(r.Code)
	}
}
