package web

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"estetica/internal/identity"
)

func TestClientComboboxLookup2000ClientsAndCrossClinicGuard(t *testing.T) {
	db, store, h := openWebTestDB(t, "studio_web_combobox_2000")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"

	if err := store.Create(ctx, "Clínica Mil", "mil@example.test", pass); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, "Clínica Outra", "outra@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cA := loginCookie(t, h, "mil@example.test", pass)
	cB := loginCookie(t, h, "outra@example.test", pass)
	sumA, err := store.Account(ctx, identity.Digest(cA.Value))
	if err != nil {
		t.Fatal(err)
	}
	sumB, err := store.Account(ctx, identity.Digest(cB.Value))
	if err != nil {
		t.Fatal(err)
	}

	// Seed catalog + 2,000 active clients in Clinic A + 1 client in Clinic B.
	if w := webReq(h, "POST", "/catalog/professionals", url.Values{"name": {"Dra. Escala"}}, cA, false); w.Code != 303 {
		t.Fatalf("create prof failed: %d", w.Code)
	}
	if w := webReq(h, "POST", "/catalog/items", url.Values{"kind": {"service"}, "name": {"Facial"}, "price": {"150,00"}, "duration_minutes": {"60"}}, cA, false); w.Code != 303 {
		t.Fatalf("create svc failed: %d", w.Code)
	}
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO clients(clinic_id, name, phone_e164, email, active)
		 SELECT $1, 'Cliente ' || lpad(g::text, 4, '0'), '+559297000' || lpad(g::text, 4, '0'), 'cli' || g || '@example.test', true
		 FROM generate_series(1, 2000) AS g`,
		sumA.ClinicID,
	); err != nil {
		t.Fatal(err)
	}
	var foreignClientID int64
	if err := db.QueryRowContext(ctx, `INSERT INTO clients(clinic_id, name, active) VALUES($1, 'Cliente Estrangeira', true) RETURNING id`, sumB.ClinicID).Scan(&foreignClientID); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/appointments/new?date=2027-01-01&view=week", "/sales/new?month=2027-01"} {
		t.Run(path, func(t *testing.T) {
			res := webReq(h, "POST", path, url.Values{"client_search": {"Cliente 2000"}}, cA, false)
			if res.Code != 200 || !strings.Contains(res.Body.String(), ">Cliente 2000</option>") || strings.Contains(res.Body.String(), ">Cliente 0001</option>") {
				t.Fatalf("HTML picker cannot reach client 2000: %d", res.Code)
			}
			res = webReq(h, "POST", path, url.Values{"client_search": {"Estrangeira"}}, cA, false)
			if res.Code != 200 || strings.Contains(res.Body.String(), "Cliente Estrangeira") || !strings.Contains(res.Body.String(), `name="client_search"`) {
				t.Fatal("empty search must allow retry without exposing other clinics")
			}
		})
	}
	// Initial agenda & billing create forms must NOT dump 2,000 <option> rows, use unique per-instance IDs, and separate fallback/enhanced controls.
	for _, tc := range []struct {
		path    string
		inputID string
	}{
		{"/appointments/new", `id="appt-client-input"`},
		{"/sales/new", `id="sale-client-input"`},
	} {
		w := webReq(h, "GET", tc.path, nil, cA, false)
		body := w.Body.String()
		if w.Code != 200 {
			t.Fatalf("GET %s failed: %d", tc.path, w.Code)
		}
		if strings.Count(body, "Cliente 0") > 30 || !strings.Contains(body, "data-combobox") || !strings.Contains(body, tc.inputID) || !strings.Contains(body, "data-fallback") || !strings.Contains(body, "data-enhanced") {
			t.Fatalf("GET %s should render enhanced combobox with unique ID %s and bounded fallback", tc.path, tc.inputID)
		}
	}

	// Every target position (1, 25, 100, 101, 500, 2000) is discoverable via POST /clients/lookup.
	var client2000ID int64
	for _, pos := range []int{1, 25, 100, 101, 500, 2000} {
		label := fmt.Sprintf("Cliente %04d", pos)
		w := webReq(h, "POST", "/clients/lookup", url.Values{"q": {label}, "prefix": {"appt-client"}}, cA, true)
		if w.Code != 200 || !strings.Contains(w.Body.String(), label) || !strings.Contains(w.Body.String(), `id="appt-client-opt-`) || strings.Contains(w.Body.String(), "Estrangeira") {
			t.Fatalf("lookup failed for position %d (%s): code=%d", pos, label, w.Code)
		}
		if pos == 2000 {
			if err := db.QueryRowContext(ctx, `SELECT id FROM clients WHERE clinic_id=$1 AND name=$2`, sumA.ClinicID, label).Scan(&client2000ID); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Empty query paginates via opaque cursor (first 25 results + non-empty data-next-cursor metadata).
	wPage1 := webReq(h, "POST", "/clients/lookup", url.Values{"q": {""}, "prefix": {"sale-client"}}, cA, true)
	p1Body := wPage1.Body.String()
	if wPage1.Code != 200 || !strings.Contains(p1Body, "data-lookup-meta") || strings.Contains(p1Body, `data-next-cursor=""`) || strings.Contains(p1Body, "Cliente 0101") {
		t.Fatalf("expected bounded first combobox page with opaque next cursor: code=%d", wPage1.Code)
	}

	var profID, svcID int64
	if err := db.QueryRowContext(ctx, `SELECT id FROM professionals WHERE clinic_id=$1 LIMIT 1`, sumA.ClinicID).Scan(&profID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT id FROM catalog_items WHERE clinic_id=$1 LIMIT 1`, sumA.ClinicID).Scan(&svcID); err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC().Format("2006-01-02")

	// Booking an appointment for client #2000 succeeds.
	if w := webReq(h, "POST", "/appointments", url.Values{
		"client_id":       {strconv.FormatInt(client2000ID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"service_id":      {strconv.FormatInt(svcID, 10)},
		"date":            {today},
		"start_time":      {"09:00"},
		"end_time":        {"10:00"},
	}, cA, false); w.Code != 303 {
		t.Fatalf("expected booking client #2000 to succeed (303), got %d", w.Code)
	}

	// Cross-clinic client ID is rejected server-side (409).
	if w := webReq(h, "POST", "/appointments", url.Values{
		"client_id":       {strconv.FormatInt(foreignClientID, 10)},
		"professional_id": {strconv.FormatInt(profID, 10)},
		"service_id":      {strconv.FormatInt(svcID, 10)},
		"date":            {today},
		"start_time":      {"11:00"},
		"end_time":        {"12:00"},
	}, cA, false); w.Code != 409 {
		t.Fatalf("expected foreign client ID to be rejected (409), got %d", w.Code)
	}
}
