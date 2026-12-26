package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
)

func TestCareClinicalRoleAndQuestionnairesHTTP(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("CARE_LOCAL_MEMBERS", "")

	db, store, _ := openWebTestDB(t, "studio_web_care_clinical")
	h := New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)), false)

	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := store.Create(ctx, "Clínica Clínica", "owner-cl@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner-cl@example.test", pass)
	sumOwner, err := store.Account(ctx, identity.Digest(cOwner.Value))
	if err != nil {
		t.Fatal(err)
	}
	clientID, err := clients.NewStore(db).Create(ctx, sumOwner.ClinicID, sumOwner.AccountID, clients.Input{Name: "Rosa"})
	if err != nil {
		t.Fatal(err)
	}
	svcID, err := catalog.NewStore(db).CreateItem(ctx, sumOwner.ClinicID, sumOwner.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Laser", PriceCents: 25000, DurationMinutes: 45,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Owner WITHOUT role_clinical receives 404 on care and questionnaires.
	if w := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10)+"/care", nil, cOwner, false); w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for commercial owner on care, got %d", w.Code)
	}
	if w := webReq(h, "GET", "/care/questionnaires", nil, cOwner, false); w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for commercial owner on questionnaires, got %d", w.Code)
	}

	// Grant role_clinical via /team/{id}/roles.
	wGrant := webReq(h, "POST", "/team/"+strconv.FormatInt(sumOwner.AccountID, 10)+"/roles", url.Values{
		"role_owner":    {"on"},
		"role_operator": {"on"},
		"role_finance":  {"on"},
		"role_clinical": {"on"},
	}, cOwner, false)
	if wGrant.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 granting clinical role, got %d", wGrant.Code)
	}

	// Now owner can open care and questionnaires!
	if w := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10)+"/care", nil, cOwner, false); w.Code != http.StatusOK {
		t.Fatalf("expected 200 on care after granting role_clinical, got %d", w.Code)
	}
	wQ := webReq(h, "GET", "/care/questionnaires", nil, cOwner, false)
	if wQ.Code != http.StatusOK || !strings.Contains(wQ.Body.String(), "Depilação a Laser") {
		t.Fatalf("expected questionnaires page with presets, got %d", wQ.Code)
	}

	// Install preset for service.
	wPreset := webReq(h, "POST", "/care/questionnaires/preset", url.Values{
		"service_id": {strconv.FormatInt(svcID, 10)},
		"preset_key": {"laser"},
	}, cOwner, false)
	if wPreset.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 installing preset, got %d", wPreset.Code)
	}

	// Commercial client overview must NOT contain clinical questionnaire labels.
	wCli := webReq(h, "GET", "/clients/"+strconv.FormatInt(clientID, 10), nil, cOwner, false)
	if strings.Contains(wCli.Body.String(), "fotossensíveis") || strings.Contains(wCli.Body.String(), "Gestante?") {
		t.Fatalf("commercial client overview leaked clinical questionnaire content")
	}
}

