package web

import (
	"bytes"
	"strings"
	"testing"

	"estetica/internal/clients"
	"estetica/internal/identity"
)

func TestClientActionsAreDiscoverable(t *testing.T) {
	operator := identity.Roles{Operator: true}
	cases := []struct {
		template string
		view     view
	}{
		{"client-results-inner", view{Roles: operator, ClientTrackingRows: []ClientTrackingRowView{{ID: 8, Name: "Patient", Active: true}}}},
		{"client-detail-card", view{Roles: operator, ClientSection: "profile", Client: clients.Detail{ID: 8, Name: "Patient", Active: true}}},
		{"appointment-detail-card", view{Roles: operator, Appointment: AppointmentView{ID: 3, ClientID: 8, ClientName: "Patient"}}},
	}
	for _, tc := range cases {
		t.Run(tc.template, func(t *testing.T) {
			var output bytes.Buffer
			if err := tmpl.ExecuteTemplate(&output, tc.template, tc.view); err != nil {
				t.Fatal(err)
			}
			html := output.String()
			visible, _, _ := strings.Cut(html, "<details")
			for _, path := range []string{"/clients/8/edit", "/clients/8/archive"} {
				if !strings.Contains(visible, `href="`+path) {
					t.Errorf("missing direct link to %s before expandable details", path)
				}
			}
		})
	}
}
