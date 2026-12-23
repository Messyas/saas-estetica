package web

import (
	"bytes"
	"estetica/internal/identity"
	"strings"
	"testing"
)

func TestTeamActionsAreVisibleInRow(t *testing.T) {
	var output bytes.Buffer
	err := tmpl.ExecuteTemplate(&output, "team-table", view{Members: []identity.Member{{AccountID: 2, Email: "member@example.test", Active: true}}})
	if err != nil {
		t.Fatal(err)
	}
	html := output.String()
	if strings.Contains(html, "dropdown__menu") {
		t.Fatal("row actions must remain visible")
	}
	for _, label := range []string{"Editar", "Remover acesso"} {
		if !strings.Contains(html, label) {
			t.Errorf("missing %s", label)
		}
	}
}
