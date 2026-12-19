package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPainelSemDadosFicticios(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, 200, view{Clinic: "Clínica <A>", Email: "teste@exemplo.org"})
	s := w.Body.String()
	for _, text := range []string{"Agenda de hoje", "Clínica &lt;A&gt;", "Nenhum horário", "Minha conta", "id=\"theme\""} {
		if !strings.Contains(s, text) {
			t.Errorf("ausente %q", text)
		}
	}
	if strings.Contains(s, "Clínica <A>") || strings.Contains(s, "Ana Lima") {
		t.Fatal("conteúdo indevido")
	}
}
