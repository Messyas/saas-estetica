package web

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"github.com/lib/pq"
)

type countingConnector struct {
	base    driver.Connector
	selects *atomic.Int64
}

func (c countingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.base.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return countingConn{Conn: conn, selects: c.selects}, nil
}
func (c countingConnector) Driver() driver.Driver { return c.base.Driver() }

type countingConn struct {
	driver.Conn
	selects *atomic.Int64
}

func (c countingConn) count(query string) {
	q := strings.TrimSpace(strings.ToUpper(query))
	if strings.HasPrefix(q, "SELECT") || strings.HasPrefix(q, "WITH") {
		c.selects.Add(1)
	}
}

func (c countingConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.count(query)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, query, args)
}

func (c countingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	c.count(query)
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, query, args)
}

func (c countingConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (c countingConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	c.count(query)
	return c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, query)
}

func TestDashboardsQueryBudgetAndRoleSecurityMatrix(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	ctx := context.Background()
	const schema = "studio_web_dashboards"
	_, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") }()
	u, _ := url.Parse(dsn)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()

	baseConn, err := pq.NewConnector(u.String())
	if err != nil {
		t.Fatal(err)
	}
	var selects atomic.Int64
	db := sql.OpenDB(countingConnector{base: baseConn, selects: &selects})
	db.SetMaxOpenConns(4)
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	store := identity.NewStore(db)
	h := New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)), false)
	const pass = "uma-frase-longa-unica"
	_ = store.Create(ctx, "Clínica Igual", "ownA@example.test", pass)
	_ = store.Create(ctx, "Clínica Igual", "ownB@example.test", pass)
	cA := loginCookie(t, h, "ownA@example.test", pass)
	sumA, _ := store.Account(ctx, identity.Digest(cA.Value))
	_, _ = store.CreateMember(ctx, sumA.ClinicID, sumA.AccountID, "op@example.test", pass, identity.Roles{Operator: true})
	cOp := loginCookie(t, h, "op@example.test", pass)

	now := time.Now().UTC()
	month := now.Format("2006-01")
	_, _ = dashboard.ReconcileClinic(ctx, db, sumA.ClinicID, "UTC", month, now)
	_, _ = dashboard.ReconcileAdmin(ctx, db, month, now)

	// Measure SELECT budget for GET /dashboard (must be <= 5 including authz!).
	selects.Store(0)
	ownDash := webReq(h, "GET", "/dashboard?month="+month, nil, cA, false)
	dashSelects := selects.Load()
	if ownDash.Code != 200 {
		t.Fatalf("owner GET /dashboard failed: %d", ownDash.Code)
	}
	if dashSelects > 5 {
		t.Fatalf("GET /dashboard exceeded <=5 SELECT budget: got %d", dashSelects)
	}
	t.Logf("GET /dashboard SELECT count: %d (budget <= 5)", dashSelects)
	if !strings.Contains(ownDash.Body.String(), "Faturamento do mês") {
		t.Fatal("owner dashboard missing finance section")
	}

	// Operator sees zero financial HTML on /dashboard.
	opDash := webReq(h, "GET", "/dashboard?month="+month, nil, cOp, false)
	if opDash.Code != 200 || strings.Contains(opDash.Body.String(), "Faturamento do mês") || strings.Contains(opDash.Body.String(), "R$") {
		t.Fatalf("operator dashboard leaked financial HTML: code=%d", opDash.Code)
	}

	// Owner cannot open /admin/dashboard or /admin/clinics.
	if w := webReq(h, "GET", "/admin/dashboard", nil, cA, false); w.Code != 403 {
		t.Fatalf("owner expected 403 on /admin/dashboard, got %d", w.Code)
	}
	if w := webReq(h, "GET", "/admin/clinics", nil, cA, false); w.Code != 403 {
		t.Fatalf("owner expected 403 on /admin/clinics, got %d", w.Code)
	}

	// Platform admin with MFA verified + finance_read check + SELECT budget <= 5.
	_ = store.GrantPlatformRole(ctx, sumA.AccountID, true, true)
	_, _ = db.ExecContext(ctx, `UPDATE accounts SET factor='\x010203' WHERE id=$1`, sumA.AccountID)
	_, _ = db.ExecContext(ctx, `UPDATE sessions SET pending=false WHERE account=$1`, sumA.AccountID)
	selects.Store(0)
	admDash := webReq(h, "GET", "/admin/dashboard?month="+month, nil, cA, false)
	admSelects := selects.Load()
	if admDash.Code != 200 {
		t.Fatalf("admin GET /admin/dashboard expected 200, got %d %s", admDash.Code, admDash.Header().Get("X-Error-Code"))
	}
	if admSelects > 5 {
		t.Fatalf("GET /admin/dashboard exceeded <=5 SELECT budget: got %d", admSelects)
	}
	t.Logf("GET /admin/dashboard SELECT count: %d (budget <= 5)", admSelects)
	if !strings.Contains(admDash.Body.String(), "Faturamento agregado das clínicas") {
		t.Fatal("admin with finance_read missing aggregated finance section")
	}
	clinicsPage := webReq(h, "GET", "/admin/clinics?month="+month, nil, cA, false)
	if clinicsPage.Code != 200 || !strings.Contains(clinicsPage.Body.String(), "Clínica Igual") {
		t.Fatalf("admin clinics page failed: code=%d", clinicsPage.Code)
	}

	// Admin WITHOUT finance_read must NOT see aggregated BRL section.
	_ = store.GrantPlatformRole(ctx, sumA.AccountID, true, false)
	admNoFin := webReq(h, "GET", "/admin/dashboard?month="+month, nil, cA, false)
	if admNoFin.Code != 200 || strings.Contains(admNoFin.Body.String(), "Faturamento agregado das clínicas") {
		t.Fatalf("admin without finance_read leaked finance section: code=%d", admNoFin.Code)
	}

	// Immediate revocation blocks admin routes.
	_ = store.RevokePlatformRole(ctx, sumA.AccountID)
	if w := webReq(h, "GET", "/admin/dashboard", nil, cA, false); w.Code != 403 {
		t.Fatalf("revoked admin expected 403, got %d", w.Code)
	}
}
