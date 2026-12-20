package web

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
)

func openWebTestDBWithLogs(t *testing.T, schema string) (*sql.DB, identity.Store, http.Handler, *bytes.Buffer) {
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
	return db, identity.NewStore(db), h, &logs
}

func TestCatalogAuthorizationAndIsolationHTTP(t *testing.T) {
	db, store, h, _ := openWebTestDBWithLogs(t, "studio_web_catalog")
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
	sumA, _ := store.Account(ctx, identity.Digest(cA.Value))

	if _, err := store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "op@example.test", pass, identity.Roles{Operator: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "fin@example.test", pass, identity.Roles{Finance: true}); err != nil {
		t.Fatal(err)
	}
	cOp := loginCookie(t, h, "op@example.test", pass)
	cFin := loginCookie(t, h, "fin@example.test", pass)

	// GET /catalog allowed for owner, operator, and finance.
	for name, ck := range map[string]*http.Cookie{"owner": cA, "operator": cOp, "finance": cFin} {
		w := webReq(h, "GET", "/catalog", nil, ck, false)
		if w.Code != 200 {
			t.Fatalf("%s GET /catalog expected 200, got %d", name, w.Code)
		}
	}

	// Owner creates professional & XSS-named service.
	if w := webReq(h, "POST", "/catalog/professionals", url.Values{"name": {"Dra. <script>alert(1)</script>"}}, cA, false); w.Code != 303 {
		t.Fatalf("expected 303 creating professional, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
	if w := webReq(h, "POST", "/catalog/items", url.Values{
		"kind":             {"service"},
		"name":             {"Limpeza <img src=x>"},
		"price":            {"180,00"},
		"duration_minutes": {"60"},
	}, cA, false); w.Code != 303 {
		t.Fatalf("expected 303 creating item, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	var profID, itemID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM professionals WHERE clinic_id=$1 LIMIT 1", sumA.ClinicID).Scan(&profID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT id FROM catalog_items WHERE clinic_id=$1 LIMIT 1", sumA.ClinicID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}

	// XSS must be escaped.
	catView := webReq(h, "GET", "/catalog", nil, cA, false)
	if strings.Contains(catView.Body.String(), "<script>alert(1)</script>") || strings.Contains(catView.Body.String(), "<img src=x>") {
		t.Fatal("unescaped HTML in /catalog")
	}
	if !strings.Contains(catView.Body.String(), "&lt;script&gt;") || !strings.Contains(catView.Body.String(), "R$ 180,00") {
		t.Fatal("expected escaped name and formatted BRL price on /catalog")
	}

	// Operator and finance forbidden from catalog writes.
	for name, ck := range map[string]*http.Cookie{"operator": cOp, "finance": cFin} {
		for _, tc := range []struct {
			path string
			form url.Values
		}{
			{"/catalog/professionals", url.Values{"name": {"Hack"}}},
			{"/catalog/items", url.Values{"kind": {"product"}, "name": {"Hack"}, "price": {"10,00"}}},
			{"/catalog/professionals/" + strconv.FormatInt(profID, 10) + "/toggle", url.Values{"active": {"false"}}},
			{"/catalog/items/" + strconv.FormatInt(itemID, 10) + "/toggle", url.Values{"active": {"false"}}},
		} {
			w := webReq(h, "POST", tc.path, tc.form, ck, false)
			if w.Code != 403 || w.Header().Get("X-Error-Code") != string(fault.CodeForbidden) {
				t.Errorf("%s POST %s: expected 403 FORBIDDEN, got %d %s", name, tc.path, w.Code, w.Header().Get("X-Error-Code"))
			}
		}
	}

	// Cross-clinic toggle returns 404.
	if w := webReq(h, "POST", "/catalog/professionals/"+strconv.FormatInt(profID, 10)+"/toggle", url.Values{"active": {"false"}}, cB, false); w.Code != 404 {
		t.Fatalf("expected 404 toggling foreign professional, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/catalog/items/"+strconv.FormatInt(itemID, 10)+"/toggle", url.Values{"active": {"false"}}, cB, false); w.Code != 404 {
		t.Fatalf("expected 404 toggling foreign item, got %d", w.Code)
	}
}

func TestClientsPaginationSearchLazyAndAuthzHTTP(t *testing.T) {
	db, store, h, logs := openWebTestDBWithLogs(t, "studio_web_clients")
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
	sumA, _ := store.Account(ctx, identity.Digest(cA.Value))

	if _, err := store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "op@example.test", pass, identity.Roles{Operator: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "fin@example.test", pass, identity.Roles{Finance: true}); err != nil {
		t.Fatal(err)
	}
	cOp := loginCookie(t, h, "op@example.test", pass)
	cFin := loginCookie(t, h, "fin@example.test", pass)

	// Operator creates client with secret note & duplicate phone warning check.
	w := webReq(h, "POST", "/clients", url.Values{
		"name":              {"Maria <script>x</script>"},
		"phone":             {"+55 (92) 98888-7777"},
		"email":             {"maria.secreta@example.test"},
		"preferred_channel": {"whatsapp"},
		"marketing_consent": {"on"},
		"notes":             {"NOTA_LAZY_UNICA_123"},
	}, cOp, false)
	if w.Code != 303 {
		t.Fatalf("operator expected 303 creating client, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}

	var clientID int64
	if err := db.QueryRowContext(ctx, "SELECT id FROM clients WHERE clinic_id=$1 LIMIT 1", sumA.ClinicID).Scan(&clientID); err != nil {
		t.Fatal(err)
	}
	// Duplicate phone creates client with warning on detail page/list (never auto-merges).
	dupW := webReq(h, "POST", "/clients", url.Values{
		"name":  {"Maria Duplicada"},
		"phone": {"5592988887777"},
	}, cA, false)
	if dupW.Code != 200 || !strings.Contains(dupW.Body.String(), "Possível duplicidade") {
		t.Fatalf("expected 200 with duplicate warning, got %d", dupW.Code)
	}

	// Finance-only rejected on writes.
	if w := webReq(h, "POST", "/clients", url.Values{"name": {"Bloqueada"}}, cFin, false); w.Code != 403 || w.Header().Get("X-Error-Code") != string(fault.CodeForbidden) {
		t.Fatalf("finance-only expected 403 FORBIDDEN on POST /clients, got %d %s", w.Code, w.Header().Get("X-Error-Code"))
	}
	if w := webReq(h, "POST", "/clients/"+strconv.FormatInt(clientID, 10)+"/archive", nil, cFin, false); w.Code != 403 {
		t.Fatalf("finance-only expected 403 archiving client, got %d", w.Code)
	}

	// Seed 28 more clients so default page is capped at 25.
	for i := 0; i < 28; i++ {
		if _, err := db.ExecContext(ctx, "INSERT INTO clients(clinic_id, name) VALUES($1, $2)", sumA.ClinicID, fmt.Sprintf("Extra %02d", i)); err != nil {
			t.Fatal(err)
		}
	}

	// Initial GET /clients must NOT contain lazy notes, must escape XSS, and show 25 rows.
	listW := webReq(h, "GET", "/clients", nil, cA, false)
	if listW.Code != 200 {
		t.Fatalf("GET /clients expected 200, got %d", listW.Code)
	}
	listBody := listW.Body.String()
	if strings.Contains(listBody, "NOTA_LAZY_UNICA_123") {
		t.Fatal("lazy detail notes must not be loaded in initial /clients list")
	}
	if strings.Contains(listBody, "<script>x</script>") {
		t.Fatal("unescaped XSS in /clients list")
	}
	if strings.Count(listBody, "data-client-row") != 25 {
		t.Fatalf("expected 25 rows on default page, got %d", strings.Count(listBody, "data-client-row"))
	}

	// Invalid page size, sort, and cursor rejections.
	for _, bad := range []struct {
		path string
		code fault.Code
	}{
		{"/clients?limit=0", fault.CodeInvalidPageSize},
		{"/clients?limit=100000", fault.CodeInvalidPageSize},
		{"/clients?sort=evil", fault.CodeInvalidSort},
		{"/clients?after=a&before=b", fault.CodeInvalidCursor},
		{"/clients?after=tampered", fault.CodeInvalidCursor},
	} {
		bw := webReq(h, "GET", bad.path, nil, cA, false)
		if bw.Code != 400 || bw.Header().Get("X-Error-Code") != string(bad.code) {
			t.Errorf("%s: expected 400 %s, got %d %s", bad.path, bad.code, bw.Code, bw.Header().Get("X-Error-Code"))
		}
	}

	// Cross-clinic cursor rejected.
	idx := strings.Index(listBody, "after=")
	if idx < 0 {
		t.Fatal("expected next cursor link on /clients")
	}
	rest := listBody[idx+len("after="):]
	end := strings.IndexAny(rest, `"& `)
	cursorVal := rest[:end]
	if bw := webReq(h, "GET", "/clients?after="+url.QueryEscape(cursorVal), nil, cB, false); bw.Code != 400 || bw.Header().Get("X-Error-Code") != string(fault.CodeInvalidCursor) {
		t.Fatalf("expected 400 INVALID_CURSOR for foreign clinic cursor, got %d %s", bw.Code, bw.Header().Get("X-Error-Code"))
	}

	// POST /clients/search does not leak PII into logs or URL.
	logs.Reset()
	searchW := webReq(h, "POST", "/clients/search", url.Values{"q": {"maria.secreta@example.test"}}, cA, false)
	if searchW.Code != 200 || !strings.Contains(searchW.Body.String(), "maria.secreta@example.test") {
		t.Fatalf("expected POST search match, status=%d", searchW.Code)
	}
	if strings.Contains(logs.String(), "maria.secreta@example.test") {
		t.Fatal("PII search query leaked into JSON logs")
	}

	// LAZY-01: only the explicit profile section may render notes and editing controls.
	for _, suffix := range []string{"", "/detail"} {
		summary := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10)+suffix, nil, cA, suffix != "")
		if summary.Code != 200 || strings.Contains(summary.Body.String(), "NOTA_LAZY_UNICA_123") || strings.Contains(summary.Body.String(), "Editar cliente") {
			t.Fatal("profile data in client overview")
		}
	}
	detW := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10)+"/detail?section=profile", nil, cA, true)
	if detW.Code != 200 || !strings.Contains(detW.Body.String(), "NOTA_LAZY_UNICA_123") || strings.Contains(detW.Body.String(), `id="shell"`) {
		t.Fatalf("expected lazy fragment without #shell, status=%d", detW.Code)
	}
	if w := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10)+"/detail?section=profile", nil, cB, true); w.Code != 404 {
		t.Fatalf("expected 404 foreign client detail, got %d", w.Code)
	}
	if w := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10)+"/detail?section=profile", nil, nil, true); w.Code != 401 || w.Header().Get("HX-Redirect") != "/login" {
		t.Fatalf("expected 401 HX-Redirect for anon detail, got %d", w.Code)
	}

	// Full-page fallback without JS.
	fullW := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10)+"?section=profile", nil, cA, false)
	if fullW.Code != 200 || !strings.Contains(fullW.Body.String(), "NOTA_LAZY_UNICA_123") || strings.Count(fullW.Body.String(), `id="shell"`) != 1 {
		t.Fatalf("expected full client page fallback, status=%d", fullW.Code)
	}

	// Cross-clinic edit/archive rejected 404.
	if w := webReq(h, "POST", "/clients/"+strconv.FormatInt(clientID, 10)+"/archive", nil, cB, false); w.Code != 404 {
		t.Fatalf("expected 404 cross-clinic archive, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/clients/"+strconv.FormatInt(clientID, 10)+"/archive", nil, cA, false); w.Code != 303 {
		t.Fatalf("expected 303 archiving client, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/clients/"+strconv.FormatInt(clientID, 10)+"/restore", nil, cA, false); w.Code != 303 {
		t.Fatalf("expected 303 restoring client, got %d", w.Code)
	}
}
