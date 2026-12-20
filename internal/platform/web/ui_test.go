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

func TestLayoutContracts(t *testing.T) {
	for _, tc := range []struct {
		name string
		data view
		want []string
	}{
		{"login", view{Google: true, Mail: true, Error: "<erro>"}, []string{"Acessar o painel", "&lt;erro&gt;", `href="/google"`, `href="/recuperar"`}},
		{"conta", view{Clinic: "Teste", Account: true}, []string{"Minha conta", `action="/seguranca/senha"`}},
		{"mfa", view{Clinic: "Teste", Account: true, Ready: true, MFA: true, Google: true}, []string{`action="/seguranca/desativar"`, `action="/seguranca/google"`, `name="code"`}},
		{"codigo", view{Challenge: true}, []string{`action="/segundo-fator"`}},
		{"recuperacao", view{Recover: true}, []string{`action="/recuperar/confirmar"`, `name="confirm"`}},
		{"demo", view{Demo: true, Clinic: "Demo"}, []string{`href="#horarios"`, `id="horarios"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			render(w, 200, tc.data)
			s := w.Body.String()
			if w.Code != 200 || strings.Count(s, "<h1") != 1 || strings.Count(s, "<main") != 1 || strings.Count(s, `id="shell"`) != 1 {
				t.Fatal("layout incompleto ou duplicado")
			}
			for _, x := range tc.want {
				if !strings.Contains(s, x) {
					t.Errorf("ausente %s", x)
				}
			}
			if tc.name == "conta" && strings.Count(s, `name="password"`) != 1 {
				t.Error("campo de senha sem ação disponível")
			}
		})
	}
}
