package messaging

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
)

func TestValidateAndRenderTemplate(t *testing.T) {
	body := "Oi, {nome}! Seu horário com {profissional} está em {data} às {hora}."
	got, err := RenderTemplate(body, TemplateVars{
		Name:         "Ana Júlia",
		Professional: "Dra. Sol",
		Date:         "20/12/2026",
		Time:         "09:30",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "Oi, Ana Júlia! Seu horário com Dra. Sol está em 20/12/2026 às 09:30."
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}

	// Unknown variable rejected.
	for _, bad := range []string{
		"Oi, {desconhecida}",
		"Oi, {nome",
		"Oi, nome}",
		"Oi, {{.Name}}",
		"",
		strings.Repeat("a", MaxTemplateChars+1),
	} {
		if _, err := RenderTemplate(bad, TemplateVars{Name: "Ana"}); err == nil {
			t.Errorf("expected error for template %q", bad)
		}
	}

	// Missing required variable rejected.
	_, err = RenderTemplate("Oi, {nome} em {data}", TemplateVars{Name: "Ana"})
	var fe *fault.Error
	if !errors.As(err, &fe) || fe.Code != fault.CodeInvalidTemplateVariable {
		t.Fatalf("expected INVALID_TEMPLATE_VARIABLE, got %v", err)
	}
}

func TestBuildWhatsAppURL(t *testing.T) {
	msg := "Olá Ana! Valor: 100% & dúvida? #teste + linha1\nlinha2 😊"
	raw, err := BuildWhatsAppURL("+55 (92) 99999-8888", msg)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "wa.me" || u.Path != "/5592999998888" {
		t.Fatalf("unexpected wa.me url parts: %+v", u)
	}
	if u.Query().Get("text") != msg {
		t.Fatalf("round-trip text mismatch: got %q want %q", u.Query().Get("text"), msg)
	}
	for _, badPhone := range []string{"", "123", "abc"} {
		if _, err := BuildWhatsAppURL(badPhone, "Oi"); err == nil {
			t.Errorf("expected error for phone %q", badPhone)
		}
	}
}

func TestTemplateCRUDAndClinicIsolation(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	ctx := context.Background()
	const schema = "studio_messaging_tpl"
	_, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") }()

	u, _ := url.Parse(dsn)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	idStore := identity.NewStore(db)
	_ = idStore.Create(ctx, "Clínica Igual", "ma@example.test", "uma-frase-longa-unica")
	_ = idStore.Create(ctx, "Clínica Igual", "mb@example.test", "uma-frase-longa-unica")
	accA, _ := idStore.AccountByEmail(ctx, "ma@example.test")
	accB, _ := idStore.AccountByEmail(ctx, "mb@example.test")
	clA, _ := idStore.ListAccountClinics(ctx, accA)
	clB, _ := idStore.ListAccountClinics(ctx, accB)

	st := NewStore(db, func() time.Time { return time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC) })
	id, err := st.CreateTemplate(ctx, clA[0].ClinicID, accA, TemplateInput{
		Title: "Retorno", Channel: ChannelWhatsApp, Purpose: "recover_clients",
		Body: "Oi, {nome}! Vamos agendar?",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateTemplate(ctx, clA[0].ClinicID, accA, id, TemplateInput{
		Title: "Retorno v2", Channel: ChannelWhatsApp, Purpose: "recover_clients",
		Body: "Oi, {nome}! Que tal voltar?", Active: true,
	}); err != nil {
		t.Fatal(err)
	}
	tpl, err := st.GetTemplate(ctx, clA[0].ClinicID, id)
	if err != nil || tpl.Version != 2 {
		t.Fatalf("expected version 2, got %+v err=%v", tpl, err)
	}
	if _, err := st.GetTemplate(ctx, clB[0].ClinicID, id); err == nil {
		t.Fatal("clinic B must not read clinic A template")
	}
}

func FuzzRenderTemplate(f *testing.F) {
	f.Add("Oi, {nome}!", "Ana", "Dra. Sol", "20/12/2026", "09:00")
	f.Add("{invalid}", "Ana", "", "", "")
	f.Add("<script>alert(1)</script> {nome}", "Bob", "", "", "")
	f.Fuzz(func(t *testing.T, body, name, prof, date, tm string) {
		out, err := RenderTemplate(body, TemplateVars{Name: name, Professional: prof, Date: date, Time: tm})
		if err == nil && (strings.Contains(out, "{nome}") || strings.Contains(out, "{profissional}") || strings.Contains(out, "{data}") || strings.Contains(out, "{hora}")) {
			t.Fatalf("left unreplaced placeholder in %q", out)
		}
	})
}

func FuzzBuildWhatsAppURL(f *testing.F) {
	f.Add("+55 92 99999-8888", "Oi & tudo bem? #1 + \n 😊")
	f.Add("invalid", "Oi")
	f.Fuzz(func(t *testing.T, phone, msg string) {
		raw, err := BuildWhatsAppURL(phone, msg)
		if err != nil {
			return
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Host != "wa.me" {
			t.Fatalf("invalid wa.me URL generated: %q err=%v", raw, err)
		}
		for _, ch := range strings.TrimPrefix(u.Path, "/") {
			if ch < '0' || ch > '9' {
				t.Fatalf("non-digit in wa.me path: %q", u.Path)
			}
		}
	})
}
