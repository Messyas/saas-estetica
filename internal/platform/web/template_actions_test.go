package web

import (
	"bytes"
	"context"
	"estetica/internal/messaging"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

func TestMessageTemplateListActions(t *testing.T) {
	var output bytes.Buffer
	if err := tmpl.ExecuteTemplate(&output, "templates", view{MessageTemplates: []messaging.Template{{ID: 7, Title: "Test", Body: strings.Repeat("x", 2000)}}}); err != nil {
		t.Fatal(err)
	}
	html := output.String()
	for _, want := range []string{"/templates/7/detail", "/templates/7/edit", "/templates/7/delete"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestMessageTemplateCRUD(t *testing.T) {
	_, store, handler := openWebTestDB(t, "studio_template_crud")
	ctx := context.Background()
	const password = "synthetic-template-password"
	for _, email := range []string{"first@example.test", "second@example.test"} {
		if err := store.Create(ctx, "Synthetic clinic", email, password); err != nil {
			t.Fatal(err)
		}
	}
	first := loginCookie(t, handler, "first@example.test", password)
	second := loginCookie(t, handler, "second@example.test", password)
	form := url.Values{"title": {"Return"}, "channel": {"email"}, "body": {"Hello {nome}"}}
	if w := webReq(handler, "POST", "/templates", form, first, false); w.Code != 303 {
		t.Fatalf("create: %d", w.Code)
	}
	page := webReq(handler, "GET", "/templates", nil, first, false)
	match := regexp.MustCompile(`/templates/(\d+)/detail`).FindStringSubmatch(page.Body.String())
	if len(match) != 2 {
		t.Fatal("created template missing")
	}
	path := "/templates/" + match[1]
	if w := webReq(handler, "GET", path+"/detail", nil, second, true); w.Code != 404 {
		t.Fatalf("cross-clinic view: %d", w.Code)
	}
	if w := webReq(handler, "POST", path+"/delete", nil, second, false); w.Code != 404 {
		t.Fatalf("cross-clinic delete: %d", w.Code)
	}
	if w := webReq(handler, "GET", path+"/edit", nil, first, true); w.Code != 200 || !strings.Contains(w.Body.String(), "Hello {nome}") {
		t.Fatal("edit form missing body")
	}
	form.Set("body", "Updated {nome}")
	if w := webReq(handler, "POST", path+"/edit", form, first, false); w.Code != 303 {
		t.Fatalf("edit: %d", w.Code)
	}
	if w := webReq(handler, "GET", path+"/detail", nil, first, true); !strings.Contains(w.Body.String(), "Updated {nome}") {
		t.Fatal("updated body missing")
	}
	if w := webReq(handler, "POST", path+"/delete", nil, first, false); w.Code != 303 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := webReq(handler, "GET", path+"/detail", nil, first, true); w.Code != 404 {
		t.Fatalf("archived detail: %d", w.Code)
	}
	if w := webReq(handler, "GET", "/templates", nil, first, false); strings.Contains(w.Body.String(), path+"/detail") {
		t.Fatal("archived template still listed")
	}
}
