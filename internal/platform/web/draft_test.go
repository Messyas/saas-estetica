package web

import (
	"net/url"
	"regexp"
	"strings"
	"testing"

	"estetica/internal/identity"
)

func TestPrivateIntakeDraft(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("CARE_LOCAL_MEMBERS", "1:1,1:2,2:2")
	db, s, h := openWebTestDB(t, "care_drafts")
	const pass = "synthetic-fixture-only-2026"
	for _, email := range []string{"first@example.test", "second@example.test"} {
		if err := s.Create(t.Context(), "Practice", email, pass); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO clients(clinic_id,name) VALUES(1,'One'),(1,'Other'),(2,'Two');
 INSERT INTO memberships(clinic_id,account_id,role_operator) VALUES(1,2,true)`); err != nil {
		t.Fatal(err)
	}
	a := loginCookie(t, h, "first@example.test", pass)
	b := loginCookie(t, h, "second@example.test", pass)
	if _, err := db.Exec("UPDATE sessions SET clinic_id=2 WHERE token=$1", identity.Digest(b.Value)); err != nil {
		t.Fatal(err)
	}
	const path = "/clients/1/care"
	post := func(f url.Values, want int) string {
		t.Helper()
		w := webReq(h, "POST", path, f, a, false)
		if w.Code != want {
			t.Fatalf("%s expected %d, got %d %s", f.Get("action"), want, w.Code, w.Header().Get("X-Error-Code"))
		}
		return w.Body.String()
	}
	f := url.Values{"action": {"draft"}, "key": {strings.Repeat("a", 32)}, "title": {"Private <area>", "Second"}, "category": {"Test", ""}, "pain": {"0", ""}, "onset_kind": {"approximate", "unknown"}, "onset": {"Two months", ""}, "prior_status": {"yes", "no"}, "treatment_1": {"First", "Next"}, "period_1": {"2022", "2024"}, "result_1": {"", "Better"}}
	post(f, 303)
	post(f, 303)
	var n int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM care_encounters)+(SELECT count(*) FROM care_cases)+(SELECT count(*) FROM care_entries)+(SELECT count(*) FROM care_answers)").Scan(&n); err != nil || n != 0 {
		t.Fatalf("draft created clinical record %d %v", n, err)
	}
	if w := webReq(h, "GET", path, nil, b, false); w.Code != 404 {
		t.Fatalf("wrong clinic %d", w.Code)
	}
	if _, err := db.Exec("UPDATE sessions SET clinic_id=1 WHERE token=$1", identity.Digest(b.Value)); err != nil {
		t.Fatal(err)
	}
	if w := webReq(h, "GET", path, nil, b, false); w.Code != 200 || strings.Contains(w.Body.String(), "Private") {
		t.Fatal("private text visible to peer")
	}
	a = loginCookie(t, h, "first@example.test", pass)
	read := func() string {
		w := webReq(h, "GET", path, nil, a, false)
		if w.Code != 200 {
			t.Fatalf("read status %d", w.Code)
		}
		return w.Body.String()
	}
	version := func() string {
		m := regexp.MustCompile(`name="draft_version" value="([1-9][0-9]*)"`).FindStringSubmatch(read())
		if len(m) != 2 {
			t.Fatal("no draft revision")
		}
		return m[1]
	}
	for _, v := range []string{"Private &lt;area&gt;", "Second", "Two months", "Next", "Better"} {
		if !strings.Contains(read(), v) {
			t.Fatalf("lost %s", v)
		}
	}
	if strings.Contains(webReq(h, "GET", path+"?mode=read", nil, a, false).Body.String(), "Private") {
		t.Fatal("read-only view disclosed draft")
	}
	f.Set("draft_version", version())
	f.Set("action", "open")
	f.Set("key", strings.Repeat("b", 32))
	post(f, 422)
	if version() != f.Get("draft_version") {
		t.Fatal("invalid finalization removed draft")
	}
	f.Set("action", "draft")
	f["category"][1] = "Other"
	results := make(chan int, 2)
	for _, key := range []string{"x", "y"} {
		values := url.Values{}
		for k, v := range f {
			values[k] = v
		}
		values.Set("key", strings.Repeat(key, 32))
		values.Set("report", "Change "+key)
		go func() { results <- webReq(h, "POST", path, values, a, false).Code }()
	}
	counts := map[int]int{}
	for range 2 {
		counts[<-results]++
	}
	if counts[303] != 1 || counts[409] != 1 {
		t.Fatalf("concurrent edits %v", counts)
	}
	f.Set("action", "open")
	f.Set("report", "Unpublished")
	if body := post(f, 409); !strings.Contains(body, "Unpublished") || !strings.Contains(body, "Change ") {
		t.Fatal("missing conflict review")
	}
	f.Set("draft_version", version())
	post(f, 303)
	post(f, 303)
	f.Set("key", strings.Repeat("z", 32))
	post(f, 409)
	if err := db.QueryRow(`SELECT count(*) FROM care_cases WHERE (pain=0 AND onset_kind='approximate') OR (pain IS NULL AND onset_kind='unknown')`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("incorrect cases %d %v", n, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM care_drafts").Scan(&n); err != nil || n != 0 {
		t.Fatalf("draft retained %d %v", n, err)
	}
}

func TestDraftVisitLifecycle(t *testing.T) {
	t.Setenv("CARE_LOCAL_MEMBERS", "1:1")
	db, h, _ := newBrowserClinic(t, "Synthetic", "Alex")
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO clients(clinic_id,name) VALUES(1,'One'),(1,'Two');
 INSERT INTO appointments(clinic_id,client_id,professional_id,service_id,start_at,end_at,status)
 SELECT 1,client,1,1,now()+n*interval '1 day',now()+n*interval '1 day'+interval '1 hour',state
 FROM (VALUES(1,1,'waiting'),(2,1,'waiting'),(3,2,'completed'),(4,1,'cancelled')) s(n,client,state) ORDER BY n`)
	c := loginCookie(t, h, browserEmail, browserPassword)
	const path = "/clients/1/care"
	f := url.Values{"action": {"draft"}, "key": {strings.Repeat("a", 32)}, "title": {"Restricted"}, "onset_kind": {"exact"}, "onset": {"2026-02-30"}, "appointment": {"1"}}
	post := func(status int) {
		t.Helper()
		if w := webReq(h, "POST", path, f, c, false); w.Code != status {
			t.Fatalf("expected %d, got %d %s", status, w.Code, w.Header().Get("X-Error-Code"))
		}
	}
	post(422)
	f.Set("onset", "2026-02-12")
	f.Set("appointment", "3")
	post(404)
	f.Set("appointment", "4")
	post(409)
	f.Set("appointment", "1")
	post(303)
	read := func(suffix string) string {
		t.Helper()
		w := webReq(h, "GET", path+suffix, nil, c, false)
		if w.Code != 200 {
			t.Fatalf("read status %d", w.Code)
		}
		return w.Body.String()
	}
	if strings.Contains(read(""), "Restricted") || strings.Contains(read("?appointment=2"), "Restricted") {
		t.Fatal("draft visible outside visit")
	}
	version := func() string {
		m := regexp.MustCompile(`name="draft_version" value="([1-9][0-9]*)"`).FindStringSubmatch(read("?appointment=1"))
		if len(m) != 2 {
			t.Fatal("missing version")
		}
		return m[1]
	}
	first := version()
	f.Set("draft_version", first)
	f.Set("key", strings.Repeat("b", 32))
	f.Set("action", "discard")
	post(303)
	post(303)
	if strings.Contains(read("?appointment=1"), "Restricted") {
		t.Fatal("discarded draft visible")
	}
	f.Set("action", "draft")
	f.Set("key", strings.Repeat("c", 32))
	f.Set("draft_version", "0")
	post(303)
	if version() == first {
		t.Fatal("reused revision")
	}
	f.Set("draft_version", first)
	f.Set("key", strings.Repeat("d", 32))
	post(409)
	f.Set("draft_version", version())
	exec("UPDATE clients SET active=false WHERE id=1")
	if strings.Contains(read("?appointment=1"), "Restricted") {
		t.Fatal("archived draft visible")
	}
	post(403)
	exec("UPDATE clients SET active=true WHERE id=1; UPDATE memberships SET active=false WHERE account_id=1")
	for _, method := range []string{"GET", "POST"} {
		w := webReq(h, method, path+"?appointment=1", f, c, false)
		if w.Code == 200 || w.Code == 303 && w.Header().Get("Location") == path+"?appointment=1" || strings.Contains(w.Body.String(), "Restricted") {
			t.Fatalf("revoked access: %s", method)
		}
	}
	var revision string
	if err := db.QueryRow("SELECT revision FROM care_drafts").Scan(&revision); err != nil || revision != f.Get("draft_version") {
		t.Fatalf("revoked draft changed %q %v", revision, err)
	}
}
