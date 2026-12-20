package web

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"estetica/internal/identity"
)

func TestTeamReferenceScreenFlows(t *testing.T) {
	_, store, h := openWebTestDB(t, "studio_web_team_refactor")
	ctx := context.Background()
	const pass = "uma-frase-longa-unica"

	if err := store.Create(ctx, "Clínica Equipe", "owner-team@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner-team@example.test", pass)
	sumOwner, err := store.Account(ctx, identity.Digest(cOwner.Value))
	if err != nil {
		t.Fatal(err)
	}

	// GET /team renders real count badge, data-table, and modal trigger.
	wTeam := webReq(h, "GET", "/team", nil, cOwner, false)
	if wTeam.Code != 200 || !strings.Contains(wTeam.Body.String(), `id="team-count" class="badge badge--count">1</span>`) || !strings.Contains(wTeam.Body.String(), `hx-get="/team/new"`) {
		t.Fatalf("unexpected GET /team response: code=%d", wTeam.Code)
	}

	// GET /team/new serves modal fragment for HTMX and full layout without JS.
	wFrag := webReq(h, "GET", "/team/new", nil, cOwner, true)
	if wFrag.Code != 200 || strings.Contains(wFrag.Body.String(), "<!doctype html>") || !strings.Contains(wFrag.Body.String(), `data-dialog-title="Adicionar membro"`) {
		t.Fatalf("expected modal fragment for HX-Request GET /team/new, got code=%d", wFrag.Code)
	}
	wFull := webReq(h, "GET", "/team/new", nil, cOwner, false)
	if wFull.Code != 200 || !strings.Contains(wFull.Body.String(), "<!doctype html>") {
		t.Fatalf("expected full page fallback for non-HTMX GET /team/new, got code=%d", wFull.Code)
	}

	// HTMX invalid submit (no role selected) keeps modal open (400), preserves email, NEVER echoes password.
	const secretPass = "senha-secreta-nao-ecoar-999"
	wBad := webReq(h, "POST", "/team", url.Values{
		"email":    {"nova-op@example.test"},
		"password": {secretPass},
	}, cOwner, true)
	if wBad.Code != 400 || !strings.Contains(wBad.Body.String(), "nova-op@example.test") || strings.Contains(wBad.Body.String(), secretPass) {
		t.Fatalf("invalid HTMX team create mishandled: code=%d leakedPass=%v", wBad.Code, strings.Contains(wBad.Body.String(), secretPass))
	}

	// HTMX valid submit updates #team-table + OOB #team-count=2 + closeOverlay & showToast trigger.
	wOK := webReq(h, "POST", "/team", url.Values{
		"email":         {"nova-op@example.test"},
		"password":      {pass},
		"role_operator": {"on"},
	}, cOwner, true)
	trig := wOK.Header().Get("HX-Trigger")
	if wOK.Code != 200 || !strings.Contains(trig, "closeOverlay") || !strings.Contains(trig, "showToast") || !strings.Contains(wOK.Body.String(), `id="team-count" hx-swap-oob="true"`) || !strings.Contains(wOK.Body.String(), ">2</span>") {
		t.Fatalf("valid HTMX team create wrong: code=%d trigger=%q", wOK.Code, trig)
	}

	// Query/role filtering works server-side.
	wFilt := webReq(h, "GET", "/team?q=nova-op&role=operator&status=active", nil, cOwner, false)
	if wFilt.Code != 200 || !strings.Contains(wFilt.Body.String(), "nova-op@example.test") || strings.Contains(wFilt.Body.String(), `data-member-row="`+strconv.FormatInt(sumOwner.AccountID, 10)+`"`) {
		t.Fatalf("team filter failed: code=%d", wFilt.Code)
	}

	// Last-owner protection blocks disabling the only owner.
	wLast := webReq(h, "POST", "/team/"+strconv.FormatInt(sumOwner.AccountID, 10)+"/disable", nil, cOwner, true)
	if wLast.Code != 409 {
		t.Fatalf("expected 409 LAST_OWNER_PROTECTED when disabling last owner, got %d", wLast.Code)
	}

	// GET /team/{id}/roles returns edit modal fragment.
	wRoles := webReq(h, "GET", "/team/"+strconv.FormatInt(sumOwner.AccountID, 10)+"/roles", nil, cOwner, true)
	if wRoles.Code != 200 || !strings.Contains(wRoles.Body.String(), `data-dialog-title="Editar permissões"`) {
		t.Fatalf("expected roles edit modal fragment, got code=%d", wRoles.Code)
	}
}
