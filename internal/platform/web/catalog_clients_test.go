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

	// Both catalog sections are readable for active clinic roles.
	for name, ck := range map[string]*http.Cookie{"owner": cA, "operator": cOp, "finance": cFin} {
		for _, path := range []string{"/catalog", "/catalog/professionals", "/catalog/items"} {
			w := webReq(h, "GET", path, nil, ck, false)
			if w.Code != 200 {
				t.Fatalf("%s GET %s expected 200, got %d", name, path, w.Code)
			}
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

	profPath := "/catalog/professionals/" + strconv.FormatInt(profID, 10)
	itemPath := "/catalog/items/" + strconv.FormatInt(itemID, 10)
	for _, path := range []string{profPath, itemPath} {
		if w := webReq(h, "GET", path+"/edit", nil, cA, true); w.Code != 200 {
			t.Fatalf("expected edit form for %s, got %d", path, w.Code)
		}
		if w := webReq(h, "GET", path+"/edit", nil, cB, true); w.Code != 404 {
			t.Fatalf("expected foreign edit form denial, got %d", w.Code)
		}
		if w := webReq(h, "GET", path+"/archive", nil, cA, false); w.Code != 200 || !strings.Contains(w.Body.String(), "histórico") {
			t.Fatalf("expected standalone archive confirmation, got %d", w.Code)
		}
	}

	// XSS must be escaped.
	catView := webReq(h, "GET", "/catalog", nil, cA, false)
	itemsView := webReq(h, "GET", "/catalog/items", nil, cA, false)
	if itemsView.Code != 200 || !strings.Contains(itemsView.Body.String(), "R$ 180,00") || strings.Contains(itemsView.Body.String(), "Dra. &lt;script&gt;") {
		t.Fatalf("items must have a separate catalog page: status=%d", itemsView.Code)
	}
	if strings.Contains(catView.Body.String(), `id="items-heading"`) {
		t.Fatal("professionals and items must no longer share a catalog page")
	}
	if strings.Contains(catView.Body.String(), "<script>alert(1)</script>") || strings.Contains(itemsView.Body.String(), "<img src=x>") {
		t.Fatal("unescaped HTML in /catalog")
	}
	if !strings.Contains(catView.Body.String(), "&lt;script&gt;") || !strings.Contains(itemsView.Body.String(), "R$ 180,00") {
		t.Fatal("expected escaped name and formatted BRL price in catalog sections")
	}
	for path, privateText := range map[string]string{"/catalog/professionals": "Dra.", "/catalog/items": "Limpeza"} {
		foreign := webReq(h, "GET", path, nil, cB, false)
		if foreign.Code != 200 || strings.Contains(foreign.Body.String(), privateText) {
			t.Fatalf("catalog section %s exposed data from another clinic", path)
		}
	}

	// Operator and finance forbidden from catalog writes.
	for name, ck := range map[string]*http.Cookie{"operator": cOp, "finance": cFin} {
		for _, tc := range []struct {
			path string
			form url.Values
		}{
			{"/catalog/professionals", url.Values{"name": {"Hack"}}},
			{"/catalog/items", url.Values{"kind": {"product"}, "name": {"Hack"}, "price": {"10,00"}}},
			{profPath + "/edit", url.Values{"name": {"Hack"}}},
			{itemPath + "/edit", url.Values{"name": {"Hack"}, "price": {"10,00"}}},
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
	if w := webReq(h, "POST", profPath+"/edit", url.Values{"name": {"Other clinic edit"}}, cB, false); w.Code != 404 {
		t.Fatalf("expected 404 editing foreign professional, got %d", w.Code)
	}
	invalid := webReq(h, "POST", itemPath+"/edit", url.Values{"name": {"Draft service"}, "price": {"invalid"}}, cA, true)
	if invalid.Code != 400 || invalid.Header().Get("X-Error-Fragment") != "1" || !strings.Contains(invalid.Body.String(), "Draft service") {
		t.Fatalf("invalid edit should preserve draft: status=%d", invalid.Code)
	}
	editedProf := webReq(h, "POST", profPath+"/edit", url.Values{"name": {"Professional updated"}}, cA, false)
	if editedProf.Code != 303 || editedProf.Header().Get("Location") != "/catalog/professionals" {
		t.Fatalf("expected standalone edit redirect, got %d", editedProf.Code)
	}
	editedItem := webReq(h, "POST", itemPath+"/edit", url.Values{
		"name": {"Service updated"}, "kind": {"product"}, "price": {"225,50"}, "duration_minutes": {"45"},
	}, cA, true)
	if editedItem.Code != 200 || editedItem.Header().Get("HX-Retarget") != "#catalog-results" || !strings.Contains(editedItem.Body.String(), "R$ 225,50") {
		t.Fatalf("expected updated item list, got %d: %s", editedItem.Code, editedItem.Header().Get("X-Error-Code"))
	}
	var kind string
	var duration int
	if err := db.QueryRowContext(ctx, "SELECT kind, duration_minutes FROM catalog_items WHERE clinic_id=$1 AND id=$2", sumA.ClinicID, itemID).Scan(&kind, &duration); err != nil || kind != "service" || duration != 45 {
		t.Fatalf("immutable kind or duration mismatch: kind=%s duration=%d err=%v", kind, duration, err)
	}
	for path, name := range map[string]string{profPath: "Professional updated", itemPath: "Service updated"} {
		for range 2 {
			w := webReq(h, "POST", path+"/toggle", url.Values{"active": {"false"}}, cA, true)
			if w.Code != 200 || strings.Contains(w.Body.String(), name) {
				t.Fatalf("archived record should leave active list: status=%d", w.Code)
			}
		}
		list := path[:strings.LastIndex(path, "/")]
		archive := webReq(h, "GET", list+"?status=archived", nil, cA, false)
		if !strings.Contains(archive.Body.String(), name) || !strings.Contains(archive.Body.String(), "Restaurar") {
			t.Fatal("archived row missing restore action")
		}
		restored := webReq(h, "POST", path+"/toggle?status=archived", url.Values{"active": {"true"}}, cA, false)
		if restored.Code != 303 || restored.Header().Get("Location") != list+"?status=archived" {
			t.Fatalf("unexpected restore redirect: status=%d", restored.Code)
		}
	}
	var archiveEvents int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE clinic_id=$1 AND action IN ('professional.archived', 'catalog_item.archived')`, sumA.ClinicID).Scan(&archiveEvents); err != nil || archiveEvents != 2 {
		t.Fatalf("archive actions should record one event each: count=%d err=%v", archiveEvents, err)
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
	if !strings.Contains(listBody, `<article class="client-card" data-client-row=`) {
		t.Fatal("clients should render as compact cards")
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

	// LAZY-01: notes load on demand and the overview does not preload edit fields.
	for _, suffix := range []string{"", "/detail"} {
		summary := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10)+suffix, nil, cA, suffix != "")
		if summary.Code != 200 || strings.Contains(summary.Body.String(), "NOTA_LAZY_UNICA_123") || strings.Contains(summary.Body.String(), `name="notes"`) {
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
	clientPath := "/clients/" + strconv.FormatInt(clientID, 10)
	for _, action := range []string{"edit", "archive", "restore"} {
		path := clientPath + "/" + action
		if w := webReq(h, "GET", path, nil, cB, true); w.Code != 404 {
			t.Fatalf("foreign clinic action form %s returned %d", action, w.Code)
		}
		if w := webReq(h, "GET", path, nil, cFin, true); w.Code != 403 {
			t.Fatalf("finance-only action form %s returned %d", action, w.Code)
		}
	}
	edit := webReq(h, "GET", clientPath+"/edit?from=list", nil, cA, false)
	if edit.Code != 200 || !strings.Contains(edit.Body.String(), `action="`+clientPath+`/edit?from=list"`) || !strings.Contains(edit.Body.String(), "NOTA_LAZY_UNICA_123") {
		t.Fatalf("standalone edit form status=%d", edit.Code)
	}
	invalid := webReq(h, "POST", clientPath+"/edit?from=list", url.Values{"name": {"Draft name"}, "phone": {"wrong phone"}}, cA, true)
	if invalid.Code != 400 || invalid.Header().Get("X-Error-Fragment") != "1" || !strings.Contains(invalid.Body.String(), "Draft name") {
		t.Fatalf("invalid edit status=%d", invalid.Code)
	}
	confirmation := webReq(h, "GET", clientPath+"/archive?from=list", nil, cA, false)
	if confirmation.Code != 200 || !strings.Contains(confirmation.Body.String(), "O histórico e os agendamentos existentes serão preservados") {
		t.Fatalf("standalone confirmation status=%d", confirmation.Code)
	}
	active := webReq(h, "GET", clientPath, nil, cA, false)
	if active.Code != 200 || !strings.Contains(active.Body.String(), clientPath+"/archive") {
		t.Fatal("opening the archive confirmation changed client state")
	}
	if w := webReq(h, "POST", "/clients/"+strconv.FormatInt(clientID, 10)+"/archive", nil, cB, false); w.Code != 404 {
		t.Fatalf("expected 404 cross-clinic archive, got %d", w.Code)
	}
	if w := webReq(h, "POST", "/clients/"+strconv.FormatInt(clientID, 10)+"/archive", nil, cA, false); w.Code != 303 {
		t.Fatalf("expected 303 archiving client, got %d", w.Code)
	}
	if w := webReq(h, "POST", clientPath+"/archive", nil, cA, false); w.Code != 303 {
		t.Fatalf("expected safe archive replay, got %d", w.Code)
	}
	var archiveEvents int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_events WHERE clinic_id=$1 AND resource_type='client' AND resource_id=$2 AND action='client.archived'`,
		sumA.ClinicID, clientID).Scan(&archiveEvents)
	if err != nil || archiveEvents != 1 {
		t.Fatalf("archive replay must leave one audit event: count=%d err=%v", archiveEvents, err)
	}
	archived := webReq(h, "GET", clientPath, nil, cA, false)
	if archived.Code != 200 || !strings.Contains(archived.Body.String(), clientPath+"/restore") || strings.Contains(archived.Body.String(), clientPath+"/archive") {
		t.Fatal("archived client should expose the restore action")
	}
	if w := webReq(h, "POST", "/clients/"+strconv.FormatInt(clientID, 10)+"/restore", nil, cA, false); w.Code != 303 {
		t.Fatalf("expected 303 restoring client, got %d", w.Code)
	}
}
