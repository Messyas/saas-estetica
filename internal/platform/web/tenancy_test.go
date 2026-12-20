package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
	"github.com/pquerna/otp/totp"
)

func openWebTestDB(t *testing.T, schema string) (*sql.DB, identity.Store, http.Handler) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx := context.Background()
	if _, err := admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	h := New(db, slog.New(slog.NewJSONHandler(&logs, nil)), true)
	return db, identity.NewStore(db), h
}

func webReq(h http.Handler, method, path string, form url.Values, cookie *http.Cookie, htmx bool) *httptest.ResponseRecorder {
	var body *strings.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	} else {
		body = strings.NewReader("")
	}
	r := httptest.NewRequest(method, "https://crm.test"+path, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != nil {
		r.AddCookie(cookie)
	}
	if htmx {
		r.Header.Set("HX-Request", "true")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func loginCookie(t *testing.T, h http.Handler, email, pass string) *http.Cookie {
	t.Helper()
	w := webReq(h, "POST", "/login", url.Values{"email": {email}, "password": {pass}}, nil, false)
	if w.Code != 303 || len(w.Result().Cookies()) == 0 {
		t.Fatalf("login failed for %s: status=%d location=%q", email, w.Code, w.Header().Get("Location"))
	}
	return w.Result().Cookies()[0]
}

func enableMFAForTest(t *testing.T, h http.Handler, email, pass string) *http.Cookie {
	t.Helper()
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	t.Setenv("MFA_KEY", hex.EncodeToString(key))

	c := loginCookie(t, h, email, pass)
	w := webReq(h, "POST", "/security/setup-mfa", url.Values{"password": {pass}}, c, false)
	if w.Code != 200 {
		t.Fatalf("setup-mfa failed: status=%d", w.Code)
	}
	marker := "<code>"
	body := w.Body.String()
	start := strings.Index(body, marker)
	if start < 0 {
		t.Fatalf("missing TOTP secret in setup response")
	}
	rest := body[start+len(marker):]
	end := strings.Index(rest, "</code>")
	if end < 0 {
		t.Fatalf("unclosed TOTP secret tag")
	}
	secret := rest[:end]
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	w = webReq(h, "POST", "/security/confirm-mfa", url.Values{"code": {code}}, c, false)
	if w.Code != 200 {
		t.Fatalf("confirm-mfa failed: status=%d", w.Code)
	}

	// Re-login and complete second factor challenge.
	pending := loginCookie(t, h, email, pass)
	code, err = totp.GenerateCode(secret, time.Now().Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	w = webReq(h, "POST", "/second-factor", url.Values{"code": {code}}, pending, false)
	if w.Code != 303 || len(w.Result().Cookies()) == 0 {
		t.Fatalf("second-factor failed: status=%d", w.Code)
	}
	return w.Result().Cookies()[0]
}

func TestTeamAuthorizationAndIsolation(t *testing.T) {
	_, store, h := openWebTestDB(t, "studio_web_team_authz")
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
	sumA, err := store.Account(ctx, identity.Digest(cA.Value))
	if err != nil {
		t.Fatal(err)
	}
	sumB, err := store.Account(ctx, identity.Digest(cB.Value))
	if err != nil {
		t.Fatal(err)
	}

	// Owner sees /team link, never /admin/dashboard.
	home := webReq(h, "GET", "/", nil, cA, false)
	if home.Code != 200 || !strings.Contains(home.Body.String(), `href="/team"`) || strings.Contains(home.Body.String(), "/admin/dashboard") {
		t.Fatalf("unexpected owner navigation: status=%d", home.Code)
	}

	// Owner A creates operator in clinic A, injecting platform_admin=true which must be ignored.
	createW := webReq(h, "POST", "/team", url.Values{
		"email":          {"opA@example.test"},
		"password":       {pass},
		"role_operator":  {"on"},
		"platform_admin": {"true"},
	}, cA, false)
	if createW.Code != 303 {
		t.Fatalf("expected 303 creating member, got %d code=%s", createW.Code, createW.Header().Get("X-Error-Code"))
	}
	opCookie := loginCookie(t, h, "opA@example.test", pass)
	opSum, err := store.Account(ctx, identity.Digest(opCookie.Value))
	if err != nil {
		t.Fatal(err)
	}
	if opSum.Platform.Admin {
		t.Fatal("owner must not grant platform_admin via form field")
	}

	// Operator gets 403 on all /team endpoints (normal and HTMX).
	for _, tc := range []struct {
		method, path string
		form         url.Values
	}{
		{"GET", "/team", nil},
		{"POST", "/team", url.Values{"email": {"x@example.test"}, "password": {pass}, "role_operator": {"on"}}},
		{"POST", "/team/" + strconv.FormatInt(sumA.AccountID, 10) + "/roles", url.Values{"role_operator": {"on"}}},
		{"POST", "/team/" + strconv.FormatInt(sumA.AccountID, 10) + "/disable", nil},
	} {
		w := webReq(h, tc.method, tc.path, tc.form, opCookie, false)
		if w.Code != 403 || w.Header().Get("X-Error-Code") != string(fault.CodeForbidden) {
			t.Errorf("operator %s %s: expected 403 FORBIDDEN, got %d %s", tc.method, tc.path, w.Code, w.Header().Get("X-Error-Code"))
		}
		wh := webReq(h, tc.method, tc.path, tc.form, opCookie, true)
		if wh.Code != 403 {
			t.Errorf("operator HTMX %s %s: expected 403, got %d", tc.method, tc.path, wh.Code)
		}
	}

	// Owner A cannot see owner B on /team and gets 404 when mutating owner B.
	teamA := webReq(h, "GET", "/team", nil, cA, false)
	if teamA.Code != 200 || !strings.Contains(teamA.Body.String(), "opa@example.test") || strings.Contains(teamA.Body.String(), "ownerb@example.test") {
		t.Fatalf("clinic A /team isolation failed: status=%d", teamA.Code)
	}
	foreignID := strconv.FormatInt(sumB.AccountID, 10)
	if w := webReq(h, "POST", "/team/"+foreignID+"/roles", url.Values{"role_operator": {"on"}}, cA, false); w.Code != 404 {
		t.Fatalf("expected 404 updating foreign member roles, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/team/"+foreignID+"/disable", nil, cA, false); w.Code != 404 {
		t.Fatalf("expected 404 disabling foreign member, got %d", w.Code)
	}

	// Last owner protection returns 409 LAST_OWNER_PROTECTED.
	ownerAID := strconv.FormatInt(sumA.AccountID, 10)
	if w := webReq(h, "POST", "/team/"+ownerAID+"/roles", url.Values{"role_operator": {"on"}}, cA, false); w.Code != 409 || w.Header().Get("X-Error-Code") != string(fault.CodeLastOwnerProtected) {
		t.Fatalf("expected 409 LAST_OWNER_PROTECTED on demote, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
	if w := webReq(h, "POST", "/team/"+ownerAID+"/disable", nil, cA, false); w.Code != 409 || w.Header().Get("X-Error-Code") != string(fault.CodeLastOwnerProtected) {
		t.Fatalf("expected 409 LAST_OWNER_PROTECTED on disable, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	// Immediate revocation: disabling operator A revokes clinic access on active cookie immediately.
	opID := strconv.FormatInt(opSum.AccountID, 10)
	if w := webReq(h, "POST", "/team/"+opID+"/disable", nil, cA, false); w.Code != 303 {
		t.Fatalf("expected 303 disabling operator, got %d", w.Code)
	}
	revoked := webReq(h, "GET", "/", nil, opCookie, false)
	if revoked.Code != 403 || revoked.Header().Get("X-Error-Code") != string(fault.CodeMembershipInactive) {
		t.Fatalf("expected 403 MEMBERSHIP_INACTIVE immediately after disable, got %d %s", revoked.Code, revoked.Header().Get("X-Error-Code"))
	}
}

func TestClinicSwitcherHTTP(t *testing.T) {
	_, store, h := openWebTestDB(t, "studio_web_switcher")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := store.Create(ctx, "Clínica Um", "u1@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, "Clínica Dois", "u2@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, "Clínica Três", "u3@example.test", pass); err != nil {
		t.Fatal(err)
	}
	c1 := loginCookie(t, h, "u1@example.test", pass)
	c2 := loginCookie(t, h, "u2@example.test", pass)
	c3 := loginCookie(t, h, "u3@example.test", pass)
	sum1, _ := store.Account(ctx, identity.Digest(c1.Value))
	sum2, _ := store.Account(ctx, identity.Digest(c2.Value))
	sum3, _ := store.Account(ctx, identity.Digest(c3.Value))

	if err := store.AddExistingMember(ctx, sum2.ClinicID, sum1.AccountID, sum2.AccountID, identity.Roles{Finance: true}); err != nil {
		t.Fatal(err)
	}
	acc := webReq(h, "GET", "/account", nil, c1, false)
	if acc.Code != 200 || !strings.Contains(acc.Body.String(), `action="/account/clinic"`) {
		t.Fatalf("expected clinic switcher on /account, status=%d", acc.Code)
	}
	if w := webReq(h, "POST", "/account/clinic", url.Values{"clinic_id": {strconv.FormatInt(sum2.ClinicID, 10)}}, c1, false); w.Code != 303 {
		t.Fatalf("expected 303 switching to clinic 2, got %d", w.Code)
	}
	switched, _ := store.Account(ctx, identity.Digest(c1.Value))
	if switched.ClinicID != sum2.ClinicID || !switched.Roles.Finance || switched.Roles.Owner {
		t.Fatalf("unexpected clinic after switch: %+v", switched)
	}
	if w := webReq(h, "POST", "/account/clinic", url.Values{"clinic_id": {strconv.FormatInt(sum3.ClinicID, 10)}}, c1, false); w.Code != 403 {
		t.Fatalf("expected 403 switching to foreign clinic 3, got %d", w.Code)
	}
}

func TestPlatformAdminSecurityMatrix(t *testing.T) {
	_, store, h := openWebTestDB(t, "studio_web_admin")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := store.Create(ctx, "Clínica Owner", "owner@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, "Clínica Admin", "admin@example.test", pass); err != nil {
		t.Fatal(err)
	}

	// Anonymous access redirected (normal) or 401 + HX-Redirect (HTMX).
	if w := webReq(h, "GET", "/admin/dashboard", nil, nil, false); w.Code != 303 || w.Header().Get("Location") != "/login" {
		t.Fatalf("expected 303 /login for anon admin, got %d", w.Code)
	}
	if w := webReq(h, "GET", "/admin/dashboard", nil, nil, true); w.Code != 401 || w.Header().Get("HX-Redirect") != "/login" {
		t.Fatalf("expected 401 HX-Redirect for anon HTMX admin, got %d", w.Code)
	}

	// Clinic owner EVEN WITH MFA cannot access /admin/dashboard.
	ownerMFACookie := enableMFAForTest(t, h, "owner@example.test", pass)
	if w := webReq(h, "GET", "/admin/dashboard", nil, ownerMFACookie, false); w.Code != 403 || w.Header().Get("X-Error-Code") != string(fault.CodeForbidden) {
		t.Fatalf("expected 403 FORBIDDEN for clinic owner with MFA, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	// Platform admin WITHOUT MFA is rejected with 403 MFA_REQUIRED.
	adminID, err := store.AccountByEmail(ctx, "admin@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.GrantPlatformRole(ctx, adminID, true, false); err != nil {
		t.Fatal(err)
	}
	adminNoMFA := loginCookie(t, h, "admin@example.test", pass)
	if w := webReq(h, "GET", "/admin/dashboard", nil, adminNoMFA, false); w.Code != 403 || w.Header().Get("X-Error-Code") != string(fault.CodeMFARequired) {
		t.Fatalf("expected 403 MFA_REQUIRED for admin without MFA, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	// Enable MFA, verify pending session is rejected, completed session passes.
	adminMFA := enableMFAForTest(t, h, "admin@example.test", pass)
	pending := loginCookie(t, h, "admin@example.test", pass)
	if w := webReq(h, "GET", "/admin/dashboard", nil, pending, false); w.Code != 303 {
		t.Fatalf("expected 303 for pending MFA session on /admin/dashboard, got %d", w.Code)
	}
	dash := webReq(h, "GET", "/admin/dashboard", nil, adminMFA, false)
	if dash.Code != 200 || !strings.Contains(dash.Body.String(), "Administração da plataforma") || strings.Contains(dash.Body.String(), "MRR") || strings.Contains(dash.Body.String(), "owner@example.test") {
		t.Fatalf("unexpected admin dashboard response: status=%d", dash.Code)
	}

	// Immediate revocation of platform_admin blocks active session.
	if err := store.RevokePlatformRole(ctx, adminID); err != nil {
		t.Fatal(err)
	}
	if w := webReq(h, "GET", "/admin/dashboard", nil, adminMFA, false); w.Code != 403 || w.Header().Get("X-Error-Code") != string(fault.CodeForbidden) {
		t.Fatalf("expected 403 FORBIDDEN immediately after revoke, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
}
