package web

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func TestCampaignsTemplatesAndWhatsAppHTTP(t *testing.T) {
	db, store, h, _ := openWebTestDBWithLogs(t, "studio_web_campaigns")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"

	_ = store.Create(ctx, "Clínica Igual", "ownA@example.test", pass)
	_ = store.Create(ctx, "Clínica Igual", "ownB@example.test", pass)
	cA := loginCookie(t, h, "ownA@example.test", pass)
	cB := loginCookie(t, h, "ownB@example.test", pass)
	sumA, _ := store.Account(ctx, identity.Digest(cA.Value))
	_, _ = store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "op@example.test", pass, identity.Roles{Operator: true})
	_, _ = store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "fin@example.test", pass, identity.Roles{Finance: true})
	cOp := loginCookie(t, h, "op@example.test", pass)
	cFin := loginCookie(t, h, "fin@example.test", pass)

	// Finance-only role cannot access campaigns or templates.
	if w := webReq(h, "GET", "/campaigns", nil, cFin, false); w.Code != 403 || w.Header().Get("X-Error-Code") != string(fault.CodeForbidden) {
		t.Fatalf("finance expected 403 on /campaigns, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
	if w := webReq(h, "GET", "/templates", nil, cFin, false); w.Code != 403 {
		t.Fatalf("finance expected 403 on /templates, got %d", w.Code)
	}

	// Reject invalid template variable.
	if w := webReq(h, "POST", "/templates", url.Values{
		"title": {"Bad"}, "channel": {"whatsapp"}, "body": {"Oi {invalida}"},
	}, cOp, false); w.Code != 400 || w.Header().Get("X-Error-Code") != string(fault.CodeInvalidTemplateVariable) {
		t.Fatalf("expected 400 INVALID_TEMPLATE_VARIABLE, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	// Create valid template.
	if w := webReq(h, "POST", "/templates", url.Values{
		"title": {"Retorno"}, "channel": {"whatsapp"}, "purpose": {"repurchase"}, "body": {"Oi, {nome}!"},
	}, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 creating template, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
	var tplID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM message_templates WHERE clinic_id=$1 LIMIT 1", sumA.ClinicID).Scan(&tplID); err != nil {
		t.Fatal(err)
	}

	clStore := clients.NewStore(db)
	_, _ = clStore.Create(ctx, sumA.ClinicID, sumA.AccountID, clients.Input{
		Name: "Ana <script>x</script>", Phone: "+55 (92) 99999-1234", MarketingConsent: true,
	})

	// Create campaign.
	if w := webReq(h, "POST", "/campaigns", url.Values{
		"name":        {"Recompra Maio"},
		"objective":   {"repurchase"},
		"starts_on":   {"2026-05-01"},
		"ends_on":     {"2026-05-31"},
		"recurrence":  {"once"},
		"channel":     {"whatsapp"},
		"template_id": {strconv.FormatInt(tplID, 10)},
	}, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 creating campaign, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
	var campID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM campaigns WHERE clinic_id=$1 LIMIT 1", sumA.ClinicID).Scan(&campID); err != nil {
		t.Fatal(err)
	}
	campURL := "/campaigns/" + strconv.FormatInt(campID, 10)

	// Clinic B gets 404.
	if w := webReq(h, "GET", campURL, nil, cB, false); w.Code != 404 {
		t.Fatalf("clinic B expected 404 on clinic A campaign, got %d", w.Code)
	}

	// Edit campaign updates config; Clinic B cannot edit it.
	editForm := url.Values{
		"name":        {"Recompra Maio Editada"},
		"objective":   {"repurchase"},
		"starts_on":   {"2026-05-01"},
		"ends_on":     {"2026-05-31"},
		"recurrence":  {"once"},
		"channel":     {"whatsapp"},
		"template_id": {strconv.FormatInt(tplID, 10)},
	}
	if w := webReq(h, "POST", campURL+"/edit", editForm, cB, false); w.Code != 404 && w.Code != 409 {
		t.Fatalf("clinic B expected 404/409 editing clinic A campaign, got %d", w.Code)
	}
	if w := webReq(h, "POST", campURL+"/edit", editForm, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 editing campaign, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
	var updatedName string
	if err := db.QueryRowContext(ctx, "SELECT name FROM campaigns WHERE clinic_id=$1 AND id=$2", sumA.ClinicID, campID).Scan(&updatedName); err != nil || updatedName != "Recompra Maio Editada" {
		t.Fatalf("expected updated campaign name, got %q err=%v", updatedName, err)
	}

	// Activate and materialize.
	if w := webReq(h, "POST", campURL+"/transition", url.Values{"to": {"active"}}, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 activating campaign, got %d", w.Code)
	}
	if w := webReq(h, "POST", campURL+"/materialize", nil, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 materializing tasks, got %d", w.Code)
	}

	// Operator does NOT see Faturamento atribuído; Owner DOES.
	opDet := webReq(h, "GET", campURL, nil, cOp, false)
	if opDet.Code != 200 || strings.Contains(opDet.Body.String(), "Faturamento atribuído") || strings.Contains(opDet.Body.String(), "<script>x</script>") {
		t.Fatalf("operator campaign detail leak/XSS: code=%d", opDet.Code)
	}
	ownDet := webReq(h, "GET", campURL, nil, cA, false)
	if ownDet.Code != 200 || !strings.Contains(ownDet.Body.String(), "Faturamento atribuído") {
		t.Fatalf("owner campaign detail missing revenue metric: code=%d", ownDet.Code)
	}

	var taskID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM campaign_tasks WHERE clinic_id=$1 AND campaign_id=$2 LIMIT 1", sumA.ClinicID, campID).Scan(&taskID); err != nil {
		t.Fatal(err)
	}
	// Open WhatsApp preview returns wa.me link without automatically marking sent.
	waResp := webReq(h, "POST", "/contacts/"+strconv.FormatInt(taskID, 10)+"/open-whatsapp", nil, cOp, false)
	if waResp.Code != 200 || !strings.Contains(waResp.Body.String(), "https://wa.me/5592999991234?text=") {
		t.Fatalf("expected wa.me preview URL, got code=%d err=%s", waResp.Code, waResp.Header().Get("X-Error-Code"))
	}
	var status string
	_ = db.QueryRowContext(ctx, "SELECT status FROM campaign_tasks WHERE clinic_id=$1 AND id=$2", sumA.ClinicID, taskID).Scan(&status)
	if status != "opened" {
		t.Fatalf("open-whatsapp must leave status=opened (not sent), got %s", status)
	}

	// Clinic B cannot mark Clinic A task sent.
	if w := webReq(h, "POST", "/contacts/"+strconv.FormatInt(taskID, 10)+"/mark-sent", nil, cB, false); w.Code != 404 {
		t.Fatalf("clinic B expected 404 marking clinic A task sent, got %d", w.Code)
	}
	// Explicit mark-sent updates status.
	if w := webReq(h, "POST", "/contacts/"+strconv.FormatInt(taskID, 10)+"/mark-sent", nil, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 marking sent, got %d", w.Code)
	}
	_ = db.QueryRowContext(ctx, "SELECT status FROM campaign_tasks WHERE clinic_id=$1 AND id=$2", sumA.ClinicID, taskID).Scan(&status)
	if status != "sent" {
		t.Fatalf("expected status=sent, got %s", status)
	}

	// Ended campaign rejects further edits (409).
	if w := webReq(h, "POST", campURL+"/transition", url.Values{"to": {"ended"}}, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 ending campaign, got %d", w.Code)
	}
	if w := webReq(h, "POST", campURL+"/edit", editForm, cOp, false); w.Code != 409 {
		t.Fatalf("expected 409 editing ended campaign, got %d", w.Code)
	}
}
