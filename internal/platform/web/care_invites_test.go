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

func TestRemoteIntakeInviteHTTPEndToEnd(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("APP_URL", "https://estudio.example")

	db, store, _ := openWebTestDB(t, "studio_web_care_invites")
	h := New(db, slog.New(slog.NewJSONHandler(io.Discard, nil)), false)

	ctx := context.Background()
	const pass = "uma-frase-longa-unica"
	if err := store.Create(ctx, "Estúdio Remoto", "owner-ri@example.test", pass); err != nil {
		t.Fatal(err)
	}
	cOwner := loginCookie(t, h, "owner-ri@example.test", pass)
	sumOwner, err := store.Account(ctx, identity.Digest(cOwner.Value))
	if err != nil {
		t.Fatal(err)
	}
	// Grant clinical role.
	if w := webReq(h, "POST", "/team/"+strconv.FormatInt(sumOwner.AccountID, 10)+"/roles", url.Values{
		"role_owner":    {"on"},
		"role_operator": {"on"},
		"role_finance":  {"on"},
		"role_clinical": {"on"},
	}, cOwner, false); w.Code != http.StatusSeeOther {
		t.Fatalf("grant clinical role: %d", w.Code)
	}

	const clientName = "Sigilosa HTTP"
	clientID, err := clients.NewStore(db).Create(ctx, sumOwner.ClinicID, sumOwner.AccountID, clients.Input{
		Name: clientName, Phone: "+5592999997777",
	})
	if err != nil {
		t.Fatal(err)
	}
	svcID, err := catalog.NewStore(db).CreateItem(ctx, sumOwner.ClinicID, sumOwner.AccountID, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Bioestimulador", PriceCents: 120000, DurationMinutes: 60,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Create remote invite link via POST /clients/{id}/care/invites.
	wCreate := webReq(h, "POST", "/clients/"+strconv.FormatInt(clientID, 10)+"/care/invites", url.Values{
		"service_id": {strconv.FormatInt(svcID, 10)},
		"term_body":  {"Termo pré-consulta"},
	}, cOwner, false)
	body := wCreate.Body.String()
	if wCreate.Code != http.StatusOK || !strings.Contains(body, "data-copy-text=\"https://estudio.example/intake/") || !strings.Contains(body, "wa.me/5592999997777") {
		t.Fatalf("expected created invite banner with copy and WhatsApp link, got %d", wCreate.Code)
	}

	// Extract token from rendered URL.
	const marker = "https://estudio.example/intake/"
	idx := strings.Index(body, marker)
	if idx < 0 {
		t.Fatal("invite URL not found in response")
	}
	rest := body[idx+len(marker):]
	tok, _, _ := strings.Cut(rest, `"`)

	// Unauthenticated GET /intake/{token} works and leaks ZERO client PII.
	wPub := webReq(h, "GET", "/intake/"+tok, nil, nil, false)
	pubBody := wPub.Body.String()
	if wPub.Code != http.StatusOK || !strings.Contains(pubBody, "Bioestimulador") || !strings.Contains(pubBody, "data-signing") {
		t.Fatalf("expected public intake page, got %d", wPub.Code)
	}
	if strings.Contains(pubBody, clientName) || strings.Contains(pubBody, "5592999997777") {
		t.Fatal("public intake page leaked client PII")
	}
	// Invalid token returns 404.
	if w404 := webReq(h, "GET", "/intake/"+strings.Repeat("0", 48), nil, nil, false); w404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown token, got %d", w404.Code)
	}
}

