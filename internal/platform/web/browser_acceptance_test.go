package web

import (
	"context"
	"database/sql"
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
	db, h, clinicID := newBrowserClinic(t, "Studio Browser", "Alex", "Taylor")
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO clients(clinic_id,name,active) SELECT $1,'Cliente '||lpad(i::text,4,'0'),true FROM generate_series(1,150) AS i`, clinicID); err != nil {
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
	pyArgs := []string{"../../../tests/browser/e2e.py", "--url", server.URL, "--email", browserEmail, "--password", browserPassword, "--screenshots", out, "--fixture-worker", control.URL + "/tick"}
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
 (SELECT count(*) FROM appointments WHERE client_id=c.id AND notes='No-JS appointment edited'),
 (SELECT count(*) FROM sales WHERE client_id=c.id),
 (SELECT count(*) FROM payments p JOIN sales s ON s.id=p.sale_id WHERE s.client_id=c.id)
 FROM clients c WHERE clinic_id=$1 AND name='Cliente 0140'`, clinicID).Scan(&bookings, &sales, &payments); err != nil {
		t.Fatal(err)
	}
	if bookings != 1 || sales != 2 || payments != 1 {
		t.Fatalf("unexpected persisted records for selected client: bookings=%d sales=%d payments=%d", bookings, sales, payments)
	}
}

// TestDenseCalendar isolates visual fixtures from the transactional acceptance suite.
func TestDenseCalendar(t *testing.T) {
	if os.Getenv("RUN_VISUAL") != "1" {
		t.Skip("set RUN_VISUAL=1 to run Chromium geometry checks")
	}
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("RUN_VISUAL requires disposable PostgreSQL")
	}
	db, h, clinicID := newBrowserClinic(t, "Estúdio Aurora", "Alice Lima", "Beatriz Reis", "Carla Rocha", "Diana Prado", "Elisa Alves")
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `INSERT INTO clients(clinic_id,name,active) SELECT $1,(ARRAY['Lara','Helena','Sofia','Nina','Maria Clara'])[1+(i-1)%5] || ' ' ||
 (ARRAY['Nunes','Costa','Silva','Pires','Almeida de Oliveira']) [1+(i-1)/5],true FROM generate_series(1,25) AS i`, clinicID); err != nil {
		t.Fatal(err)
	}

	_, err := db.ExecContext(ctx, `
 WITH staff AS (SELECT id,row_number() OVER (ORDER BY name) AS n FROM professionals WHERE clinic_id=$1),
 people AS (SELECT id,row_number() OVER (ORDER BY id) AS n FROM clients WHERE clinic_id=$1),
 slots AS (SELECT * FROM (VALUES (1,0,15),(2,15,15),(3,60,60),(4,150,45),(5,225,75)) AS v(i,offset_min,duration))
 INSERT INTO appointments(clinic_id,client_id,professional_id,service_id,status,start_at,end_at)
 SELECT $1,c.id,p.id,s.id,CASE WHEN (p.n+i)%2=0 THEN 'confirmed' ELSE 'scheduled' END,
 timestamptz '2032-06-16 09:00-03'+offset_min*interval '1 minute',
 timestamptz '2032-06-16 09:00-03'+(offset_min+duration)*interval '1 minute'
 FROM staff p CROSS JOIN slots JOIN people c ON c.n=(p.n-1)*5+i
 JOIN catalog_items s ON s.clinic_id=$1`, clinicID)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	out := os.Getenv("E2E_SCREENSHOTS")
	if out == "" {
		out = t.TempDir()
	}
	cmd := exec.CommandContext(t.Context(), "python3", "../../../tests/browser/calendar_visual.py", server.URL, out)
	cmd.Env = append(os.Environ(), "FIXTURE_LOGIN="+browserEmail, "FIXTURE_PASSWORD="+browserPassword)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

const browserEmail = "owner@example.test"
const browserPassword = "fixture-browser-only-2026"

func newBrowserClinic(t *testing.T, clinic string, staff ...string) (*sql.DB, http.Handler, int64) {
	t.Helper()
	t.Setenv("APP_ENV", "local")
	db, store, _ := openWebTestDB(t, fmt.Sprintf("studio_browser_%d", os.Getpid()))
	ctx := context.Background()
	if err := store.Create(ctx, clinic, browserEmail, browserPassword); err != nil {
		t.Fatal(err)
	}
	h := New(db, slog.New(slog.NewTextHandler(io.Discard, nil)), false)
	cookie := loginCookie(t, h, browserEmail, browserPassword)
	account, err := store.Account(ctx, identity.Digest(cookie.Value))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range staff {
		if res := webReq(h, "POST", "/catalog/professionals", url.Values{"name": {name}}, cookie, false); res.Code != 303 {
			t.Fatalf("seed staff: %d", res.Code)
		}
	}
	if res := webReq(h, "POST", "/catalog/items", url.Values{"kind": {"service"}, "name": {"Facial"}, "price": {"150,00"}, "duration_minutes": {"60"}}, cookie, false); res.Code != 303 {
		t.Fatalf("seed service: %d", res.Code)
	}
	return db, h, account.ClinicID
}
