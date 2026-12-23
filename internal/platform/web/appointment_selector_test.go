package web

import (
	"bytes"
	"estetica/internal/identity"
	"strings"
	"testing"
)

func TestAppointmentDetailUsesStatusSelector(t *testing.T) {
	v := view{Roles: identity.Roles{Owner: true}, AllowedTransitions: []string{"confirmed", "cancelled"}}
	var output bytes.Buffer
	if err := tmpl.ExecuteTemplate(&output, "appointment-detail-card", v); err != nil {
		t.Fatal(err)
	}
	html := output.String()
	if !strings.Contains(html, `<select name="status"`) || strings.Contains(html, "<details") {
		t.Fatal("appointment actions must use a status selector and separate views")
	}
}
