package web

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestQuestionnaireVersions(t *testing.T) {
	t.Setenv("CARE_LOCAL_MEMBERS", "1:1")
	db, h, _ := newBrowserClinic(t, "Synthetic", "Alex")
	if _, err := db.Exec(`INSERT INTO clients(clinic_id,name) VALUES(1,'One'),(1,'Two');
 INSERT INTO appointments(clinic_id,client_id,professional_id,service_id,start_at,end_at,status)
 SELECT 1,client,1,1,now()+n*interval '1 day',now()+n*interval '1 day'+interval '1 hour','completed'
 FROM (VALUES(1,1),(2,1),(3,2),(4,1),(5,1),(6,1),(7,1),(8,1)) s(n,client) ORDER BY n`); err != nil {
		t.Fatal(err)
	}
	c := loginCookie(t, h, browserEmail, browserPassword)
	const path = "/clients/1/care"
	post := func(f url.Values, status int) {
		t.Helper()
		w := webReq(h, "POST", path, f, c, false)
		if w.Code != status {
			t.Fatalf("%s: expected %d, got %d %s", f.Get("action"), status, w.Code, w.Header().Get("X-Error-Code"))
		}
	}
	post(url.Values{"action": {"open"}, "key": {strings.Repeat("o", 32)}, "title": {"Case"}, "category": {"Test"}, "appointment": {"1"}}, 303)
	var id string
	if err := db.QueryRow("SELECT id FROM care_cases").Scan(&id); err != nil {
		t.Fatal(err)
	}
	link := url.Values{"action": {"link"}, "case_id": {id}, "appointment": {"2"}, "key": {strings.Repeat("l", 32)}}
	post(link, 303)
	get := func(suffix string) string {
		t.Helper()
		w := webReq(h, "GET", path+"?case="+id+"&section=questions"+suffix, nil, c, false)
		if w.Code != 200 {
			t.Fatalf("questionnaire status %d", w.Code)
		}
		return w.Body.String()
	}
	if !strings.Contains(get("&appointment=1&mode=read"), "section=questions&amp;mode=read&amp;appointment=1") {
		t.Error("navigation dropped read or appointment context")
	}
	if !strings.Contains(get("&appointment=1"), "Alergias relatadas") {
		t.Fatal("missing original question")
	}
	f := url.Values{"action": {"answer"}, "case_id": {id}, "appointment": {"1"}, "key": {strings.Repeat("a", 32)}, "model": {"1"}, "service": {"1"}, "answer_allergies": {"yes"}, "answer_medications": {"no"}, "answer_interventions": {"unknown"}, "answer_restrictions": {"declined"}, "answer_onset": {"approximate"}, "detail_onset": {"Three months"}, "answer_course": {"unknown"}}
	invalid := webReq(h, "POST", path, f, c, false)
	if invalid.Code != 422 || !strings.Contains(invalid.Body.String(), "Three months") || !strings.Contains(invalid.Body.String(), "Revise os campos") {
		t.Error("missing recovery form")
	}
	f.Set("detail_allergies", "Synthetic <tag>")
	f.Set("detail_medications", "Unexpected")
	post(f, 422)
	f.Del("detail_medications")
	f.Set("answer_extra", "no")
	post(f, 422)
	f.Del("answer_extra")
	f.Set("service", "2")
	post(f, 409)
	f.Set("service", "1")
	for _, v := range []string{"3", "4"} {
		f.Set("appointment", v)
		post(f, 404)
	}
	f.Set("appointment", "1")
	post(f, 303)
	post(f, 303)
	f.Set("key", strings.Repeat("b", 32))
	post(f, 409)
	if _, err := db.Exec(`UPDATE catalog_items SET name='Updated' WHERE id=1;
 INSERT INTO care_questionnaires(clinic_id,service_id,revision,definition)
 SELECT 1,1,2,jsonb_set(definition,'{questions,0,label}','"New wording"') FROM care_questionnaires WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	f.Set("appointment", "2")
	post(f, 409)
	current := get("&appointment=2")
	for _, part := range []string{"New wording", "Alergias relatadas", "Facial", "Updated", "Synthetic &lt;tag&gt;", "Three months"} {
		if !strings.Contains(current, part) {
			t.Fatalf("missing %s", part)
		}
	}
	f.Set("model", "2")
	f.Set("detail_allergies", "New response")
	done := make(chan int, 2)
	for _, key := range []string{"x", "y"} {
		other := url.Values{}
		for k, v := range f {
			other[k] = v
		}
		other.Set("key", strings.Repeat(key, 32))
		go func() { done <- webReq(h, "POST", path, other, c, false).Code }()
	}
	statuses := map[int]int{}
	for range 2 {
		statuses[<-done]++
	}
	if statuses[303] != 1 || statuses[409] != 1 {
		t.Fatalf("two tabs %v", statuses)
	}
	history := get("")
	if strings.Count(history, "Synthetic &lt;tag&gt;") != 1 || strings.Count(history, "New response") != 1 || strings.Contains(history, "<tag>") {
		t.Fatal("incorrect response history")
	}
	if strings.Contains(get("&appointment=2&mode=read"), "name=\"answer_") {
		t.Fatal("read mode exposed answer controls")
	}
	for i := 5; i <= 8; i++ {
		n := strconv.Itoa(i)
		link.Set("appointment", n)
		link.Set("key", "L"+strings.Repeat(n, 32))
		post(link, 303)
		f.Set("appointment", n)
		f.Set("key", "F"+strings.Repeat(n, 32))
		f.Set("detail_allergies", "Visit "+n)
		post(f, 303)
	}
	first := get("")
	cursor := regexp.MustCompile("older=([a-zA-Z0-9_.-]+)").FindStringSubmatch(first)
	if len(cursor) != 2 || strings.Contains(first, "Synthetic &lt;tag&gt;") || !strings.Contains(first, "New response") {
		t.Fatal("unbounded answer history")
	}
	older := get("&older=" + cursor[1])
	if !strings.Contains(older, "Synthetic &lt;tag&gt;") || strings.Contains(older, "New response") {
		t.Fatal("skipped or repeated response")
	}
	if r := webReq(h, "GET", path+"?case="+id+"&section=entries&older="+cursor[1], nil, c, false); r.Code == 200 {
		t.Fatal("answer cursor accepted for notes")
	}
	if r := webReq(h, "GET", path+"?case="+id, nil, c, false); r.Code != 200 || strings.Contains(r.Body.String(), "New response") {
		t.Fatal("answers leaked to intake")
	}
	if _, err := db.Exec("UPDATE memberships SET active=false WHERE clinic_id=1 AND account_id=1"); err != nil {
		t.Fatal(err)
	}
	denied := webReq(h, "GET", path+"?case="+id+"&section=questions", nil, c, false)
	if denied.Code == 200 || strings.Contains(denied.Body.String(), "New response") {
		t.Fatal("revoked session returned history")
	}
	if _, err := db.Exec("DELETE FROM care_answers"); err == nil {
		t.Fatal("mutable answer")
	}
	if _, err := db.Exec("UPDATE care_questionnaires SET revision=9"); err == nil {
		t.Fatal("mutable definition")
	}
}
