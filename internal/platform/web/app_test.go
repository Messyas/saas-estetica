package web

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"

	_ "github.com/lib/pq"
)

func TestLogin(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("test PostgreSQL is unavailable")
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
	if e := database.Migrate(context.Background(), db); e != nil {
		t.Fatal(e)
	}
	const email = "teste@example.org"
	const pass = "uma-frase-longa-unica"
	if e := identity.NewStore(db).Create(context.Background(), "Clínica A", email, pass); e != nil {
		t.Fatal(e)
	}
	var issue *fault.Error
	if err := identity.NewStore(db).Create(context.Background(), "Clínica A", email, pass); !errors.As(err, &issue) || issue.Code != fault.CodeAccountAlreadyExists {
		t.Fatalf("expected duplicate account error, got %v", err)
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
			t.Fatalf("%s returned %d, expected %d", path, w.Code, status)
		}
		return w
	}
	req("/", "", "", nil, 303)
	req("/metrics", "", "", nil, 404)
	req("/login", pass, "https://outra.test", nil, 403)
	if w := req("/login", "incorrect", "", nil, 401); w.Header().Get("X-Error-Code") != string(fault.CodeInvalidCredentials) {
		t.Fatal("missing invalid credentials code")
	}
	login := func() *http.Cookie {
		w := req("/login", pass, "", nil, 303)
		c := w.Result().Cookies()[0]
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
			t.Fatal("invalid session cookie attributes")
		}
		return c
	}
	c := login()
	w := req("/", "", "", c, 200)
	if !strings.Contains(w.Body.String(), "Clínica A") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("invalid dashboard response")
	}
	req("/logout", "x", "", c, 303)
	req("/", "", "", c, 303)
	c = login()
	exec("UPDATE sessions SET expires=now()-interval '1 minute'")
	req("/", "", "", c, 303)
	for _, v := range []string{email, pass, c.Value} {
		if strings.Contains(logs.String(), v) {
			t.Fatal("private data leaked in log")
		}
	}
	for i := 0; i < 5; i++ {
		req("/login", "incorreta", "", nil, 401)
	}
	if w := req("/login", pass, "", nil, 429); w.Header().Get("X-Error-Code") != string(fault.CodeRateLimitExceeded) {
		t.Fatal("missing rate limit code")
	}
}
func TestPrivateMetrics(t *testing.T) {
	w := httptest.NewRecorder()
	Metrics(w, httptest.NewRequest("GET", "/metrics", nil))
	for _, key := range []string{"studio_requests_total", "studio_errors_total", "studio_request_seconds_total", "studio_login_rejections_total"} {
		if !strings.Contains(w.Body.String(), key+" ") {
			t.Errorf("missing metric %s", key)
		}
	}
}

func TestStaticAssetRevalidation(t *testing.T) {
	h := New(nil, slog.Default(), false)
	for _, path := range []string{"/assets/ui.css", "/assets/theme.js", "/assets/ui.js", "/assets/js/temporal-picker.js"} {
		t.Run(path, func(t *testing.T) {
			first := httptest.NewRecorder()
			h.ServeHTTP(first, httptest.NewRequest(http.MethodGet, path, nil))
			etag := first.Header().Get("ETag")
			if first.Code != http.StatusOK || etag == "" || first.Body.Len() == 0 {
				t.Fatalf("first response: status=%d etag=%q bytes=%d", first.Code, etag, first.Body.Len())
			}
			request := httptest.NewRequest(http.MethodGet, path, nil)
			request.Header.Set("If-None-Match", etag)
			cached := httptest.NewRecorder()
			h.ServeHTTP(cached, request)
			if cached.Code != http.StatusNotModified || cached.Body.Len() != 0 {
				t.Fatalf("revalidation: status=%d bytes=%d", cached.Code, cached.Body.Len())
			}
			if cached.Header().Get("Cache-Control") != "no-cache" || cached.Header().Get("ETag") != etag {
				t.Fatalf("revalidation headers: cache=%q etag=%q", cached.Header().Get("Cache-Control"), cached.Header().Get("ETag"))
			}
			head := httptest.NewRequest(http.MethodHead, path, nil)
			head.Header.Set("If-None-Match", "W/"+etag)
			headResponse := httptest.NewRecorder()
			h.ServeHTTP(headResponse, head)
			if headResponse.Code != http.StatusNotModified || headResponse.Body.Len() != 0 {
				t.Fatalf("weak HEAD revalidation: status=%d bytes=%d", headResponse.Code, headResponse.Body.Len())
			}
			request.Header.Set("If-None-Match", `"outdated"`)
			changed := httptest.NewRecorder()
			h.ServeHTTP(changed, request)
			if changed.Code != http.StatusOK || changed.Body.Len() == 0 {
				t.Fatalf("outdated tag: status=%d bytes=%d", changed.Code, changed.Body.Len())
			}
		})
	}
}
func TestSessionExpiredHTMX(t *testing.T) {
	h := New(nil, slog.Default(), true)
	r := httptest.NewRequest("GET", "/account", nil)
	r.Header.Set("HX-Request", "true")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 || w.Header().Get("HX-Redirect") != "/login" {
		t.Error("expected HTMX redirect without a database query")
	}
}
