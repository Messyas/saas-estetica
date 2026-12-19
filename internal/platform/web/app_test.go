package web

import (
	"bytes"
	"database/sql"
	_ "github.com/lib/pq"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestLogin(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("PostgreSQL de teste ausente")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	exec := func(q string) {
		t.Helper()
		if _, e := db.Exec(q); e != nil {
			t.Fatal(e)
		}
	}
	exec("CREATE SCHEMA test_studio")
	defer exec("DROP SCHEMA test_studio CASCADE")
	exec("SET search_path=test_studio")
	if e := Migrate(db); e != nil {
		t.Fatal(e)
	}
	const email = "teste@example.org"
	const pass = "uma-frase-longa-unica"
	if e := Create(db, "Clínica A", email, pass); e != nil {
		t.Fatal(e)
	}
	if Create(db, "Clínica A", email, pass) == nil {
		t.Fatal("duplicado")
	}
	var logs bytes.Buffer
	h := New(db, slog.New(slog.NewJSONHandler(&logs, nil)), true)
	req := func(path, p, origin string, c *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		m := "GET"
		if p != "" {
			m = "POST"
		}
		r := httptest.NewRequest(m, "https://crm.test"+path, strings.NewReader(url.Values{"email": {email}, "password": {p}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %d esperado %d", path, w.Code, status)
		}
		return w
	}
	req("/", "", "", nil, 303)
	req("/metrics", "", "", nil, 404)
	req("/login", pass, "https://outra.test", nil, 403)
	req("/login", "errada", "", nil, 401)
	login := func() *http.Cookie {
		w := req("/login", pass, "", nil, 303)
		c := w.Result().Cookies()[0]
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
			t.Fatal("cookie")
		}
		return c
	}
	c := login()
	w := req("/", "", "", c, 200)
	if !strings.Contains(w.Body.String(), "Clínica A") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("painel")
	}
	req("/logout", "x", "", c, 303)
	req("/", "", "", c, 303)
	c = login()
	exec("UPDATE sessions SET expires=now()-interval '1 minute'")
	req("/", "", "", c, 303)
	for _, v := range []string{email, pass, c.Value} {
		if strings.Contains(logs.String(), v) {
			t.Fatal("dado privado no log")
		}
	}
	for i := 0; i < 5; i++ {
		req("/login", "incorreta", "", nil, 401)
	}
	req("/login", pass, "", nil, 429)
}
func TestPrivateMetrics(t *testing.T) {
	w := httptest.NewRecorder()
	Metrics(w, httptest.NewRequest("GET", "/metrics", nil))
	for _, key := range []string{"studio_requests_total", "studio_errors_total", "studio_request_seconds_total", "studio_login_rejections_total"} {
		if !strings.Contains(w.Body.String(), key+" ") {
			t.Errorf("métrica ausente %s", key)
		}
	}
}
func TestSessionExpiredHTMX(t *testing.T) {
	h := New(nil, slog.Default(), true)
	r := httptest.NewRequest("GET", "/conta", nil)
	r.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 || w.Header().Get("HX-Redirect") != "/login" {
		t.Error("esperado redirecionamento HTMX sem banco")
	}
}
