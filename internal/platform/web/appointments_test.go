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

func TestAppointmentsHTTPFlowsAndIsolation(t *testing.T) {
	db, store, h, _ := openWebTestDBWithLogs(t, "studio_web_appointments")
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
	profID, err := catStore.CreateProfessional(ctx, sumA.ClinicID, sumA.AccountID, "Dra. Sofia", 0)
	if err != nil {
		t.Fatal(err)
	}
	svcID, err := catStore.CreateItem(ctx, sumA.ClinicID, sumA.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Hidratação", PriceCents: 15000, DurationMinutes: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	clStore := clients.NewStore(db)
	clientID, err := clStore.Create(ctx, sumA.ClinicID, sumA.AccountID, clients.Input{Name: "Beatriz <script>x</script>"})
	if err != nil {
		t.Fatal(err)
	}

	// GET / and GET /appointments?view=day&date=2026-12-20 allowed for owner, operator, finance.
	for name, ck := range map[string]*http.Cookie{"owner": cA, "operator": cOp, "finance": cFin} {
		w := webReq(h, "GET", "/appointments?view=day&date=2026-12-20", nil, ck, false)
		if w.Code != 200 {
			t.Fatalf("%s GET /appointments expected 200, got %d", name, w.Code)
		}
	}

	// Finance-only rejected on POST /appointments.
	bookForm := url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"service_id":      {strconv.FormatInt(svcID, 10)},
		"date":            {"2026-12-20"},
		"start_time":      {"09:00"},
		"end_time":        {"10:00"},
		"notes":           {"OBS_APPT_<img src=x>"},
	}
	if w := webReq(h, "POST", "/appointments", bookForm, cFin, false); w.Code != 403 || w.Header().Get("X-Error-Code") != string(fault.CodeForbidden) {
		t.Fatalf("finance-only expected 403 FORBIDDEN booking, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	// Operator books valid appointment.
	if w := webReq(h, "POST", "/appointments", bookForm, cOp, false); w.Code != 303 {
		t.Fatalf("operator expected 303 booking appointment, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	// Overlapping booking returns 409 SCHEDULE_CONFLICT.
	if w := webReq(h, "POST", "/appointments", bookForm, cA, false); w.Code != 409 || w.Header().Get("X-Error-Code") != string(fault.CodeScheduleConflict) {
		t.Fatalf("expected 409 SCHEDULE_CONFLICT, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	var apptID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM appointments WHERE clinic_id=$1 LIMIT 1", sumA.ClinicID).Scan(&apptID); err != nil {
		t.Fatal(err)
	}

	// Agenda list displays escaped client name, and week view works too.
	dayW := webReq(h, "GET", "/appointments?view=day&date=2026-12-20", nil, cA, false)
	if dayW.Code != 200 || !strings.Contains(dayW.Body.String(), "Beatriz &lt;script&gt;x&lt;/script&gt;") || strings.Contains(dayW.Body.String(), "<script>x</script>") {
		t.Fatalf("expected escaped appointment client in day view, status=%d", dayW.Code)
	}
	weekW := webReq(h, "GET", "/appointments?view=week&date=2026-12-20", nil, cA, false)
	if weekW.Code != 200 || !strings.Contains(weekW.Body.String(), "Beatriz &lt;script&gt;x&lt;/script&gt;") {
		t.Fatalf("expected appointment in week view, status=%d", weekW.Code)
	}

	// Lazy HTMX detail fragment vs full page fallback vs cross-clinic 404 vs anon 401.
	idStr := strconv.FormatInt(apptID, 10)
	fragW := webReq(h, "GET", "/appointments/"+idStr+"/detail", nil, cA, true)
	if fragW.Code != 200 || !strings.Contains(fragW.Body.String(), "OBS_APPT_&lt;img src=x&gt;") || strings.Contains(fragW.Body.String(), `id="shell"`) {
		t.Fatalf("expected lazy appointment detail fragment, status=%d", fragW.Code)
	}
	if w := webReq(h, "GET", "/appointments/"+idStr+"/detail", nil, cB, true); w.Code != 404 {
		t.Fatalf("expected 404 foreign appointment detail, got %d", w.Code)
	}
	if w := webReq(h, "GET", "/appointments/"+idStr+"/detail", nil, nil, true); w.Code != 401 || w.Header().Get("HX-Redirect") != "/login" {
		t.Fatalf("expected 401 HX-Redirect for anon detail, got %d", w.Code)
	}
	fullW := webReq(h, "GET", "/appointments/"+idStr, nil, cA, false)
	if fullW.Code != 200 || strings.Count(fullW.Body.String(), `id="shell"`) != 1 {
		t.Fatalf("expected full appointment detail page fallback, status=%d", fullW.Code)
	}

	editPath := "/appointments/" + idStr + "/edit"
	listContext := "?view=list&date=2026-12-20&professional_id=" + strconv.FormatInt(profID, 10)
	if w := webReq(h, "GET", editPath+listContext, nil, cOp, true); w.Code != 200 || !strings.Contains(w.Body.String(), "OBS_APPT_&lt;img src=x&gt;") || strings.Contains(w.Body.String(), `id="shell"`) {
		t.Fatalf("expected prefilled appointment edit fragment, got %d", w.Code)
	}
	if w := webReq(h, "GET", editPath+listContext, nil, cOp, false); w.Code != 200 || strings.Count(w.Body.String(), `id="shell"`) != 1 {
		t.Fatalf("expected standalone appointment edit page, got %d", w.Code)
	}
	list := webReq(h, "GET", "/appointments"+listContext, nil, cOp, false)
	if list.Code != 200 || !strings.Contains(list.Body.String(), editPath+"?") {
		t.Fatalf("expected edit link in agenda list, got %d", list.Code)
	}
	replacement, err := catStore.CreateItem(ctx, sumA.ClinicID, sumA.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Massagem", PriceCents: 10000, DurationMinutes: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	editForm := url.Values{"service_id": {strconv.FormatInt(replacement, 10)}, "notes": {"Observação corrigida"}}
	for _, access := range []struct {
		cookie *http.Cookie
		status int
	}{{cFin, 403}, {cB, 404}} {
		for _, method := range []string{"GET", "POST"} {
			if w := webReq(h, method, editPath+listContext, editForm, access.cookie, true); w.Code != access.status {
				t.Fatalf("%s expected %d denying appointment edit, got %d", method, access.status, w.Code)
			}
		}
	}
	for _, form := range []url.Values{
		{"service_id": {"999999"}, "notes": {"Preservar observação"}},
		{"service_id": {strconv.FormatInt(replacement, 10)}, "notes": {strings.Repeat("x", 1001)}},
	} {
		w := webReq(h, "POST", editPath+listContext, form, cOp, true)
		if (w.Code != 400 && w.Code != 409) || w.Header().Get("X-Error-Fragment") != "1" || !strings.Contains(w.Body.String(), form.Get("notes")) {
			t.Fatalf("expected inline validation retaining observations, got %d", w.Code)
		}
	}
	w := webReq(h, "POST", editPath+listContext, editForm, cOp, true)
	if w.Code != 200 || w.Header().Get("HX-Retarget") != "#agenda-results" || !strings.Contains(w.Body.String(), "Massagem") {
		t.Fatalf("expected updated filtered list, got %d", w.Code)
	}
	w = webReq(h, "POST", editPath+listContext, editForm, cOp, false)
	if w.Code != 303 || w.Header().Get("Location") != "/appointments"+listContext {
		t.Fatalf("expected HTML replay to redirect back to agenda, got %d %s", w.Code, w.Header().Get("Location"))
	}
	var savedNotes, savedStatus string
	var slotPreserved bool
	var audits int
	if err := db.QueryRowContext(ctx, `SELECT notes, status, end_at-start_at = interval '60 minutes',
		(SELECT count(*) FROM audit_events WHERE clinic_id=$1 AND action='appointment.updated' AND resource_id=$2)
		FROM appointments WHERE clinic_id=$1 AND id=$2`, sumA.ClinicID, apptID).Scan(&savedNotes, &savedStatus, &slotPreserved, &audits); err != nil {
		t.Fatal(err)
	}
	if savedNotes != "Observação corrigida" || savedStatus != "scheduled" || !slotPreserved || audits != 1 {
		t.Fatalf("expected correction without rescheduling, status change, or duplicate audit: %q %q %t %d", savedNotes, savedStatus, slotPreserved, audits)
	}

	// State transitions: scheduled -> confirmed -> waiting -> in_progress -> completed.
	if w := webReq(h, "POST", "/appointments/"+idStr+"/transition", url.Values{"status": {"completed"}}, cA, false); w.Code != 409 || w.Header().Get("X-Error-Code") != string(fault.CodeInvalidTransition) {
		t.Fatalf("expected 409 INVALID_TRANSITION skipping steps, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
	if w := webReq(h, "POST", "/appointments/"+idStr+"/transition", url.Values{"status": {"confirmed"}}, cB, false); w.Code != 404 {
		t.Fatalf("expected 404 cross-clinic transition, got %d", w.Code)
	}
	for _, st := range []string{"confirmed", "waiting", "in_progress", "completed"} {
		if w := webReq(h, "POST", "/appointments/"+idStr+"/transition", url.Values{"status": {st}}, cOp, false); w.Code != 303 {
			t.Fatalf("transition to %s failed: %d %s", st, w.Code, w.Header().Get("X-Error-Code"))
		}
	}
	if w := webReq(h, "POST", editPath+listContext, editForm, cOp, true); w.Code != 409 || !strings.Contains(w.Body.String(), "não pode mais ser editado") || strings.Contains(w.Body.String(), `name="service_id"`) {
		t.Fatalf("expected completed appointment to be locked, got %d", w.Code)
	}

	// Reschedule: book another appointment, move it to free slot, verify cross-clinic 404.
	secondForm := url.Values{
		"client_id":       {strconv.FormatInt(clientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"service_id":      {strconv.FormatInt(svcID, 10)},
		"date":            {"2026-12-20"},
		"start_time":      {"11:00"},
		"end_time":        {"12:00"},
	}
	if w := webReq(h, "POST", "/appointments", secondForm, cA, false); w.Code != 303 {
		t.Fatalf("second booking failed: %d", w.Code)
	}
	var secondID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM appointments WHERE clinic_id=$1 AND id<>$2 LIMIT 1", sumA.ClinicID, apptID).Scan(&secondID); err != nil {
		t.Fatal(err)
	}
	reschedForm := url.Values{
		"professional_id": {strconv.FormatInt(profID, 10)},
		"date":            {"2026-12-20"},
		"start_time":      {"14:00"},
		"end_time":        {"15:00"},
		"note":            {"Pedido da cliente"},
	}
	if w := webReq(h, "POST", "/appointments/"+strconv.FormatInt(secondID, 10)+"/reschedule", reschedForm, cB, false); w.Code != 404 {
		t.Fatalf("expected 404 cross-clinic reschedule, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/appointments/"+strconv.FormatInt(secondID, 10)+"/reschedule", reschedForm, cA, false); w.Code != 303 {
		t.Fatalf("reschedule failed: %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
}
