package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"

	"context"
	"estetica/internal/care"
	"estetica/internal/identity"
	"log/slog"
)

func TestCareJourney(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("CARE_LOCAL_MEMBERS", "1:1,1:2,3:3")
	db, s, h := openWebTestDB(t, "care_journey")
	const pass = "synthetic-fixture-only-2026"
	for i, email := range []string{"a@example.test", "b@example.test", "c@example.test"} {
		if err := s.Create(t.Context(), fmt.Sprintf("Office %d", i), email, pass); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("INSERT INTO memberships(clinic_id,account_id,role_operator) VALUES(1,2,true); INSERT INTO clients(clinic_id,name) VALUES(1,'Lia'),(2,'Eva')"); err != nil {
		t.Fatal(err)
	}
	login := func(email string) *http.Cookie { return loginCookie(t, h, email+"@example.test", pass) }
	a, b := login("a"), login("b")
	if _, err := db.Exec("UPDATE sessions SET clinic_id=1 WHERE token=$1", identity.Digest(b.Value)); err != nil {
		t.Fatal(err)
	}
	path := "/clients/1/care"
	check := func(c *http.Cookie, f url.Values, status int) string {
		t.Helper()
		method := "GET"
		if f != nil {
			method = "POST"
		}
		w := webReq(h, method, path, f, c, false)
		if w.Code != status {
			t.Fatalf("%s %s expected %d got %d (%s)", method, path, status, w.Code, w.Header().Get("X-Error-Code"))
		}
		return w.Body.String()
	}
	check(a, nil, 200)
	path = "/clients/2/care"
	check(a, nil, 404)
	path = "/clients/1/care"
	form := url.Values{"action": {"open"}, "key": {"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}, "title": {"Sensitive A", "Sensitive B"}, "category": {"Group A", "Group B"}, "onset": {"six months", "unknown"}, "history": {"former treatment", "none"}, "report": {"private A", "private B"}, "pain": {"0", ""}}
	form["prior_status"] = []string{"yes", "no"}
	form["treatment_1"] = []string{"Session A", "Session B"}
	form["period_1"] = []string{"2025", "early 2026"}
	form["result_1"] = []string{"partial", "unknown"}
	check(a, form, 303)
	check(a, form, 303)
	form.Set("title", "Changed")
	check(a, form, 409)
	var n int
	if err := db.QueryRow("SELECT count(*) FROM care_cases").Scan(&n); err != nil || n != 2 {
		t.Fatalf("case count %d: %v", n, err)
	}
	if strings.Contains(check(b, nil, 200), "Sensitive") {
		t.Fatal("unassigned case exposed")
	}
	var id string
	if err := db.QueryRow("SELECT id FROM care_cases WHERE title='Sensitive A'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	path = "/clients/1/care?case=" + id + "&section=questions"
	check(b, nil, 404)
	check(login("c"), nil, 404)
	path = "/clients/1/care"
	share := url.Values{"action": {"share"}, "case_id": {id}, "target": {"2"}, "role": {"viewer"}}
	check(a, share, 303)
	body := check(b, nil, 200)
	if !strings.Contains(body, "Session B") || !strings.Contains(body, "early 2026") || !strings.Contains(body, "Sensitive A") || strings.Contains(body, "Sensitive B") || strings.Contains(body, "private B") {
		t.Fatal("case visibility mismatch")
	}
	note := url.Values{"action": {"entry"}, "key": {"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}, "case_id": {id}, "comment": {"private comment"}, "satisfaction": {"5"}}
	check(b, note, 403)
	check(b, url.Values{"case_id": {id}, "action": {"answer"}, "appointment": {"1"}, "key": {strings.Repeat("w", 32)}}, 403)
	note.Set("satisfaction", "6")
	check(a, note, 422)
	note.Set("satisfaction", "5")
	check(a, note, 303)
	check(a, note, 303)
	if strings.Contains(check(b, nil, 200), "private comment") {
		t.Fatal("entry loaded on intake")
	}

	path = "/clients/1/care?case=" + id + "&section=documents"
	check(b, nil, 403)
	path = "/clients/1/care?case=" + id + "&gallery=1"
	check(b, nil, 403)
	path = "/clients/1/care?case=" + id + "&section=entries"
	if !strings.Contains(check(b, nil, 200), "private comment") {
		t.Fatal("shared entry missing")
	}
	path = "/clients/1/care"
	share.Set("role", "revoke")
	check(a, share, 303)
	if strings.Contains(check(b, nil, 200), "private comment") {
		t.Fatal("revocation failed")
	}
	path = "/clients/1/care?case=" + id + "&section=entries"
	check(b, nil, 404)
	path = "/clients/1/care"
	check(b, note, 404)
	check(login("c"), nil, 404)
	if _, err := db.Exec("UPDATE care_entries SET kind='plan'"); err == nil {
		t.Fatal("final record altered")
	}
	// Independent requests must not silently overwrite the plan.
	statuses := make(chan int, 2)
	start := make(chan struct{})
	for _, key := range []string{"c", "d"} {
		go func(k string) {
			<-start
			w := webReq(h, "POST", path, url.Values{"case_id": {id}, "key": {strings.Repeat(k, 32)}, "action": {"plan"}, "version": {"1"}, "plan": {"Plan " + k}}, a, false)
			statuses <- w.Code
		}(key)
	}
	close(start)
	x, y := <-statuses, <-statuses
	if !(x == 303 && y == 409 || y == 303 && x == 409) {
		t.Fatalf("concurrent statuses %d and %d", x, y)
	}
	share.Set("role", "editor")
	check(a, share, 303)
	note.Set("key", strings.Repeat("e", 32))
	check(b, note, 303)
	if err := db.QueryRow("SELECT count(*) FROM care_entries WHERE kind='note'").Scan(&n); err != nil || n != 2 {
		t.Fatalf("notes=%d err=%v", n, err)
	}
	handoff := url.Values{"case_id": {id}, "action": {"handoff"}, "document": {"Test agreement"}, "version": {"2"}}
	check(b, handoff, 403)
	for _, choice := range []string{"declined", "cancelled", "expired"} {
		res := webReq(h, "POST", path, handoff, a, false)
		if res.Code != 303 || res.Header().Get("Location") != "/signing" {
			t.Fatalf("handoff failed %d", res.Code)
		}
		var sign *http.Cookie
		for _, cookie := range res.Result().Cookies() {
			if cookie.Name == "care_sign" {
				sign = cookie
			}
		}
		if sign == nil || !sign.HttpOnly {
			t.Fatal("missing isolated credential")
		}
		if got := webReq(h, "GET", path, nil, a, false); got.Header().Get("Location") != "/login" {
			t.Fatal("previous credential still active")
		}
		if got := webReq(h, "GET", path, nil, sign, false); got.Header().Get("Location") != "/login" {
			t.Fatal("signer accessed workspace")
		}
		path = "/signing"
		if choice == "expired" {
			if _, err := db.Exec("UPDATE care_documents SET expires=now()-interval '1 minute' WHERE secret_hash IS NOT NULL"); err != nil {
				t.Fatal(err)
			}
			check(sign, nil, 404)
		} else {
			body := check(sign, nil, 200)
			if strings.Contains(body, "private comment") || !strings.Contains(body, "Test agreement") {
				t.Fatal("invalid package")
			}
			check(sign, url.Values{"decision": {"accepted"}, "signer": {"Fake"}, "ink": {"invalid"}}, 422)
			check(sign, url.Values{"decision": {choice}}, 200)
			check(sign, url.Values{"decision": {choice}}, 404)
		}
		path = "/clients/1/care"
		a = login("a")
	}

}

func TestCareBrowser(t *testing.T) {
	if os.Getenv("RUN_BROWSER") != "1" {
		t.Skip("set RUN_BROWSER=1 with Playwright and disposable PostgreSQL")
	}
	t.Setenv("CARE_LOCAL_MEMBERS", "1:1")
	db, h, clinic := newBrowserClinic(t, "Estúdio Aurora", "Alex")
	if _, err := db.Exec("INSERT INTO clients(clinic_id,name) VALUES($1,'Lia Alves')", clinic); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO audit_events(clinic_id,actor_account_id,action,resource_type,resource_id,created_at)
 SELECT $1,1,'client.updated','client',1,now()-i*interval '1 day' FROM generate_series(1,28) i`, clinic); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO clients(clinic_id,name) VALUES(1,'Client A'),(1,'Client B');
 INSERT INTO appointments(clinic_id,client_id,professional_id,service_id,start_at,end_at,status)
 SELECT 1,n,1,1,now()+n*interval '1 day',now()+n*interval '1 day'+interval '1 hour','waiting' FROM generate_series(2,3) n ORDER BY n`); err != nil {
		t.Fatal(err)
	}
	workerCtx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); care.Store{DB: db, Members: "1:1"}.RunMedia(workerCtx, slog.Default()) }()
	defer func() { stop(); <-done }()
	server := httptest.NewServer(h)
	defer server.Close()
	cmd := exec.CommandContext(t.Context(), "python3", "../../../tests/browser/care.py", server.URL)
	cmd.Env = append(os.Environ(), "FIXTURE_LOGIN="+browserEmail, "FIXTURE_PASSWORD="+browserPassword)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow("SELECT count(*) FROM care_documents WHERE decision='accepted' AND secret_hash IS NULL AND length(ink)>0").Scan(&count); err != nil || count != 1 {
		t.Fatalf("invalid signed count %d: %v", count, err)
	}
}

func TestCaseVisitProgress(t *testing.T) {
	t.Setenv("CARE_LOCAL_MEMBERS", "1:1")
	db, h, _ := newBrowserClinic(t, "Synthetic", "Professional")
	if _, err := db.Exec(`INSERT INTO clients(clinic_id,name) VALUES(1,'One'),(1,'Two');
 INSERT INTO appointments(clinic_id,client_id,professional_id,service_id,start_at,end_at,status)
 SELECT 1,client,1,1,now()+n*interval '1 day',now()+n*interval '1 day'+interval '1 hour',state
 FROM (VALUES(1,1,'completed'),(2,1,'waiting'),(3,2,'completed'),(4,1,'cancelled'),(5,1,'scheduled')) s(n,client,state) ORDER BY n`); err != nil {
		t.Fatal(err)
	}
	cookie := loginCookie(t, h, browserEmail, browserPassword)
	const path = "/clients/1/care"
	post := func(form url.Values, ok bool) {
		t.Helper()
		w := webReq(h, "POST", path, form, cookie, false)
		if ok && w.Code != 303 || !ok && (w.Code < 400 || w.Code >= 500) {
			t.Fatalf("action %s: status %d %s", form.Get("action"), w.Code, w.Header().Get("X-Error-Code"))
		}
	}
	post(url.Values{"action": {"open"}, "key": {strings.Repeat("a", 32)}, "title": {"First"}, "category": {"Test"}, "appointment": {"1"}}, true)
	var id string
	if err := db.QueryRow("SELECT id FROM care_cases").Scan(&id); err != nil {
		t.Fatal(err)
	}
	plan := url.Values{"action": {"plan"}, "case_id": {id}, "version": {"1"}, "key": {strings.Repeat("p", 32)}, "plan": {"Goal"}, "sessions": {"3"}, "frequency": {"Weekly"}, "next_visit": {"2027-01-25"}}
	post(plan, true)
	plan.Set("version", "2")
	plan.Set("sessions", "-1")
	plan.Set("key", strings.Repeat("z", 32))
	post(plan, false)
	for _, v := range []string{"3", "4", "5", "2", "2"} {
		post(url.Values{"action": {"link"}, "case_id": {id}, "appointment": {v}, "key": {strings.Repeat(v, 32)}}, v == "2")
		w := webReq(h, "GET", path+"?appointment="+v, nil, cookie, false)
		if v != "2" && (w.Code < 400 || w.Code >= 500) {
			t.Fatalf("unexpected context %s: %d", v, w.Code)
		}
	}
	check := func(want string) {
		t.Helper()
		w := webReq(h, "GET", path+"?appointment=2", nil, cookie, false)
		for _, part := range []string{want, "Weekly", "25/01/2027", "Visita vinculada"} {
			if w.Code != 200 || !strings.Contains(w.Body.String(), part) {
				t.Fatalf("missing %s (%d)", part, w.Code)
			}
		}
	}
	check("1 de 3 sessões")
	if _, err := db.Exec("UPDATE appointments SET status='completed' WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	check("2 de 3 sessões")
	plan.Set("sessions", "7")
	plan.Set("plan", "Alternative")
	plan.Set("version", "1")
	w := webReq(h, "POST", path, plan, cookie, false)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "Alternative") || !strings.Contains(w.Body.String(), "Goal") || !strings.Contains(w.Body.String(), "Revisar alterações") {
		t.Error("missing conflict comparison")
	}
	check("2 de 3 sessões")
	entry := url.Values{"action": {"entry"}, "case_id": {id}, "key": {strings.Repeat("f", 32)}, "appointment": {"2"}, "comment": {"Initial note"}, "batch": {"B123"}, "expiry": {"2027-02-30"}, "satisfaction": {"4"}}
	post(entry, false)
	entry.Set("expiry", "2027-02-12")
	post(entry, true)
	post(entry, true)
	var parent string
	if err := db.QueryRow("SELECT id FROM care_entries WHERE kind='note'").Scan(&parent); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE care_entries SET content='{}' WHERE kind='note'"); err == nil {
		t.Error("mutable progress note")
	}
	correction := url.Values{"action": {"entry"}, "parent": {parent}, "case_id": {id}, "comment": {"Revised note"}, "key": {strings.Repeat("g", 32)}}
	post(correction, false)
	correction.Set("reason", "Transcription")
	post(correction, true)
	post(correction, true)
	overview := webReq(h, "GET", path+"?case="+id, nil, cookie, false).Body.String()
	if !strings.Contains(overview, "4 de 5") || strings.Contains(overview, "Initial note") {
		t.Error("expected satisfaction without note details")
	}
	history := webReq(h, "GET", path+"?case="+id+"&section=entries", nil, cookie, false).Body.String()
	for _, value := range []string{"Initial note", "Revised note", "Transcription", "B123", "Satisfação · 4 / 5", "Reserva · 2"} {
		if strings.Count(history, value) != 1 {
			t.Errorf("expected exactly one occurrence of %s", value)
		}
	}

}
