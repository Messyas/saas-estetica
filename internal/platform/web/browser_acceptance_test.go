package web

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/identity"
)

// TestBrowserAcceptance runs the real handlers against an isolated fixture.
// No credentials or external delivery services are needed.
func TestBrowserAcceptance(t *testing.T) {
	if os.Getenv("RUN_BROWSER") != "1" {
		t.Skip("set RUN_BROWSER=1 with Python Playwright and Chromium installed")
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("RUN_BROWSER requires disposable PostgreSQL")
	}
	t.Setenv("APP_ENV", "local")
	db, store, _ := openWebTestDB(t, fmt.Sprintf("studio_browser_%d", os.Getpid()))
	ctx := context.Background()
	const email = "owner@example.test"
	const pass = "fixture-browser-only-2026"
	if err := store.Create(ctx, "Studio Browser", email, pass); err != nil {
		t.Fatal(err)
	}
	h := New(db, slog.New(slog.NewTextHandler(io.Discard, nil)), false)
	cookie := loginCookie(t, h, email, pass)
	account, err := store.Account(ctx, identity.Digest(cookie.Value))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alex", "Taylor"} {
		if res := webReq(h, "POST", "/catalog/professionals", url.Values{"name": {name}}, cookie, false); res.Code != 303 {
			t.Fatalf("seed staff: %d", res.Code)
		}
	}
	if res := webReq(h, "POST", "/catalog/items", url.Values{"kind": {"service"}, "name": {"Facial"}, "price": {"150,00"}, "duration_minutes": {"60"}}, cookie, false); res.Code != 303 {
		t.Fatalf("seed service: %d", res.Code)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO clients(clinic_id,name,active) SELECT $1,'Cliente '||lpad(i::text,4,'0'),true FROM generate_series(1,150) AS i`, account.ClinicID); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	// A test-only loopback control triggers the real worker after the page
	// observes pending data. Never install this handler on the application mux.
	worker := dashboard.NewWorker(db, time.Now)
	control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/tick" {
			http.NotFound(w, r)
			return
		}
		if n, err := worker.ProcessOnce(r.Context(), 20); err != nil || n == 0 {
			t.Errorf("projection tick processed %d jobs: %v", n, err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer control.Close()
	out := os.Getenv("E2E_SCREENSHOTS")
	if out == "" {
		out = t.TempDir()
	}
	pyArgs := []string{"../../../tests/browser/e2e.py", "--url", server.URL, "--email", email, "--password", pass, "--screenshots", out, "--fixture-worker", control.URL + "/tick"}
	var cmd *exec.Cmd
	if exec.CommandContext(t.Context(), "python3", "-c", "import playwright").Run() == nil {
		cmd = exec.CommandContext(t.Context(), "python3", pyArgs...)
	} else if _, uvErr := exec.LookPath("uv"); uvErr == nil {
		uvArgs := append([]string{"run", "--with", "playwright==1.58.0", "python"}, pyArgs...)
		cmd = exec.CommandContext(t.Context(), "uv", uvArgs...)
	} else {
		cmd = exec.CommandContext(t.Context(), "python3", pyArgs...)
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}

	var bookings, sales, payments int
	if err := db.QueryRowContext(ctx, `SELECT
 (SELECT count(*) FROM appointments WHERE client_id=c.id AND notes='No-JS booking persisted'),
 (SELECT count(*) FROM sales WHERE client_id=c.id),
 (SELECT count(*) FROM payments p JOIN sales s ON s.id=p.sale_id WHERE s.client_id=c.id)
 FROM clients c WHERE clinic_id=$1 AND name='Cliente 0140'`, account.ClinicID).Scan(&bookings, &sales, &payments); err != nil {
		t.Fatal(err)
	}
	if bookings != 1 || sales != 2 || payments != 1 {
		t.Fatalf("unexpected persisted records for selected client: bookings=%d sales=%d payments=%d", bookings, sales, payments)
	}
}
