package web

import (
	"bytes"
	"estetica/internal/care"
	"estetica/internal/identity"
	"fmt"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestConcurrentCareUploads(t *testing.T) {
	t.Setenv("CARE_LOCAL_MEMBERS", "1:1,1:2")
	db, h, clinic := newBrowserClinic(t, "Media")
	if _, err := db.Exec("INSERT INTO clients(clinic_id,name) VALUES($1,'Lia')", clinic); err != nil {
		t.Fatal(err)
	}
	c := loginCookie(t, h, browserEmail, browserPassword)
	const path = "/clients/1/care"
	form := url.Values{"action": {"open"}, "key": {strings.Repeat("a", 32)}, "title": {"A"}, "category": {"Test"}}
	if r := webReq(h, "POST", path, form, c, false); r.Code != 303 {
		t.Fatal(r.Code)
	}
	var id string
	if err := db.QueryRow("SELECT id FROM care_cases").Scan(&id); err != nil {
		t.Fatal(err)
	}
	const email = "second@example.test"
	if err := identity.NewStore(db).Create(t.Context(), "Other", email, browserPassword); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO memberships(clinic_id,account_id,role_operator) VALUES(1,2,true)"); err != nil {
		t.Fatal(err)
	}
	second := loginCookie(t, h, email, browserPassword)
	if _, err := db.Exec("UPDATE sessions SET clinic_id=1 WHERE token=$1", identity.Digest(second.Value)); err != nil {
		t.Fatal(err)
	}
	form.Set("key", strings.Repeat("b", 32))
	if r := webReq(h, "POST", path, form, second, false); r.Code != 303 {
		t.Fatal(r.Code)
	}
	var otherID string
	if err := db.QueryRow("SELECT id FROM care_cases WHERE owner_id=2").Scan(&otherID); err != nil {
		t.Fatal(err)
	}
	var photo bytes.Buffer
	if err := png.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 540, 360))); err != nil {
		t.Fatal(err)
	}
	submit := func(c *http.Cookie, id string, key string, count int, raw []byte) int {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for _, p := range [][2]string{{"action", "media"}, {"key", key}, {"case_id", id}, {"phase", "before"}, {"caption", "synthetic"}, {"authorized", "yes"}} {
			if err := w.WriteField(p[0], p[1]); err != nil {
				t.Error(err)
				return 0
			}
		}
		for i := 0; i < count; i++ {
			f, err := w.CreateFormFile("photos", "sample.png")
			if err != nil {
				t.Error(err)
				return 0
			}
			if _, err = f.Write(raw); err != nil {
				t.Error(err)
				return 0
			}
		}
		if err := w.Close(); err != nil {
			t.Error(err)
			return 0
		}
		r := httptest.NewRequest("POST", "https://crm.test"+path, &buf)
		r.AddCookie(c)
		r.Header.Set("Content-Type", w.FormDataContentType())
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Code
	}
	send := func(k string, n int, b []byte) int { return submit(c, id, k, n, b) }
	key := strings.Repeat("k", 32)
	if got := send(key, 6, photo.Bytes()); got != http.StatusSeeOther {
		t.Fatalf("batch of six: %d", got)
	}
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Go(func() {
			k := fmt.Sprintf("%032d", i/2)
			cookie, target := c, id
			if i/2 == 1 {
				cookie, target = second, otherID
			}
			if got := submit(cookie, target, k, 1, photo.Bytes()); got != 303 {
				t.Errorf("concurrent submission: %d", got)
			}
		})
	}
	wg.Wait()
	if got := send(key, 2, photo.Bytes()); got != 409 {
		t.Fatalf("conflicting replay: %d", got)
	}
	if got := send(strings.Repeat("f", 32), 1, []byte("bad")); got != 422 {
		t.Fatalf("invalid image: %d", got)
	}
	var pending, ready int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM care_media_jobs),(SELECT count(*) FROM care_assets)").Scan(&pending, &ready); err != nil || pending != 9 || ready != 0 {
		t.Fatalf("queue=%d assets=%d err=%v", pending, ready, err)
	}

	if _, err := db.Exec("UPDATE care_media_jobs SET state='processing',lease='expired',due_at=now()-interval '1 minute' WHERE id=(SELECT min(id) FROM care_media_jobs)"); err != nil {
		t.Fatal(err)
	}
	store := care.Store{DB: db, Members: "1:1,1:2"}
	for range 2 {
		wg.Go(func() {
			for {
				worked, err := store.ProcessPhoto(t.Context())
				if err != nil {
					t.Error(err)
					return
				}
				if !worked {
					return
				}
			}
		})
	}
	wg.Wait()
	if err := db.QueryRow("SELECT (SELECT count(*) FROM care_media_jobs),(SELECT count(*) FROM care_assets WHERE mime='image/avif' AND width=540 AND height=360 AND thumbnail IS NOT NULL)").Scan(&pending, &ready); err != nil || pending != 0 || ready != 9 {
		t.Fatalf("after workers queue=%d assets=%d err=%v", pending, ready, err)
	}
	var asset string
	if err := db.QueryRow("SELECT id FROM care_assets WHERE author_id=1 LIMIT 1").Scan(&asset); err != nil {
		t.Fatal(err)
	}
	endpoint := path + "/media/" + asset + "?case=" + id
	for _, suffix := range []string{"", "&thumb=1"} {
		if res := webReq(h, "GET", endpoint+suffix, nil, second, false); res.Code != 403 && res.Code != 404 {
			t.Fatalf("unassigned account received %d", res.Code)
		}
	}
	if err := db.QueryRow("SELECT count(*) FROM care_assets WHERE author_id=2 AND case_id=$1", otherID).Scan(&ready); err != nil || ready != 1 {
		t.Fatalf("second account assets=%d err=%v", ready, err)
	}
	for suffix, mime := range map[string]string{"": "image/avif", "&thumb=1": "image/webp"} {
		res := webReq(h, "GET", endpoint+suffix, nil, c, false)
		if res.Code != 200 || res.Header().Get("Content-Type") != mime {
			t.Fatalf("response %d type %s", res.Code, res.Header().Get("Content-Type"))
		}
		decoded, _, err := image.Decode(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if suffix != "" && decoded.Bounds().Dx() != 400 {
			t.Fatal("incorrect thumbnail size")
		}
	}
	// Header is valid but the body is truncated. Reject asynchronously, erase the source.
	if got := send(strings.Repeat("t", 32), 1, photo.Bytes()[:40]); got != 303 {
		t.Fatalf("staging truncated body: %d", got)
	}
	if worked, err := store.ProcessPhoto(t.Context()); !worked || err != nil {
		t.Fatalf("decode rejection: %v %v", worked, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM care_media_jobs WHERE state='failed' AND source IS NULL").Scan(&pending); err != nil || pending != 1 {
		t.Fatalf("failed source cleanup: %d %v", pending, err)
	}
}
