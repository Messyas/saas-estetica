package web

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginPresentation(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, 200, view{})
	html := w.Body.String()
	for _, element := range []string{`class="auth-intro"`, `class="form form--wide"`, `id="theme"`, `action="/login"`} {
		if !strings.Contains(html, element) {
			t.Errorf("login is missing %s", element)
		}
	}
}
