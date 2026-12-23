package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/identity"
	"estetica/internal/messaging"
)

func TestAlertsNotificationsOutboxAndMetricsHTTP(t *testing.T) {
	db, store, h, _ := openWebTestDBWithLogs(t, "studio_web_alerts")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"

	_ = store.Create(ctx, "Clínica Igual", "aoA@example.test", pass)
	_ = store.Create(ctx, "Clínica Igual", "aoB@example.test", pass)
	cA := loginCookie(t, h, "aoA@example.test", pass)
	cB := loginCookie(t, h, "aoB@example.test", pass)
	sumA, _ := store.Account(ctx, identity.Digest(cA.Value))
	_, _ = store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "op@example.test", pass, identity.Roles{Operator: true})
	_, _ = store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "fin@example.test", pass, identity.Roles{Finance: true})
	cOp := loginCookie(t, h, "op@example.test", pass)
	cFin := loginCookie(t, h, "fin@example.test", pass)

	alStore := alerts.NewStore(db, time.Now)
	aid, err := alStore.UpsertOpen(ctx, sumA.ClinicID, alerts.UpsertInput{
		RuleKey: alerts.RuleReturnDue, OccurrenceKey: "client:1:2026-05-01",
		EntityType: "client", EntityID: 1, Reason: "Retorno vencido <script>x</script>",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Clinic A sees Alertas badge=1 and escaped reason; Clinic B sees no badge and gets 404.
	aPage := webReq(h, "GET", "/alerts", nil, cOp, false)
	if aPage.Code != 200 || !strings.Contains(aPage.Body.String(), `id="nav-alert-badge">1</span>`) || strings.Contains(aPage.Body.String(), "<script>x</script>") {
		t.Fatalf("clinic A alerts page wrong: code=%d", aPage.Code)
	}
	bPage := webReq(h, "GET", "/alerts", nil, cB, false)
	if bPage.Code != 200 || strings.Contains(bPage.Body.String(), `id="nav-alert-badge">1</span>`) {
		t.Fatalf("clinic B leaked clinic A alert count: code=%d", bPage.Code)
	}
	if w := webReq(h, "POST", "/alerts/"+strconv.FormatInt(aid, 10)+"/snooze", nil, cB, false); w.Code != 404 {
		t.Fatalf("clinic B expected 404 snoozing clinic A alert, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/alerts/"+strconv.FormatInt(aid, 10)+"/delete", nil, cB, false); w.Code != 404 {
		t.Fatalf("clinic B expected 404 deleting clinic A alert, got %d", w.Code)
	}

	// Finance-only cannot mutate alerts or configure notifications.
	if w := webReq(h, "POST", "/alerts/"+strconv.FormatInt(aid, 10)+"/snooze", nil, cFin, false); w.Code != 403 {
		t.Fatalf("finance expected 403 snoozing alert, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/alerts/"+strconv.FormatInt(aid, 10)+"/delete", nil, cFin, false); w.Code != 403 {
		t.Fatalf("finance expected 403 deleting alert, got %d", w.Code)
	}
	if w := webReq(h, "GET", "/notifications", nil, cFin, false); w.Code != 403 {
		t.Fatalf("finance expected 403 on /notifications, got %d", w.Code)
	}

	// Operator snoozes then resolves alert.
	if w := webReq(h, "POST", "/alerts/"+strconv.FormatInt(aid, 10)+"/snooze", url.Values{"hours": {"24"}}, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 snoozing alert, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/alerts/"+strconv.FormatInt(aid, 10)+"/resolve", nil, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 resolving alert, got %d", w.Code)
	}
	// Non-JS delete preserves the selected status tab.
	if w := webReq(h, "POST", "/alerts/"+strconv.FormatInt(aid, 10)+"/delete", url.Values{"filter_status": {"resolved"}}, cOp, false); w.Code != 303 || w.Header().Get("Location") != "/alerts?status=resolved" {
		t.Fatalf("expected 303 redirect to resolved tab deleting alert, got code=%d loc=%q", w.Code, w.Header().Get("Location"))
	}
	if w := webReq(h, "POST", "/alerts/"+strconv.FormatInt(aid, 10)+"/delete", nil, cOp, false); w.Code != 404 {
		t.Fatalf("expected 404 on second delete, got %d", w.Code)
	}
	// Seed all rule types and verify badges never expose raw rule keys, plus HTMX delete updates nav badge OOB.
	var lastID int64
	for i, rk := range []string{
		alerts.RuleReturnDue, alerts.RuleNoShow, alerts.RuleNoBuyMonth,
		alerts.RulePaymentOverdue, alerts.RuleCampaignTaskOpen,
		alerts.RuleMissingEmail, alerts.RuleEmailFailed, alerts.RuleEmailUnknown,
	} {
		id, err := alStore.UpsertOpen(ctx, sumA.ClinicID, alerts.UpsertInput{
			RuleKey: rk, OccurrenceKey: "rule-check:" + strconv.Itoa(i),
			EntityType: "campaign_tasks", EntityID: 0, Reason: "Motivo " + strconv.Itoa(i),
		})
		if err != nil {
			t.Fatal(err)
		}
		lastID = id
	}
	listAll := webReq(h, "GET", "/alerts", nil, cOp, false)
	bodyAll := listAll.Body.String()
	for _, rawKey := range []string{
		"return_due", "no_show", "no_buy_month", "payment_overdue",
		"campaign_task_open", "missing_email", "email_failed", "email_unknown",
	} {
		if strings.Contains(bodyAll, ">"+rawKey+"<") {
			t.Fatalf("alerts list leaked raw rule_key badge %q", rawKey)
		}
	}
	for _, wantLabel := range []string{"Retorno", "Falta", "Sem compra", "Cobrança", "Campanha", "E-mail"} {
		if !strings.Contains(bodyAll, ">"+wantLabel+"<") {
			t.Fatalf("alerts list missing localized type badge %q", wantLabel)
		}
	}
	if !strings.Contains(bodyAll, `href="/campaigns"`) {
		t.Fatal("alerts list missing contextual /campaigns link for campaign_tasks")
	}
	hxDel := webReq(h, "POST", "/alerts/"+strconv.FormatInt(lastID, 10)+"/delete", url.Values{"filter_status": {"open"}}, cOp, true)
	if hxDel.Code != 200 || !strings.Contains(hxDel.Body.String(), `id="nav-alert-badge" hx-swap-oob="outerHTML">7</span>`) || !strings.Contains(hxDel.Header().Get("HX-Trigger-After-Swap"), "showToast") {
		t.Fatalf("HTMX alert delete failed: code=%d trig=%q", hxDel.Code, hxDel.Header().Get("HX-Trigger-After-Swap"))
	}

	// Notification rules & outbox unknown resolution.
	if w := webReq(h, "POST", "/notifications/rules", url.Values{
		"trigger_kind": {"appointment_reminder"}, "lead_minutes": {"1440"}, "daily_quota": {"50"}, "enabled": {"on"},
	}, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 saving rule, got %d", w.Code)
	}
	msgStore := messaging.NewStore(db, time.Now)
	rules, err := msgStore.ListNotificationRules(ctx, sumA.ClinicID)
	if err != nil || len(rules) != 1 {
		t.Fatalf("expected one rule, got %d: %v", len(rules), err)
	}
	rulePath := "/notifications/rules/" + strconv.FormatInt(rules[0].ID, 10)
	editor := webReq(h, "GET", rulePath+"/edit", nil, cOp, true)
	if editor.Code != 200 || !strings.Contains(editor.Body.String(), `name="daily_quota" value="50"`) {
		t.Fatalf("expected prefilled editor, got %d", editor.Code)
	}
	if w := webReq(h, "POST", rulePath+"/disable", nil, cB, false); w.Code != 404 {
		t.Fatalf("foreign disable returned %d", w.Code)
	}
	if w := webReq(h, "POST", rulePath+"/disable", nil, cFin, false); w.Code != 403 {
		t.Fatalf("finance disable returned %d", w.Code)
	}
	for range 2 {
		w := webReq(h, "POST", rulePath+"/disable", nil, cOp, true)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "Reativar") {
			t.Fatalf("disable must refresh the rule list, got %d", w.Code)
		}
	}
	edit := webReq(h, "POST", rulePath+"/edit", url.Values{
		"lead_minutes": {"60"}, "daily_quota": {"30"}, "enabled": {"on"},
	}, cOp, false)
	if edit.Code != 303 {
		t.Fatalf("expected standalone save, got %d", edit.Code)
	}
	rules, err = msgStore.ListNotificationRules(ctx, sumA.ClinicID)
	if err != nil || len(rules) != 1 || rules[0].Enabled || rules[0].LeadMinutes != 60 || rules[0].DailyQuota != 30 {
		t.Fatalf("edit must preserve disabled state: %+v (%v)", rules, err)
	}
	invalidEdit := webReq(h, "POST", rulePath+"/edit", url.Values{
		"lead_minutes": {"120"}, "daily_quota": {"10001"},
	}, cOp, true)
	if invalidEdit.Code != 400 || invalidEdit.Header().Get("X-Error-Fragment") != "1" ||
		!strings.Contains(invalidEdit.Body.String(), `name="lead_minutes" value="120"`) {
		t.Fatalf("invalid edit must return the form with submitted values, got %d", invalidEdit.Code)
	}
	if w := webReq(h, "POST", rulePath+"/enable", nil, cOp, false); w.Code != 303 {
		t.Fatalf("expected standalone reactivation, got %d", w.Code)
	}
	jobID, _ := msgStore.Enqueue(ctx, sumA.ClinicID, alStore, messaging.EnqueueInput{
		IdempotencyKey: "unk-http", RecipientEmail: "a@example.test", RecipientKind: "client",
		Subject: "Teste", Body: "Corpo", EntityType: "client", EntityID: 1,
	})
	_, _ = db.ExecContext(ctx, `UPDATE email_outbox SET status='unknown' WHERE id=$1`, jobID)
	notif := webReq(h, "GET", "/notifications", nil, cOp, false)
	if notif.Code != 200 || !strings.Contains(notif.Body.String(), "Lembrete de agendamento") || !strings.Contains(notif.Body.String(), "unknown") {
		t.Fatalf("notifications page missing rule/unknown job: code=%d", notif.Code)
	}
	if w := webReq(h, "POST", "/outbox/"+strconv.FormatInt(jobID, 10)+"/resolve-unknown", url.Values{"resolution": {"cancelled"}}, cB, false); w.Code != 404 {
		t.Fatalf("clinic B expected 404 resolving clinic A unknown job, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/outbox/"+strconv.FormatInt(jobID, 10)+"/resolve-unknown", url.Values{"resolution": {"cancelled"}}, cOp, false); w.Code != 303 {
		t.Fatalf("expected 303 resolving unknown job, got %d", w.Code)
	}

	// Low-cardinality metrics include worker counters and no PII.
	RecordWorkerCycle(1, false)
	mw := httptest.NewRecorder()
	Metrics(mw, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	mBody := mw.Body.String()
	for _, want := range []string{"studio_worker_cycles_total", "studio_outbox_processed_total", "studio_worker_errors_total"} {
		if !strings.Contains(mBody, want) {
			t.Fatalf("metrics missing %q", want)
		}
	}
	if strings.Contains(mBody, "example.test") {
		t.Fatal("metrics leaked PII")
	}
}
