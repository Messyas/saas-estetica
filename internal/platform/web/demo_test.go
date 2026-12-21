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
		{"09:00", "Ana Lima", "Limpeza de pele", "completed"},
		{"10:00", "Júlia Reis", "Massagem relaxante", "in_progress"},
		{"11:30", "Maria Luz", "Design de sobrancelhas", "waiting"},
		{"14:00", "Lia Mendes", "Drenagem linfática", "confirmed"},
		{"15:30", "Rosa Souza", "Hidratação facial", "scheduled"},
	}})
	s := w.Body.String()
	if strings.Count(s, "data-state=") != 5 {
		t.Fatal("incomplete schedule")
	}
	if os.Getenv("EXPORT_DEMO") != "1" {
		return
	}
	css, err := files.ReadFile("assets/ui.css")
	if err != nil {
		t.Fatal(err)
	}
	js, err := files.ReadFile("assets/theme.js")
	if err != nil {
		t.Fatal(err)
	}
	s = strings.NewReplacer(`<link rel="stylesheet" href="/assets/ui.css">`, "<style>"+string(css)+"</style>", `<script src="/assets/theme.js"></script>`, "<script>"+string(js)+"</script>").Replace(s)
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t\r")
	}
	s = strings.Join(lines, "\n")
	if err := os.WriteFile("../../../docs/amostra.html", []byte(s), 0644); err != nil {
		t.Fatal(err)
	}
}
