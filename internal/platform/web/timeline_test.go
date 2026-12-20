package web

import (
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"estetica/internal/identity"
)

func TestClientTimeline(t *testing.T) {
	db, h, _ := newBrowserClinic(t, "Timeline", "Staff")
	owner := loginCookie(t, h, browserEmail, browserPassword)
	store := identity.NewStore(db)
	ctx := t.Context()
	id, err := store.CreateMember(ctx, 1, 1, "staff@example.test", browserPassword, identity.Roles{Operator: true, Finance: true})
	if err != nil {
		t.Fatal(err)
	}
	staff := loginCookie(t, h, "staff@example.test", browserPassword)
	_, err = db.Exec(`
 INSERT INTO clients(clinic_id,name) VALUES(1,'Client One'),(1,'Client Two');
 INSERT INTO appointments(clinic_id,client_id,professional_id,service_id,start_at,end_at)
 VALUES(1,1,1,1,now(),now()+interval '1 hour');
 INSERT INTO appointment_events(clinic_id,appointment_id,actor_account_id,to_status,note,occurred_at)
 SELECT 1,1,1,'confirmed','PRIVATE-NOTE','2026-03-01 01:00Z' FROM generate_series(1,24);
 INSERT INTO sales(clinic_id,client_id,professional_id,status,gross_cents,net_cents,confirmed_at,notes)
 VALUES(1,1,1,'confirmed',18765,18765,'2026-03-01 01:00Z','PRIVATE-NOTE');
 INSERT INTO installments(clinic_id,sale_id,sequence_no,due_on,amount_cents,paid_cents) VALUES(1,1,1,'2026-03-01',18765,1900);
 INSERT INTO payments(clinic_id,sale_id,installment_id,amount_cents,method,received_at,actor_account_id)
 VALUES(1,1,1,1900,'pix','2026-03-01 01:00Z',1);
 INSERT INTO audit_events(clinic_id,actor_account_id,action,resource_type,resource_id,created_at)
 VALUES(1,1,'client.updated','client',1,'2026-02-28 05:00Z'),(1,1,'client.archived','client',2,now()),(1,1,'sale.confirmed','sale',1,now());
 `)
	if err != nil {
		t.Fatal(err)
	}
	const path = "/clients/1?section=timeline"
	get := func(cookie *http.Cookie, u string, status int) string {
		t.Helper()
		w := webReq(h, "GET", u, nil, cookie, strings.Contains(u, "/detail"))
		if w.Code != status {
			t.Fatalf("expected %d got %d code=%s", status, w.Code, w.Header().Get("X-Error-Code"))
		}
		body := w.Body.String()
		if strings.Contains(body, "PRIVATE-NOTE") || strings.Contains(body, "Cadastro arquivado") {
			t.Fatal("sensitive or unrelated data in timeline")
		}
		return body
	}
	first := get(staff, path, 200)
	if !strings.Contains(first, "187,65") || !strings.Contains(first, "19,00") || !strings.Contains(first, "28/02/2026") {
		t.Fatal("missing sale, payment or local date")
	}
	link := func(body, dir string) string {
		t.Helper()
		m := regexp.MustCompile(`href="([^"]*section=timeline[^"]*` + dir + `=[^"]+)"`).FindStringSubmatch(body)
		if m == nil {
			t.Fatal("missing page link", dir)
		}
		return html.UnescapeString(m[1])
	}
	keys := regexp.MustCompile(`data-event="[^"]+"`)
	next := link(first, "after")
	second := get(staff, next, 200)
	a, b := keys.FindAllString(first, -1), keys.FindAllString(second, -1)
	if len(a) != 25 || len(b) != 2 || !strings.Contains(second, "Cadastro atualizado") {
		t.Fatalf("page sizes: %d/%d", len(a), len(b))
	}
	seen := map[string]bool{}
	for _, key := range append(a, b...) {
		if seen[key] {
			t.Fatal("duplicate", key)
		}
		seen[key] = true
	}
	back := get(staff, link(second, "before"), 200)
	if strings.Join(a, ",") != strings.Join(keys.FindAllString(back, -1), ",") {
		t.Fatal("reverse pagination changed order")
	}
	get(staff, strings.Replace(next, "after=", "before=", 1), 400)
	get(staff, strings.Replace(next, "/clients/1", "/clients/2", 1), 400)
	get(owner, next, 400)
	get(staff, strings.Replace(next, "section=timeline", "section=timeline&kind=visits", 1), 400)
	get(staff, path+"&kind=invalid", 400)
	if got := get(staff, "/clients/1/detail?section=timeline&kind=visits", 200); len(keys.FindAllString(got, -1)) != 24 || strings.Contains(got, "187,65") {
		t.Fatal("visit filter")
	}
	// Exercise every financial source and reject private adjustment descriptions.
	_, err = db.Exec(`
 INSERT INTO financial_adjustments(clinic_id,sale_id,kind,amount_cents,effective_at,reason)
 VALUES (1,1,'return',18000,now(),'PRIVATE-NOTE'), (1,1,'refund',1135,now(),'PRIVATE-NOTE');
 INSERT INTO catalog_items(clinic_id,kind,name,price_cents,session_count) VALUES(1,'package','Synthetic',100,2);
 INSERT INTO package_entitlements(clinic_id,sale_id,client_id,catalog_item_id,package_name,total_sessions,remaining_sessions)
 VALUES(1,1,1,2,'Synthetic',2,1);
 INSERT INTO package_uses(clinic_id,entitlement_id,used_at) VALUES(1,1,now());`)
	if err != nil {
		t.Fatal(err)
	}
	finance := get(staff, path+"&kind=finance", 200)
	for _, text := range []string{"Venda confirmada", "Pagamento recebido", "Devolução registrada", "Valor reembolsado", "Sessão de pacote utilizada", "Autoria não registrada", "Conta #1"} {
		if !strings.Contains(finance, text) {
			t.Fatalf("missing event detail %q", text)
		}
	}
	get(staff, path+"&kind=finance&kind=all", 400)
	if err = store.Create(ctx, "Other clinic", "other@example.test", browserPassword); err != nil {
		t.Fatal(err)
	}
	other := loginCookie(t, h, "other@example.test", browserPassword)
	get(other, path, 404)
	get(other, "/clients/1/detail?section=timeline", 404)
	if err = store.UpdateMemberRoles(ctx, 1, id, 1, identity.Roles{Operator: true}); err != nil {
		t.Fatal(err)
	}
	staff = loginCookie(t, h, "staff@example.test", browserPassword)
	get(staff, next, 400)
	get(staff, path+"&kind=finance", 403)
	body := get(staff, path, 200)
	if strings.Count(body, "data-event=") != 25 || strings.Contains(body, "187,65") || strings.Contains(body, "/sales/") || strings.Contains(body, "kind=finance") {
		t.Fatal("finance not excluded before pagination")
	}
	// The HTML limit remains fixed even when a client has a long history.
	if _, err = db.Exec(`INSERT INTO audit_events(clinic_id,resource_id,resource_type,action)
 SELECT 1,1,'client','client.updated' FROM generate_series(1,10000)`); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{path, "/clients/1/detail?section=timeline"} {
		html := get(owner, u, 200)
		if strings.Count(html, "data-event=") != 25 || len(html) > 65536 {
			t.Fatalf("unbounded history: %d", len(html))
		}
		t.Logf("10,000 additional updates, %s: %d HTML bytes", u, len(html))
	}
}
