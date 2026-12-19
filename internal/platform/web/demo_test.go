package web

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestDemo(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, 200, view{Clinic: "Estúdio Aurora", Demo: true, Rows: [][4]string{
		{"09:00", "Ana Lima", "Limpeza de pele", "Finalizado"},
		{"10:00", "Júlia Reis", "Massagem relaxante", "Em atendimento"},
		{"11:30", "Maria Luz", "Design de sobrancelhas", "Aguardando"},
		{"14:00", "Lia Mendes", "Drenagem linfática", "Confirmado"},
		{"15:30", "Rosa Souza", "Hidratação facial", "Agendado"},
	}})
	s := w.Body.String()
	if strings.Count(s, "data-state=") != 5 {
		t.Fatal("agenda incompleta")
	}
	if os.Getenv("EXPORT_DEMO") != "1" {
		return
	}
	css, _ := files.ReadFile("assets/ui.css")
	js, _ := files.ReadFile("assets/theme.js")
	s = strings.NewReplacer(`<link rel="stylesheet" href="/assets/ui.css">`, "<style>"+string(css)+"</style>", `<script src="/assets/theme.js"></script>`, "<script>"+string(js)+"</script>", `<script defer src="/assets/htmx.min.js"></script>`, "", `href="/"`, `href="#agenda"`, `href="/conta"`, `href="#horarios"`, "Minha conta", "Horários", "<main>", `<main id="agenda">`, "<section>", `<section id="horarios">`).Replace(s)
	if err := os.WriteFile("../../../docs/amostra.html", []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}
