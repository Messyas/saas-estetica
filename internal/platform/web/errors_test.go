package web

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	_ "github.com/lib/pq"
)

func TestErrorContracts(t *testing.T) {
	var logs bytes.Buffer
	db, err := sql.Open("postgres", os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	handler := New(db, slog.New(slog.NewJSONHandler(&logs, nil)), true)
	for _, tc := range []struct {
		path   string
		status int
		code   string
	}{
		{"/health/ready", 503, "DATABASE_UNAVAILABLE"},
		{"/missing", 404, "RESOURCE_NOT_FOUND"},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.status || w.Header().Get("X-Error-Code") != tc.code {
			t.Fatalf("%s: expected status %d and code %s, got %d and %s", tc.path, tc.status, tc.code, w.Code, w.Header().Get("X-Error-Code"))
		}
		if strings.Contains(w.Body.String(), "database is closed") {
			t.Fatal("internal cause leaked")
		}
		if !strings.Contains(logs.String(), w.Header().Get("X-Request-ID")) {
			t.Fatal("missing request correlation")
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if event["error_code"] == "DATABASE_UNAVAILABLE" {
			if event["operation"] != "database.ping" {
				t.Fatal("missing operation")
			}
			return
		}
	}
	t.Fatal("missing structured database failure")
}

func TestRejectionContracts(t *testing.T) {
	handler := New(nil, slog.Default(), true)
	for _, tc := range []struct {
		method, path, origin, body, code string
		status                           int
	}{
		{"GET", "/missing", "", "", "RESOURCE_NOT_FOUND", 404},
		{"DELETE", "/login", "", "", "METHOD_NOT_ALLOWED", 405},
		{"POST", "/login", "https://external.test", "", "CROSS_ORIGIN_DENIED", 403},
		{"POST", "/login", "", "x=%zz", "INVALID_FORM", 400},
		{"POST", "/second-factor", "", "code=123456", "INVALID_SESSION", 401},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(tc.method, "https://crm.test"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		handler.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("X-Error-Code") != tc.code {
			t.Fatalf("%s %s: expected %d/%s got %d/%s", tc.method, tc.path, tc.status, tc.code, w.Code, w.Header().Get("X-Error-Code"))
		}
		if tc.status == 405 && w.Header().Get("Allow") != "GET, HEAD, POST" {
			t.Fatal("missing supported methods")
		}
	}
}

func TestUnexpectedPanicIsHandled(t *testing.T) {
	var logs bytes.Buffer
	// Nil DB is used to exercise the handler boundary intentionally.
	h := New(nil, slog.New(slog.NewJSONHandler(&logs, nil)), true)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/health/ready", nil))
	if w.Code != 500 || w.Header().Get("X-Error-Code") != "UNEXPECTED_PANIC" {
		t.Fatal("panic escaped HTTP boundary")
	}
	if strings.Contains(w.Body.String(), "nil pointer") || !strings.Contains(logs.String(), "UNEXPECTED_PANIC") {
		t.Fatal("incorrect panic reporting")
	}
}
