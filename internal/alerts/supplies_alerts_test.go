package alerts_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/catalog"
	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/pagination"
	_ "github.com/lib/pq"
)

func TestSupplyLowStockAndExpiringAlertsAutoResolve(t *testing.T) {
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
	const schema = "studio_alerts_supplies"
	_, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") }()
	u, _ := url.Parse(dsn)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 6, 15, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	idStore := identity.NewStore(db)
	if err := idStore.Create(ctx, "Estúdio Insumos", "sup-alert@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	acc, _ := idStore.AccountByEmail(ctx, "sup-alert@example.test")
	cl, _ := idStore.ListAccountClinics(ctx, acc)
	clinicID := cl[0].ClinicID

	catStore := catalog.NewStore(db)
	supID, err := catStore.CreateSupply(ctx, clinicID, acc, catalog.SupplyItemInput{
		Name: "Toxina Botulínica", Unit: "frasco", MinQuantity: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	lotID, err := catStore.AddSupplyLot(ctx, clinicID, acc, supID, catalog.SupplyLotInput{
		LotCode: "TOX-01", ExpiresOn: "2026-07-01", InitialQuantity: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	alStore := alerts.NewStore(db, clock)
	if err := alStore.EvaluateClinic(ctx, clinicID, "America/Sao_Paulo", now); err != nil {
		t.Fatalf("EvaluateClinic #1: %v", err)
	}
	codec := pagination.NewCodec([]byte("0123456789abcdef0123456789abcdef"), clock)
	lowPage, err := alStore.ListPage(ctx, codec, clinicID, "owner", alerts.Filter{Status: "open", RuleKey: alerts.RuleSupplyLowStock})
	if err != nil || len(lowPage.Items) != 1 {
		t.Fatalf("expected 1 low_stock alert, got %d err=%v", len(lowPage.Items), err)
	}
	expPage, err := alStore.ListPage(ctx, codec, clinicID, "owner", alerts.Filter{Status: "open", RuleKey: alerts.RuleSupplyExpiring})
	if err != nil || len(expPage.Items) != 1 {
		t.Fatalf("expected 1 expiring alert, got %d err=%v", len(expPage.Items), err)
	}

	// Restock with a far-expiry lot and consume the expiring lot -> both alerts auto-resolve!
	if _, err := catStore.AddSupplyLot(ctx, clinicID, acc, supID, catalog.SupplyLotInput{
		LotCode: "TOX-02", ExpiresOn: "2027-12-01", InitialQuantity: 5,
	}); err != nil {
		t.Fatal(err)
	}
	if err := catStore.ConsumeSupplyLot(ctx, clinicID, acc, catalog.ConsumeSupplyInput{
		LotID: lotID, Quantity: 2, Kind: catalog.SupplyMovementConsume, TodayLocal: "2026-06-15",
	}); err != nil {
		t.Fatal(err)
	}
	if err := alStore.EvaluateClinic(ctx, clinicID, "America/Sao_Paulo", now); err != nil {
		t.Fatalf("EvaluateClinic #2: %v", err)
	}
	lowAfter, _ := alStore.ListPage(ctx, codec, clinicID, "owner", alerts.Filter{Status: "open", RuleKey: alerts.RuleSupplyLowStock})
	expAfter, _ := alStore.ListPage(ctx, codec, clinicID, "owner", alerts.Filter{Status: "open", RuleKey: alerts.RuleSupplyExpiring})
	if len(lowAfter.Items) != 0 || len(expAfter.Items) != 0 {
		t.Fatalf("expected both supply alerts auto-resolved, got low=%d exp=%d", len(lowAfter.Items), len(expAfter.Items))
	}
}

