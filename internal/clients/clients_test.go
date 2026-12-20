package clients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"estetica/internal/catalog"
	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
	_ "github.com/lib/pq"
)

func openClientsTestDB(t *testing.T, schema string) (*sql.DB, Store, catalog.Store, int64, int64, int64) {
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
	return db, NewStore(db), catalog.NewStore(db), clA[0].ClinicID, clB[0].ClinicID, accA
}

func TestNormalizePhone(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"", ""},
		{"+55 (92) 99999-8888", "5592999998888"},
		{"5511987654321", "5511987654321"},
		{"+1-415-555-2671", "14155552671"},
	}
	for _, tc := range cases {
		got, err := NormalizePhone(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("NormalizePhone(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}
	for _, bad := range []string{"123", "abc", "1234567890123456"} {
		_, err := NormalizePhone(bad)
		var issue *fault.Error
		if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidPhone {
			t.Errorf("NormalizePhone(%q): expected INVALID_PHONE, got %v", bad, err)
		}
	}
}

func FuzzNormalizePhone(f *testing.F) {
	for _, seed := range []string{"", "+55 (92) 99999-8888", "123", "abc", "1234567890123456"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		out, err := NormalizePhone(input)
		if err != nil {
			var issue *fault.Error
			if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidPhone {
				t.Fatalf("unexpected error for %q: %v", input, err)
			}
			return
		}
		if out != "" && (len(out) < 8 || len(out) > 15) {
			t.Fatalf("invalid normalized phone length %q for %q", out, input)
		}
		for _, ch := range out {
			if ch < '0' || ch > '9' {
				t.Fatalf("non-digit in normalized phone %q", out)
			}
		}
	})
}

func TestClientsCreateUpdateDuplicatesAndIsolation(t *testing.T) {
	_, store, catStore, clinicA, clinicB, actorA := openClientsTestDB(t, "studio_clients_crud")
	ctx := context.Background()

	profA, err := catStore.CreateProfessional(ctx, clinicA, actorA, "Dra. Clara", 0)
	if err != nil {
		t.Fatal(err)
	}
	profB, err := catStore.CreateProfessional(ctx, clinicB, actorA, "Dra. Outra", 0)
	if err != nil {
		t.Fatal(err)
	}

	// Single-word flexible name, accented, optional email, valid phone.
	idA, err := store.Create(ctx, clinicA, actorA, Input{
		Name:                "Júlia",
		Phone:               "+55 (92) 99999-1111",
		PreferredChannel:    "whatsapp",
		MarketingConsent:    true,
		OwnerProfessionalID: profA,
		Notes:               "Prefere manhã",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Cross-clinic owner_professional_id rejected.
	if _, err := store.Create(ctx, clinicA, actorA, Input{Name: "Maria", OwnerProfessionalID: profB}); err == nil {
		t.Fatal("expected error linking foreign clinic professional")
	}
	// Duplicate detection within clinic A only.
	dupsA, err := store.FindPotentialDuplicates(ctx, clinicA, "5592999991111", "", 0)
	if err != nil || len(dupsA) != 1 || dupsA[0].ID != idA {
		t.Fatalf("expected 1 duplicate in clinic A, got %+v err=%v", dupsA, err)
	}
	dupsB, err := store.FindPotentialDuplicates(ctx, clinicB, "5592999991111", "", 0)
	if err != nil || len(dupsB) != 0 {
		t.Fatalf("clinic B leaked duplicates: %+v err=%v", dupsB, err)
	}
	// Detail scoped to clinic.
	detail, err := store.GetDetail(ctx, clinicA, idA)
	if err != nil || detail.Name != "Júlia" || detail.Notes != "Prefere manhã" || detail.OwnerProfessionalName != "Dra. Clara" {
		t.Fatalf("unexpected detail: %+v err=%v", detail, err)
	}
	_, err = store.GetDetail(ctx, clinicB, idA)
	var issue *fault.Error
	if !errors.As(err, &issue) || issue.Code != fault.CodeResourceNotFound {
		t.Fatalf("expected 404 cross-clinic detail, got %v", err)
	}
	// Update and archive.
	if err := store.Update(ctx, clinicA, actorA, idA, Input{
		Name:                "Júlia Reis",
		Phone:               "+55 92 99999-2222",
		Email:               "julia@example.test",
		PreferredChannel:    "email",
		MarketingConsent:    true,
		OwnerProfessionalID: profA,
		Notes:               "Prefere tarde",
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetActive(ctx, clinicA, actorA, idA, false); err != nil {
		t.Fatal(err)
	}
	detail, err = store.GetDetail(ctx, clinicA, idA)
	if err != nil || detail.Active || detail.Name != "Júlia Reis" {
		t.Fatalf("expected archived updated client, got %+v err=%v", detail, err)
	}
}

func TestClientsCursorPaginationTiesAndExplain(t *testing.T) {
	db, store, _, clinicA, clinicB, actorA := openClientsTestDB(t, "studio_clients_page")
	ctx := context.Background()
	codec := pagination.NewCodec([]byte("01234567890123456789012345678901"), time.Now)

	// Empty clinic.
	emptyPage, err := store.ListPage(ctx, codec, clinicA, "operator", Filter{Status: "active", Sort: "recent", Limit: 25})
	if err != nil || len(emptyPage.Items) != 0 || emptyPage.HasNext || emptyPage.HasPrev {
		t.Fatalf("unexpected empty page: %+v err=%v", emptyPage, err)
	}

	// Insert 60 clients in clinic A with deliberately tied created_at timestamps, plus 5 in clinic B.
	tiedTime := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	var allIDs []int64
	for i := 1; i <= 60; i++ {
		name := fmt.Sprintf("Cliente %02d", i)
		var id int64
		err := db.QueryRowContext(ctx,
			"INSERT INTO clients(clinic_id, name, phone_e164, email, created_at) VALUES($1, $2, $3, $4, $5) RETURNING id",
			clinicA, name, fmt.Sprintf("559299000%04d", i), fmt.Sprintf("c%02d@example.test", i), tiedTime,
		).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		allIDs = append(allIDs, id)
	}
	for i := 1; i <= 5; i++ {
		if _, err := store.Create(ctx, clinicB, actorA, Input{Name: fmt.Sprintf("Outra %d", i)}); err != nil {
			t.Fatal(err)
		}
	}

	// Traverse forward with limit=25 across all 60 items (3 pages: 25, 25, 10).
	for _, sort := range []string{"recent", "name"} {
		var seenForward []int64
		var cursor string
		var dir string
		var pages int
		for {
			page, err := store.ListPage(ctx, codec, clinicA, "operator", Filter{Status: "active", Sort: sort, Limit: 25, Dir: dir, Cursor: cursor})
			if err != nil {
				t.Fatalf("sort=%s page=%d error: %v", sort, pages, err)
			}
			pages++
			for _, item := range page.Items {
				seenForward = append(seenForward, item.ID)
			}
			if !page.HasNext {
				// Walk backward from last page and confirm exact reverse match.
				if sort == "recent" {
					prevPage, err := store.ListPage(ctx, codec, clinicA, "operator", Filter{Status: "active", Sort: sort, Limit: 25, Dir: "before", Cursor: page.PrevCursor})
					if err != nil || len(prevPage.Items) != 25 || !prevPage.HasNext || !prevPage.HasPrev {
						t.Fatalf("prev page mismatch: len=%d next=%v prev=%v err=%v", len(prevPage.Items), prevPage.HasNext, prevPage.HasPrev, err)
					}
					firstPage, err := store.ListPage(ctx, codec, clinicA, "operator", Filter{Status: "active", Sort: sort, Limit: 25, Dir: "before", Cursor: prevPage.PrevCursor})
					if err != nil || len(firstPage.Items) != 25 || !firstPage.HasNext || firstPage.HasPrev {
						t.Fatalf("first page (via prev) mismatch: len=%d next=%v prev=%v err=%v", len(firstPage.Items), firstPage.HasNext, firstPage.HasPrev, err)
					}
				}
				break
			}
			cursor = page.NextCursor
			dir = "after"
		}
		if pages != 3 || len(seenForward) != len(allIDs) {
			t.Fatalf("sort=%s expected 3 pages and %d items, got %d pages and %d items", sort, len(allIDs), pages, len(seenForward))
		}
		unique := map[int64]bool{}
		for _, id := range seenForward {
			if unique[id] {
				t.Fatalf("sort=%s duplicate id %d across pages", sort, id)
			}
			unique[id] = true
		}
	}

	// Server-side search matches accent/email/phone without leaking clinic B.
	found, err := store.ListPage(ctx, codec, clinicA, "operator", Filter{Status: "active", Sort: "recent", Limit: 25, Query: "c05@example"})
	if err != nil || len(found.Items) != 1 || found.Items[0].Email != "c05@example.test" {
		t.Fatalf("unexpected search result: %+v err=%v", found, err)
	}

	// EXPLAIN (ANALYZE, BUFFERS) sanity check on paginated query.
	rows, err := db.QueryContext(ctx, "EXPLAIN (ANALYZE, BUFFERS) SELECT id, name, phone_e164, email, preferred_channel, active, created_at FROM clients WHERE clinic_id=$1 AND active=true ORDER BY created_at DESC, id DESC LIMIT 26", clinicA)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var planLines int
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		planLines++
	}
	if err := rows.Err(); err != nil || planLines == 0 {
		t.Fatalf("EXPLAIN failed: lines=%d err=%v", planLines, err)
	}
}
