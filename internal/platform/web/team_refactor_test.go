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

	// HTMX invalid submit (no role selected) keeps modal open (400), marks field invalid, preserves email, NEVER echoes password.
	const secretPass = "senha-secreta-nao-ecoar-999"
	wBad := webReq(h, "POST", "/team", url.Values{
		"email":    {"nova-op@example.test"},
		"password": {secretPass},
	}, cOwner, true)
	badBody := wBad.Body.String()
	if strings.Contains(badBody, " checked") {
		t.Error("validation silently granted a role")
	}
	invalid := webReq(h, "POST", "/team", url.Values{"email": {"invalid"}, "password": {secretPass}, "role_finance": {"on"}}, cOwner, true)
	if !strings.Contains(invalid.Body.String(), `name="role_finance" checked`) || strings.Contains(invalid.Body.String(), `name="role_operator" checked`) {
		t.Error("validation changed submitted finance role")
	}
	if wBad.Code != 400 || wBad.Header().Get("X-Error-Fragment") != "1" || !strings.Contains(badBody, `aria-invalid="true"`) || !strings.Contains(badBody, "nova-op@example.test") || strings.Contains(badBody, secretPass) {
		t.Fatalf("invalid HTMX team create mishandled: code=%d xErr=%q leakedPass=%v", wBad.Code, wBad.Header().Get("X-Error-Fragment"), strings.Contains(badBody, secretPass))
	}

	plain := webReq(h, "POST", "/team", url.Values{"email": {"invalid"}, "password": {secretPass}, "role_finance": {"on"}}, cOwner, false)
	if plain.Code < 400 || !strings.Contains(plain.Body.String(), `name="role_finance" checked`) || strings.Contains(plain.Body.String(), secretPass) {
		t.Fatal("plain HTML lost the chosen role or exposed password")
	}
	// HTMX valid submit updates #team-table + OOB #team-count=2 + closeOverlay & showToast via HX-Trigger-After-Swap.
	wOK := webReq(h, "POST", "/team", url.Values{
		"email":         {"nova-op@example.test"},
		"password":      {pass},
		"role_operator": {"on"},
	}, cOwner, true)
	trig := wOK.Header().Get("HX-Trigger-After-Swap")
	if wOK.Code != 200 || !strings.Contains(trig, "closeOverlay") || !strings.Contains(trig, "showToast") || !strings.Contains(wOK.Body.String(), `id="team-count" hx-swap-oob="true"`) || !strings.Contains(wOK.Body.String(), ">2</span>") {
		t.Fatalf("valid HTMX team create wrong: code=%d trigger=%q", wOK.Code, trig)
	}

	// Query/role filtering works server-side and displays filtered count.
	wFilt := webReq(h, "POST", "/team/search", url.Values{"filter_q": {"nova-op"}, "filter_role": {"operator"}, "filter_status": {"active"}}, cOwner, false)
	if wFilt.Code != 200 || !strings.Contains(wFilt.Body.String(), "nova-op@example.test") || !strings.Contains(wFilt.Body.String(), `id="team-filtered-count"`) || !strings.Contains(wFilt.Body.String(), "Exibindo 1 de 2 membros.") || strings.Contains(wFilt.Body.String(), `data-member-row="`+strconv.FormatInt(sumOwner.AccountID, 10)+`"`) {
		t.Fatalf("team filter failed: code=%d", wFilt.Code)
	}

	// Editing a member's roles while filtered preserves active filter: row drops out of filtered list while total count stays 2.
	var opID int64
	members, err := store.ListMembers(ctx, sumOwner.ClinicID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range members {
		if m.Email == "nova-op@example.test" {
			opID = m.AccountID
		}
	}
	if opID == 0 {
		t.Fatal("created operator member not found")
	}
	wEditFilt := webReq(h, "POST", "/team/"+strconv.FormatInt(opID, 10)+"/roles", url.Values{
		"role_finance":  {"on"},
		"filter_q":      {"nova-op"},
		"filter_role":   {"operator"},
		"filter_status": {"active"},
	}, cOwner, true)
	editBody := wEditFilt.Body.String()
	if wEditFilt.Code != 200 || strings.Contains(editBody, `data-member-row="`+strconv.FormatInt(opID, 10)+`"`) || !strings.Contains(editBody, "Exibindo 0 de 2 membros.") || !strings.Contains(editBody, `id="team-count" hx-swap-oob="true" class="badge badge--count">2</span>`) {
		t.Fatalf("role edit did not preserve active filter coherently: code=%d", wEditFilt.Code)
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
