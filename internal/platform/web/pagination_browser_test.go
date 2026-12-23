package web

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"estetica/internal/identity"
)

func TestPaginationBrowserReview(t *testing.T) {
	if os.Getenv("RUN_PAGINATION_BROWSER") != "1" {
		t.Skip("browser fixture disabled")
	}
	db, h, clinic := newBrowserClinic(t, "Pagination Clinic", "Staff")
	ctx := context.Background()
	queries := []string{
		`INSERT INTO clients(clinic_id,name,active) SELECT $1,'Pagination Client '||lpad(i::text,3,'0'),true FROM generate_series(1,35) i`,
		`INSERT INTO clients(clinic_id,name,active) VALUES($1,'Unrelated customer',true)`,
		`INSERT INTO sales(clinic_id,client_id,professional_id,status,gross_cents,net_cents,confirmed_at) SELECT $1,c.id,(SELECT id FROM professionals WHERE clinic_id=$1 LIMIT 1),'confirmed',10000,10000,now() FROM clients c WHERE c.clinic_id=$1`,
		`INSERT INTO alerts(clinic_id,rule_key,occurrence_key,entity_type,reason,status) SELECT $1,'test_rule',i::text,'test','Pagination alert '||i,'open' FROM generate_series(1,35) i`,
		`INSERT INTO campaigns(clinic_id,name,objective,status,starts_on,ends_on,channel) VALUES($1,'Pagination campaign','recover_clients','draft',current_date,current_date,'whatsapp')`,
		`INSERT INTO campaign_occurrences(clinic_id,campaign_id,occurrence_date,occurrence_key) SELECT $1,id,current_date,'fixture' FROM campaigns WHERE clinic_id=$1`,
		`INSERT INTO campaign_tasks(clinic_id,campaign_id,occurrence_id,client_id,channel) SELECT $1,(SELECT id FROM campaigns WHERE clinic_id=$1),(SELECT id FROM campaign_occurrences WHERE clinic_id=$1),id,'whatsapp' FROM clients WHERE clinic_id=$1`,
	}
	for _, q := range queries {
		if _, err := db.ExecContext(ctx, q, clinic); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO clinics(name) SELECT 'Clinic '||i FROM generate_series(1,35) i`); err != nil {
		t.Fatal(err)
	}
	adminCookie := loginCookie(t, h, browserEmail, browserPassword)
	account, err := identity.NewStore(db).Account(ctx, identity.Digest(adminCookie.Value))
	if err != nil {
		t.Fatal(err)
	}
	if err := identity.NewStore(db).GrantPlatformRole(ctx, account.AccountID, true, true); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE accounts SET factor='\x010203' WHERE id=$1`, account.AccountID); err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM campaigns WHERE clinic_id=$1`, clinic).Scan(&id); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	defer server.Close()
	cmd := exec.Command("python3", "../../../tests/browser/pagination_review.py", server.URL, fmt.Sprint(id), adminCookie.Value)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
