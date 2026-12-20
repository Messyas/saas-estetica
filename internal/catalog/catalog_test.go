package catalog

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"testing"

	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
)

func openCatalogTestDB(t *testing.T, schema string) (Store, int64, int64, int64) {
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
	idStore := identity.NewStore(db)
	const pass = "uma-frase-longa-unica"
	if err := idStore.Create(ctx, "Clínica Igual", "a@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := idStore.Create(ctx, "Clínica Igual", "b@example.test", pass); err != nil {
		t.Fatal(err)
	}
	accA, _ := idStore.AccountByEmail(ctx, "a@example.test")
	accB, _ := idStore.AccountByEmail(ctx, "b@example.test")
	clA, _ := idStore.ListAccountClinics(ctx, accA)
	clB, _ := idStore.ListAccountClinics(ctx, accB)
	return NewStore(db), clA[0].ClinicID, clB[0].ClinicID, accA
}

func TestParseAndFormatMoneyBRL(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		fmt  string
	}{
		{"0", 0, "R$ 0,00"},
		{"50", 5000, "R$ 50,00"},
		{"120,50", 12050, "R$ 120,50"},
		{"1.200,00", 120000, "R$ 1.200,00"},
		{"R$ 600,00", 60000, "R$ 600,00"},
		{"  12,5 ", 1250, "R$ 12,50"},
	}
	for _, tc := range cases {
		got, err := ParseMoneyBRL(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ParseMoneyBRL(%q) = (%d, %v), want (%d, nil)", tc.in, got, err, tc.want)
		}
		if s := FormatMoneyBRL(tc.want); s != tc.fmt {
			t.Errorf("FormatMoneyBRL(%d) = %q, want %q", tc.want, s, tc.fmt)
		}
	}
	for _, bad := range []string{"", "-1", "-0,01", "abc", "12,345", "99999999999999999999"} {
		_, err := ParseMoneyBRL(bad)
		var issue *fault.Error
		if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidMoney {
			t.Errorf("ParseMoneyBRL(%q): expected INVALID_MONEY, got %v", bad, err)
		}
	}
}

func FuzzParseMoneyBRL(f *testing.F) {
	for _, seed := range []string{"", "0", "50", "120,50", "1.200,00", "R$ 600,00", "-1", "99999999999999999999", "abc"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		cents, err := ParseMoneyBRL(input)
		if err != nil {
			var issue *fault.Error
			if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidMoney {
				t.Fatalf("unexpected error type for %q: %v", input, err)
			}
			return
		}
		if cents < 0 {
			t.Fatalf("negative cents %d for %q", cents, input)
		}
	})
}

func TestProfessionalsIsolationAndArchive(t *testing.T) {
	store, clinicA, clinicB, actorA := openCatalogTestDB(t, "studio_catalog_prof")
	ctx := context.Background()

	if _, err := store.CreateProfessional(ctx, clinicA, actorA, "   ", 0); err == nil {
		t.Fatal("expected error for blank professional name")
	}
	profA, err := store.CreateProfessional(ctx, clinicA, actorA, "Dra. Ana", actorA)
	if err != nil {
		t.Fatal(err)
	}
	listA, err := store.ListProfessionals(ctx, clinicA, false)
	if err != nil || len(listA) != 1 || listA[0].Name != "Dra. Ana" || !listA[0].Active {
		t.Fatalf("unexpected clinic A professionals: %+v err=%v", listA, err)
	}
	listB, err := store.ListProfessionals(ctx, clinicB, false)
	if err != nil || len(listB) != 0 {
		t.Fatalf("clinic B leaked professionals: %+v err=%v", listB, err)
	}
	err = store.SetProfessionalActive(ctx, clinicB, actorA, profA, false)
	var issue *fault.Error
	if !errors.As(err, &issue) || issue.Code != fault.CodeResourceNotFound {
		t.Fatalf("expected 404 cross-clinic professional archive, got %v", err)
	}
	if err := store.SetProfessionalActive(ctx, clinicA, actorA, profA, false); err != nil {
		t.Fatal(err)
	}
	activeOnly, err := store.ListProfessionals(ctx, clinicA, true)
	if err != nil || len(activeOnly) != 0 {
		t.Fatalf("expected 0 active professionals after archive, got %+v err=%v", activeOnly, err)
	}
	all, err := store.ListProfessionals(ctx, clinicA, false)
	if err != nil || len(all) != 1 || all[0].Active {
		t.Fatalf("expected archived professional preserved, got %+v err=%v", all, err)
	}
}

func TestCatalogItemsValidationIsolationAndArchive(t *testing.T) {
	store, clinicA, clinicB, actorA := openCatalogTestDB(t, "studio_catalog_items")
	ctx := context.Background()

	// Validation rules.
	for _, bad := range []ItemInput{
		{Kind: "bogus", Name: "X", PriceCents: 100},
		{Kind: KindService, Name: "", PriceCents: 100, DurationMinutes: 60},
		{Kind: KindService, Name: "Limpeza", PriceCents: -1, DurationMinutes: 60},
		{Kind: KindService, Name: "Limpeza", PriceCents: 10000, DurationMinutes: 0},
		{Kind: KindPackage, Name: "Pacote", PriceCents: 60000, SessionCount: 0},
	} {
		if _, err := store.CreateItem(ctx, clinicA, actorA, bad); err == nil {
			t.Errorf("expected error for invalid item %+v", bad)
		}
	}

	svcID, err := store.CreateItem(ctx, clinicA, actorA, ItemInput{Kind: KindService, Name: "Limpeza de pele", PriceCents: 18000, DurationMinutes: 60})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateItem(ctx, clinicA, actorA, ItemInput{Kind: KindProduct, Name: "Sérum", PriceCents: 12000}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateItem(ctx, clinicA, actorA, ItemInput{Kind: KindPackage, Name: "Pacote 5 sessões", PriceCents: 60000, SessionCount: 5}); err != nil {
		t.Fatal(err)
	}

	itemsA, err := store.ListItems(ctx, clinicA, false)
	if err != nil || len(itemsA) != 3 {
		t.Fatalf("expected 3 items in clinic A, got %+v err=%v", itemsA, err)
	}
	itemsB, err := store.ListItems(ctx, clinicB, false)
	if err != nil || len(itemsB) != 0 {
		t.Fatalf("clinic B leaked catalog items: %+v err=%v", itemsB, err)
	}
	err = store.SetItemActive(ctx, clinicB, actorA, svcID, false)
	var issue *fault.Error
	if !errors.As(err, &issue) || issue.Code != fault.CodeResourceNotFound {
		t.Fatalf("expected 404 cross-clinic item toggle, got %v", err)
	}
	if err := store.SetItemActive(ctx, clinicA, actorA, svcID, false); err != nil {
		t.Fatal(err)
	}
	allA, err := store.ListItems(ctx, clinicA, false)
	if err != nil || len(allA) != 3 {
		t.Fatalf("archived item must be preserved: %+v err=%v", allA, err)
	}
}
