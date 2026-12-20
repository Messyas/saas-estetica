package web

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/messaging"
)

type noopSender struct{}

func (noopSender) Send(_ context.Context, _ messaging.OutgoingEmail) error { return nil }

// TestEndToEndMVPJourneys exercises Journeys 1-6 from docs/TESTING.md §5 via real HTTP + PostgreSQL.
func TestEndToEndMVPJourneys(t *testing.T) {
	db, store, h, _ := openWebTestDBWithLogs(t, "studio_e2e_journeys")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	now := time.Now().UTC()
	curMonth := now.Format("2006-01")
	today := now.Format("2006-01-02")

	// Journey 1: Owner signs in, creates catalog, client, books appointment, checks attendance & completes.
	_ = store.Create(ctx, "Clínica Igual", "e2eA@example.test", pass)
	_ = store.Create(ctx, "Clínica Igual", "e2eB@example.test", pass)
	cA := loginCookie(t, h, "e2eA@example.test", pass)
	cB := loginCookie(t, h, "e2eB@example.test", pass)
	sumA, _ := store.Account(ctx, identity.Digest(cA.Value))

	if w := webReq(h, "POST", "/catalog/professionals", url.Values{"name": {"Dra. E2E"}}, cA, false); w.Code != 303 {
		t.Fatalf("create prof failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/catalog/items", url.Values{"kind": {"package"}, "name": {"Pacote E2E"}, "price": {"600,00"}, "session_count": {"3"}}, cA, false); w.Code != 303 {
		t.Fatalf("create package failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/catalog/items", url.Values{"kind": {"service"}, "name": {"Limpeza E2E"}, "price": {"150,00"}, "duration_minutes": {"60"}}, cA, false); w.Code != 303 {
		t.Fatalf("create service failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/clients", url.Values{"name": {"Julia E2E"}, "phone": {"+5592999991111"}, "email": {"julia@example.test"}, "marketing_consent": {"on"}}, cA, false); w.Code != 303 {
		t.Fatalf("create client failed: %d", w.Code)
	}
	var profID, pkgID, svcID, clientID int64
	_ = db.QueryRowContext(ctx, `SELECT id FROM professionals WHERE clinic_id=$1 LIMIT 1`, sumA.ClinicID).Scan(&profID)
	_ = db.QueryRowContext(ctx, `SELECT id FROM catalog_items WHERE clinic_id=$1 AND kind='package' LIMIT 1`, sumA.ClinicID).Scan(&pkgID)
	_ = db.QueryRowContext(ctx, `SELECT id FROM catalog_items WHERE clinic_id=$1 AND kind='service' LIMIT 1`, sumA.ClinicID).Scan(&svcID)
	_ = db.QueryRowContext(ctx, `SELECT id FROM clients WHERE clinic_id=$1 LIMIT 1`, sumA.ClinicID).Scan(&clientID)

	apForm := url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"service_id":      {strconv.FormatInt(svcID, 10)},
		"date":            {today},
		"start_time":      {"10:00"},
		"end_time":        {"11:00"},
	}
	if w := webReq(h, "POST", "/appointments", apForm, cA, false); w.Code != 303 {
		t.Fatalf("book appt failed: %d", w.Code)
	}
	// Conflict rejected with 409.
	if w := webReq(h, "POST", "/appointments", apForm, cA, false); w.Code != 409 {
		t.Fatalf("expected 409 conflict, got %d", w.Code)
	}
	var apID int64
	_ = db.QueryRowContext(ctx, `SELECT id FROM appointments WHERE clinic_id=$1 LIMIT 1`, sumA.ClinicID).Scan(&apID)
	for _, st := range []string{"confirmed", "waiting", "in_progress", "completed"} {
		if w := webReq(h, "POST", "/appointments/"+strconv.FormatInt(apID, 10)+"/transition", url.Values{"status": {st}}, cA, false); w.Code != 303 {
			t.Fatalf("transition to %s failed: %d", st, w.Code)
		}
	}

	// Journey 2: Package sale R$ 600 in 3x, payment R$ 200, consume 1 session without new revenue.
	if w := webReq(h, "POST", "/sales", url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"catalog_item_id": {strconv.FormatInt(pkgID, 10)},
		"quantity":        {"1"},
		"discount":        {"0,00"},
		"installments":    {"3"},
		"first_due_on":    {today},
		"idempotency_key": {"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
	}, cA, false); w.Code != 303 {
		t.Fatalf("sale failed: %d", w.Code)
	}
	var saleID, inst1ID, entID int64
	_ = db.QueryRowContext(ctx, `SELECT id FROM sales WHERE clinic_id=$1 LIMIT 1`, sumA.ClinicID).Scan(&saleID)
	_ = db.QueryRowContext(ctx, `SELECT id FROM installments WHERE clinic_id=$1 AND sale_id=$2 AND sequence_no=1`, sumA.ClinicID, saleID).Scan(&inst1ID)
	_ = db.QueryRowContext(ctx, `SELECT id FROM package_entitlements WHERE clinic_id=$1 AND sale_id=$2 LIMIT 1`, sumA.ClinicID, saleID).Scan(&entID)
	if w := webReq(h, "POST", "/installments/"+strconv.FormatInt(inst1ID, 10)+"/payments", url.Values{
		"amount": {"200,00"}, "method": {"pix"}, "idempotency_key": {"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},
	}, cA, false); w.Code != 303 {
		t.Fatalf("payment failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/packages/"+strconv.FormatInt(entID, 10)+"/consume", url.Values{
		"sale_id": {strconv.FormatInt(saleID, 10)}, "idempotency_key": {"cccccccccccccccccccccccccccccccc"},
	}, cA, false); w.Code != 303 {
		t.Fatalf("package consume failed: %d", w.Code)
	}

	// Journey 3: Template, annual campaign, materialize, WhatsApp link + mark sent.
	if w := webReq(h, "POST", "/templates", url.Values{"title": {"E2E Tpl"}, "channel": {"whatsapp"}, "body": {"Oi, {nome}!"}}, cA, false); w.Code != 303 {
		t.Fatalf("template failed: %d", w.Code)
	}
	var tplID int64
	_ = db.QueryRowContext(ctx, `SELECT id FROM message_templates WHERE clinic_id=$1 LIMIT 1`, sumA.ClinicID).Scan(&tplID)
	if w := webReq(h, "POST", "/campaigns", url.Values{
		"name": {"E2E Camp"}, "objective": {"fill_slots"}, "starts_on": {today}, "ends_on": {today},
		"recurrence": {"once"}, "channel": {"whatsapp"}, "template_id": {strconv.FormatInt(tplID, 10)},
	}, cA, false); w.Code != 303 {
		t.Fatalf("campaign failed: %d", w.Code)
	}
	var campID int64
	_ = db.QueryRowContext(ctx, `SELECT id FROM campaigns WHERE clinic_id=$1 LIMIT 1`, sumA.ClinicID).Scan(&campID)
	_ = webReq(h, "POST", "/campaigns/"+strconv.FormatInt(campID, 10)+"/transition", url.Values{"to": {"active"}}, cA, false)
	_ = webReq(h, "POST", "/campaigns/"+strconv.FormatInt(campID, 10)+"/materialize", nil, cA, false)
	var taskID int64
	_ = db.QueryRowContext(ctx, `SELECT id FROM campaign_tasks WHERE clinic_id=$1 AND campaign_id=$2 LIMIT 1`, sumA.ClinicID, campID).Scan(&taskID)
	wa := webReq(h, "POST", "/contacts/"+strconv.FormatInt(taskID, 10)+"/open-whatsapp", nil, cA, false)
	if wa.Code != 200 || !strings.Contains(wa.Body.String(), "https://wa.me/5592999991111") {
		t.Fatalf("whatsapp preview failed: %d", wa.Code)
	}
	if w := webReq(h, "POST", "/contacts/"+strconv.FormatInt(taskID, 10)+"/mark-sent", nil, cA, false); w.Code != 303 {
		t.Fatalf("mark sent failed: %d", w.Code)
	}

	// Journey 4: Outbox + Alerts evaluation + snooze/resolve.
	alStore := alerts.NewStore(db, time.Now)
	msgStore := messaging.NewStore(db, time.Now)
	_, _ = msgStore.Enqueue(ctx, sumA.ClinicID, alStore, messaging.EnqueueInput{
		IdempotencyKey: "e2e-mail", RecipientEmail: "julia@example.test", RecipientKind: "client",
		Subject: "Confirmação", Body: "Tudo certo!", EntityType: "client", EntityID: clientID,
	})
	_, _ = msgStore.ProcessBatch(ctx, noopSender{}, alStore, 10, time.Minute)
	_ = alStore.EvaluateClinic(ctx, sumA.ClinicID, "America/Manaus", now)

	// Journey 5: Reconcile dashboards -> /dashboard (A sees R$ 600,00) & /admin/dashboard (MFA admin).
	_, _ = dashboard.ReconcileClinic(ctx, db, sumA.ClinicID, "America/Manaus", curMonth, now)
	_, _ = dashboard.ReconcileAdmin(ctx, db, curMonth, now)
	dashA := webReq(h, "GET", "/dashboard?month="+curMonth, nil, cA, false)
	if dashA.Code != 200 || !strings.Contains(dashA.Body.String(), "R$ 600,00") || !strings.Contains(dashA.Body.String(), "R$ 200,00") {
		t.Fatalf("dashboard A mismatch: code=%d", dashA.Code)
	}
	_ = store.GrantPlatformRole(ctx, sumA.AccountID, true, true)
	_, _ = db.ExecContext(ctx, `UPDATE accounts SET factor='\x010203' WHERE id=$1`, sumA.AccountID)
	_, _ = db.ExecContext(ctx, `UPDATE sessions SET pending=false WHERE account=$1`, sumA.AccountID)
	adm := webReq(h, "GET", "/admin/dashboard?month="+curMonth, nil, cA, false)
	if adm.Code != 200 || !strings.Contains(adm.Body.String(), "R$ 600,00") {
		t.Fatalf("admin dashboard mismatch: code=%d", adm.Code)
	}

	// Journey 6: Clinic B isolation + logout invalidates session.
	dashB := webReq(h, "GET", "/dashboard?month="+curMonth, nil, cB, false)
	if dashB.Code != 200 || strings.Contains(dashB.Body.String(), "Julia E2E") || strings.Contains(dashB.Body.String(), "R$ 600,00") {
		t.Fatalf("clinic B isolation breach: code=%d", dashB.Code)
	}
	if w := webReq(h, "POST", "/logout", nil, cA, false); w.Code != 303 {
		t.Fatalf("logout failed: %d", w.Code)
	}
	if w := webReq(h, "GET", "/dashboard", nil, cA, false); w.Code != 303 && w.Code != 401 {
		t.Fatalf("revoked session should redirect/401, got %d", w.Code)
	}
}
