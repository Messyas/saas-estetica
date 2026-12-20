package identity

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"sync"
	"testing"

	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
)

func openTestSchema(t *testing.T, schema string) (*sql.DB, Store) {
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
	return db, NewStore(db)
}

func issueTestSession(t *testing.T, s Store, email, rawToken string) []byte {
	t.Helper()
	ctx := context.Background()
	id, rev, _, _, err := s.Credentials(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := s.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	tok := Digest(rawToken)
	if _, err := tx.IssueSession(tok, id, rev); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestParseRoles(t *testing.T) {
	r, err := ParseRoles("owner, finance")
	if err != nil || !r.Owner || r.Operator || !r.Finance {
		t.Fatalf("unexpected parse result: %+v err=%v", r, err)
	}
	for _, raw := range []string{"", " ", "admin", "platform_admin", "owner,bogus"} {
		if _, err := ParseRoles(raw); err == nil {
			t.Errorf("expected error for roles %q", raw)
		} else {
			var issue *fault.Error
			if !errors.As(err, &issue) || issue.Code != fault.CodeInvalidRole {
				t.Errorf("expected CodeInvalidRole for %q, got %v", raw, err)
			}
		}
	}
}

func TestSameNameClinicsIsolated(t *testing.T) {
	_, s := openTestSchema(t, "studio_identity_same_name")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := s.Create(ctx, "Clínica Igual", "a@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "Clínica Igual", "b@example.test", pass); err != nil {
		t.Fatal(err)
	}
	tokA := issueTestSession(t, s, "a@example.test", "token-a")
	tokB := issueTestSession(t, s, "b@example.test", "token-b")
	sumA, err := s.Account(ctx, tokA)
	if err != nil {
		t.Fatal(err)
	}
	sumB, err := s.Account(ctx, tokB)
	if err != nil {
		t.Fatal(err)
	}
	if sumA.ClinicID == 0 || sumB.ClinicID == 0 || sumA.ClinicID == sumB.ClinicID {
		t.Fatalf("expected distinct clinic IDs, got A=%d B=%d", sumA.ClinicID, sumB.ClinicID)
	}
	if !sumA.MembershipActive || !sumA.Roles.Owner || sumA.Timezone == "" {
		t.Fatalf("unexpected summary A: %+v", sumA)
	}
	membersA, err := s.ListMembers(ctx, sumA.ClinicID)
	if err != nil {
		t.Fatal(err)
	}
	if len(membersA) != 1 || membersA[0].Email != "a@example.test" {
		t.Fatalf("clinic A leaked members: %+v", membersA)
	}

	// Cross-clinic mutations must fail with CodeResourceNotFound.
	err = s.UpdateMemberRoles(ctx, sumA.ClinicID, sumB.AccountID, sumA.AccountID, Roles{Operator: true})
	var issue *fault.Error
	if !errors.As(err, &issue) || issue.Code != fault.CodeResourceNotFound {
		t.Fatalf("expected CodeResourceNotFound for cross-clinic role update, got %v", err)
	}
	err = s.SetMemberActive(ctx, sumA.ClinicID, sumB.AccountID, sumA.AccountID, false)
	if !errors.As(err, &issue) || issue.Code != fault.CodeResourceNotFound {
		t.Fatalf("expected CodeResourceNotFound for cross-clinic disable, got %v", err)
	}
}

func TestLastOwnerProtectedAndConcurrent(t *testing.T) {
	_, s := openTestSchema(t, "studio_identity_owners")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := s.Create(ctx, "Clínica Alpha", "owner1@example.test", pass); err != nil {
		t.Fatal(err)
	}
	tok1 := issueTestSession(t, s, "owner1@example.test", "token-o1")
	sum1, err := s.Account(ctx, tok1)
	if err != nil {
		t.Fatal(err)
	}

	// Single owner cannot be demoted or deactivated.
	err = s.UpdateMemberRoles(ctx, sum1.ClinicID, sum1.AccountID, sum1.AccountID, Roles{Operator: true})
	var issue *fault.Error
	if !errors.As(err, &issue) || issue.Code != fault.CodeLastOwnerProtected {
		t.Fatalf("expected CodeLastOwnerProtected on demote, got %v", err)
	}
	err = s.SetMemberActive(ctx, sum1.ClinicID, sum1.AccountID, sum1.AccountID, false)
	if !errors.As(err, &issue) || issue.Code != fault.CodeLastOwnerProtected {
		t.Fatalf("expected CodeLastOwnerProtected on deactivate, got %v", err)
	}

	// Add second owner and race demoting each other on two connections.
	owner2ID, err := s.CreateMember(ctx, sum1.ClinicID, sum1.AccountID, "owner2@example.test", pass, Roles{Owner: true})
	if err != nil {
		t.Fatal(err)
	}
	runRace := func(name string, op func(targetID, actorID int64) error) {
		t.Helper()
		start := make(chan struct{})
		errs := make(chan error, 2)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			errs <- op(sum1.AccountID, owner2ID)
		}()
		go func() {
			defer wg.Done()
			<-start
			errs <- op(owner2ID, sum1.AccountID)
		}()
		close(start)
		wg.Wait()
		close(errs)
		var okCount, protectedCount int
		for err := range errs {
			if err == nil {
				okCount++
				continue
			}
			var fe *fault.Error
			if errors.As(err, &fe) && fe.Code == fault.CodeLastOwnerProtected {
				protectedCount++
				continue
			}
			t.Fatalf("%s: unexpected error: %v", name, err)
		}
		if okCount != 1 || protectedCount != 1 {
			t.Fatalf("%s: expected 1 success and 1 LAST_OWNER_PROTECTED, got ok=%d protected=%d", name, okCount, protectedCount)
		}
	}

	runRace("demote", func(target, actor int64) error {
		return s.UpdateMemberRoles(ctx, sum1.ClinicID, target, actor, Roles{Operator: true})
	})

	// Restore both as active owners for deactivation race.
	if err := s.UpdateMemberRoles(ctx, sum1.ClinicID, sum1.AccountID, owner2ID, Roles{Owner: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateMemberRoles(ctx, sum1.ClinicID, owner2ID, sum1.AccountID, Roles{Owner: true}); err != nil {
		t.Fatal(err)
	}

	runRace("deactivate", func(target, actor int64) error {
		return s.SetMemberActive(ctx, sum1.ClinicID, target, actor, false)
	})
}

func TestSwitchSessionClinicAndDeactivation(t *testing.T) {
	_, s := openTestSchema(t, "studio_identity_switch")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := s.Create(ctx, "Clínica A", "a@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "Clínica B", "b@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "Clínica C", "c@example.test", pass); err != nil {
		t.Fatal(err)
	}
	tokA := issueTestSession(t, s, "a@example.test", "token-a")
	tokB := issueTestSession(t, s, "b@example.test", "token-b")
	tokC := issueTestSession(t, s, "c@example.test", "token-c")
	sumA, err := s.Account(ctx, tokA)
	if err != nil {
		t.Fatal(err)
	}
	sumB, err := s.Account(ctx, tokB)
	if err != nil {
		t.Fatal(err)
	}
	sumC, err := s.Account(ctx, tokC)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.AddExistingMember(ctx, sumB.ClinicID, sumA.AccountID, sumB.AccountID, Roles{Operator: true}); err != nil {
		t.Fatal(err)
	}
	clinics, err := s.ListAccountClinics(ctx, sumA.AccountID)
	if err != nil || len(clinics) != 2 {
		t.Fatalf("expected 2 clinics for account A, got %+v err=%v", clinics, err)
	}
	if err := s.SwitchSessionClinic(ctx, tokA, sumB.ClinicID); err != nil {
		t.Fatal(err)
	}
	sumAfter, err := s.Account(ctx, tokA)
	if err != nil || sumAfter.ClinicID != sumB.ClinicID || !sumAfter.Roles.Operator || sumAfter.Roles.Owner {
		t.Fatalf("unexpected account summary after switch: %+v err=%v", sumAfter, err)
	}
	if err := s.SwitchSessionClinic(ctx, tokA, sumC.ClinicID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows switching to foreign clinic, got %v", err)
	}

	// Disabling A's membership in B clears clinic_id on A's session in B immediately.
	if err := s.SetMemberActive(ctx, sumB.ClinicID, sumA.AccountID, sumB.AccountID, false); err != nil {
		t.Fatal(err)
	}
	sumRevoked, err := s.Account(ctx, tokA)
	if err != nil || sumRevoked.MembershipActive || sumRevoked.ClinicID != 0 {
		t.Fatalf("expected revoked clinic session after disable, got %+v err=%v", sumRevoked, err)
	}
}

func TestPlatformRoleGrantAndRevoke(t *testing.T) {
	_, s := openTestSchema(t, "studio_identity_platform")
	ctx := context.Background()
	if err := s.Create(ctx, "Clínica Admin", "admin@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	tok := issueTestSession(t, s, "admin@example.test", "token-adm")
	sum, err := s.Account(ctx, tok)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.GrantPlatformRole(ctx, sum.AccountID, false, true); err == nil {
		t.Fatal("expected error granting platform_finance_read without platform_admin")
	}
	if err := s.GrantPlatformRole(ctx, sum.AccountID, true, false); err != nil {
		t.Fatal(err)
	}
	sum, err = s.Account(ctx, tok)
	if err != nil || !sum.Platform.Admin || sum.Platform.FinanceRead {
		t.Fatalf("unexpected platform role after grant: %+v err=%v", sum.Platform, err)
	}
	if err := s.RevokePlatformRole(ctx, sum.AccountID); err != nil {
		t.Fatal(err)
	}
	sum, err = s.Account(ctx, tok)
	if err != nil || sum.Platform.Admin || sum.Platform.FinanceRead {
		t.Fatalf("unexpected platform role after revoke: %+v err=%v", sum.Platform, err)
	}
}
