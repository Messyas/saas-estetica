package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/identity"
)

func TestDashboardSelfPollingStopsOnReadyAndTimeoutAndEnforcesScope(t *testing.T) {
	db, store, h := openWebTestDB(t, "studio_web_dash_poll")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	t.Setenv("MFA_KEY", "0123456789abcdef0123456789abcdef")

	if err := store.Create(ctx, "Clínica Poll A", "owner-pa@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, "Clínica Poll B", "owner-pb@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cA := loginCookie(t, h, "owner-pa@example.test", pass)
	cB := loginCookie(t, h, "owner-pb@example.test", pass)
	sumA, err := store.Account(ctx, identity.Digest(cA.Value))
	if err != nil {
		t.Fatal(err)
	}
	sumB, err := store.Account(ctx, identity.Digest(cB.Value))
	if err != nil {
		t.Fatal(err)
	}

	// Unauthenticated access denied on both summary endpoints.
	if w := webReq(h, "GET", "/dashboard/summary", nil, nil, true); w.Code != 401 {
		t.Fatalf("expected 401 on unauthenticated /dashboard/summary, got %d", w.Code)
	}
	if w := webReq(h, "GET", "/admin/dashboard/summary", nil, nil, true); w.Code != 401 {
		t.Fatalf("expected 401 on unauthenticated /admin/dashboard/summary, got %d", w.Code)
	}
	// Clinic owner denied on admin summary endpoint.
	if w := webReq(h, "GET", "/admin/dashboard/summary", nil, cA, true); w.Code != 403 {
		t.Fatalf("expected 403 for clinic owner on /admin/dashboard/summary, got %d", w.Code)
	}

	month := time.Now().UTC().Format("2006-01")
	monthBucket := time.Now().UTC().Format("2006-01") + "-01"

	// Pending state (no snapshot yet): emits hx-get with attempt=1 and hx-trigger="load delay:5s".
	wPend := webReq(h, "GET", "/dashboard?month="+month, nil, cA, false)
	pendBody := wPend.Body.String()
	if wPend.Code != 200 || !strings.Contains(pendBody, `hx-get="/dashboard/summary?month=`+month+`&amp;attempt=1"`) || !strings.Contains(pendBody, `hx-trigger="load delay:5s"`) {
		t.Fatalf("expected pending /dashboard to emit self-polling hx-get attempt=1: code=%d", wPend.Code)
	}

	// Pending summary fragment increments attempt.
	wSumPend := webReq(h, "GET", "/dashboard/summary?month="+month+"&attempt=3", nil, cA, true)
	sumPendBody := wSumPend.Body.String()
	if wSumPend.Code != 200 || strings.Contains(sumPendBody, "<!doctype html>") || !strings.Contains(sumPendBody, `hx-get="/dashboard/summary?month=`+month+`&amp;attempt=4"`) {
		t.Fatalf("expected pending /dashboard/summary fragment to emit attempt=4: code=%d", wSumPend.Code)
	}

	// Timeout (attempt=12 while still pending): stops polling and exposes visible manual retry button.
	wTimeout := webReq(h, "GET", "/dashboard/summary?month="+month+"&attempt=12", nil, cA, true)
	toBody := wTimeout.Body.String()
	if wTimeout.Code != 200 || strings.Contains(toBody, `hx-trigger="load delay:5s"`) || !strings.Contains(toBody, "Atualizar agora") || strings.Contains(toBody, `data-summary-retry`+"\n            hidden") {
		t.Fatalf("expected timed-out /dashboard/summary to stop polling and reveal retry button: code=%d", wTimeout.Code)
	}

	// Reconcile clinic A only; clinic A stops polling, clinic B stays pending (scope isolation).
	if err := markDirtyTest(ctx, db, dashboard.KindClinicMonthly, strconvI64(sumA.ClinicID), monthBucket); err != nil {
		t.Fatal(err)
	}
	if _, err := dashboard.NewWorker(db, time.Now).ProcessOnce(ctx, 10); err != nil {
		t.Fatal(err)
	}
	wReadyA := webReq(h, "GET", "/dashboard/summary?month="+month+"&attempt=2", nil, cA, true)
	readyABody := wReadyA.Body.String()
	if wReadyA.Code != 200 || strings.Contains(readyABody, `hx-trigger="load delay:5s"`) || strings.Contains(readyABody, `data-poll="true"`) || !strings.Contains(readyABody, `id="dashboard-summary"`) {
		t.Fatalf("expected ready clinic A summary to stop polling: code=%d body=%s", wReadyA.Code, readyABody)
	}
	wStillB := webReq(h, "GET", "/dashboard/summary?month="+month+"&attempt=0", nil, cB, true)
	if wStillB.Code != 200 || !strings.Contains(wStillB.Body.String(), `hx-trigger="load delay:5s"`) {
		t.Fatalf("expected clinic B summary to remain pending/polling (scope isolation): code=%d", wStillB.Code)
	}
	if sumB.ClinicID == sumA.ClinicID {
		t.Fatal("clinics must differ")
	}

	// Admin summary: pending without MFA is denied; with MFA polls while pending and stops when ready.
	if err := store.Create(ctx, "Admin Temp", "admin-poll@example.test", pass); err != nil {
		t.Fatal(err)
	}
	adminID, err := store.AccountByEmail(ctx, "admin-poll@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.GrantPlatformRole(ctx, adminID, true, true); err != nil {
		t.Fatal(err)
	}
	cAdmNoMFA := loginCookie(t, h, "admin-poll@example.test", pass)
	if w := webReq(h, "GET", "/admin/dashboard/summary?month="+month, nil, cAdmNoMFA, true); w.Code != 403 {
		t.Fatalf("expected 403 for platform admin without MFA on /admin/dashboard/summary, got %d", w.Code)
	}
	cAdm := enableMFAForTest(t, h, "admin-poll@example.test", pass)
	wAdmPend := webReq(h, "GET", "/admin/dashboard/summary?month="+month+"&attempt=0", nil, cAdm, true)
	if wAdmPend.Code != 200 || !strings.Contains(wAdmPend.Body.String(), `hx-get="/admin/dashboard/summary?month=`+month+`&amp;attempt=1"`) {
		t.Fatalf("expected pending /admin/dashboard/summary to poll: code=%d", wAdmPend.Code)
	}
	// Process dirty admin period -> stops polling.
	if err := markDirtyTest(ctx, db, dashboard.KindAdminPeriod, "monthly", monthBucket); err != nil {
		t.Fatal(err)
	}
	if _, err := dashboard.NewWorker(db, time.Now).ProcessOnce(ctx, 10); err != nil {
		t.Fatal(err)
	}
	wAdmReady := webReq(h, "GET", "/admin/dashboard/summary?month="+month+"&attempt=1", nil, cAdm, true)
	if wAdmReady.Code != 200 || strings.Contains(wAdmReady.Body.String(), `hx-trigger="load delay:5s"`) || !strings.Contains(wAdmReady.Body.String(), `id="admin-summary"`) {
		t.Fatalf("expected ready /admin/dashboard/summary to stop polling: code=%d", wAdmReady.Code)
	}
}
