package clients

import (
	"strings"
	"testing"
	"time"

	"estetica/internal/platform/pagination"
)

func TestTimelineScale(t *testing.T) {
	db, store, _, clinic, _, actor := openClientsTestDB(t, "client_history_scale")
	// One unusually active client and a noisy neighbour. Paired timestamps and IDs
	// straddle page boundaries and expose missing source tie breakers.
	_, err := db.Exec(`
 INSERT INTO clients(clinic_id,name) VALUES (1,'A'),(1,'B');
 INSERT INTO professionals(clinic_id,name) VALUES(1,'Staff');
 INSERT INTO catalog_items(clinic_id,name,kind,price_cents,duration_minutes) VALUES(1,'Sample','service',2000,60);
 INSERT INTO appointments(clinic_id,client_id,professional_id,service_id,start_at,end_at)
 SELECT 1,1+i%2,1,1,now()+i*interval '1 hour',now()+(i+1)*interval '1 hour' FROM generate_series(1,10000) i;
 INSERT INTO appointment_events(clinic_id,appointment_id,to_status,occurred_at)
 SELECT 1,id,'scheduled',start_at FROM appointments ORDER BY id;
 INSERT INTO sales(clinic_id,client_id,professional_id,status,gross_cents,net_cents,confirmed_at)
 SELECT 1,client_id,1,'confirmed',2000,2000,start_at FROM appointments ORDER BY id;
 INSERT INTO audit_events(clinic_id,actor_account_id,resource_id,resource_type,action)
 SELECT 1,1,id,'sale','sale.confirmed' FROM sales;
 INSERT INTO installments(clinic_id,sale_id,sequence_no,due_on,amount_cents,paid_cents)
 SELECT 1,id,1,current_date,2000,2000 FROM sales ORDER BY id;
 INSERT INTO payments(clinic_id,sale_id,installment_id,amount_cents,method,received_at)
 SELECT 1,id,id,2000,'cash',confirmed_at FROM sales ORDER BY id;
 ANALYZE appointments; ANALYZE appointment_events; ANALYZE sales; ANALYZE payments; ANALYZE audit_events;`)
	if err != nil {
		t.Fatal(err)
	}
	r := TimelineRequest{Clinic: clinic, Client: 1, Account: actor, Role: "owner", Finance: true, Kind: "all"}
	codec := pagination.NewCodec([]byte("01234567890123456789012345678901"), time.Now)
	seen := map[[2]int64]bool{}
	for i := 0; i < 3; i++ {
		page, e := store.Timeline(t.Context(), codec, r)
		if e != nil || len(page.Items) != 25 || page.Next == "" {
			t.Fatalf("page %d: %v (%d rows)", i, e, len(page.Items))
		}
		for j, event := range page.Items {
			k := [2]int64{event.Source, event.ID}
			if seen[k] || event.ID%2 == 1 || event.Source != int64(4-(i*25+j)%3) || event.Source == 3 && event.Actor != actor {
				t.Fatalf("wrong event %+v", event)
			}
			seen[k] = true
		}
		r.After = page.Next
	}
	rows, err := db.Query("EXPLAIN (ANALYZE, BUFFERS) "+timelineSQL(r, false, false), clinic, 1, 26)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(line, "Execution Time") || strings.Contains(line, "Planning Time") || strings.Contains(line, "Buffers:") || strings.Contains(line, "Scan") {
			t.Log(line)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
