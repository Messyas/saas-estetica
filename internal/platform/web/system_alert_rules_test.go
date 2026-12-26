package web

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNotificationsShowsReadOnlySystemRules(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, 200, view{Notifications: true})
	html := w.Body.String()
	if !strings.Contains(html, "Regras automáticas do sistema") {
		t.Fatal("system rules are missing from notifications")
	}
}

func TestAlertsPageOmitsSystemRules(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, 200, view{Alerts: true})
	if strings.Contains(w.Body.String(), "Regras automáticas do sistema") {
		t.Fatal("system rules belong only on the notifications page")
	}
}

func TestTeamHeaderOmitsCountBadge(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, 200, view{Team: true, TeamCount: 3})
	if strings.Contains(w.Body.String(), `id="team-count"`) {
		t.Fatal("team count badge should be absent")
	}
}

func TestSystemAlertCatalogIsReadOnly(t *testing.T) {
	var out bytes.Buffer
	if err := tmpl.ExecuteTemplate(&out, "system-alert-rules", view{}); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	if !strings.Contains(html, "Somente leitura") || strings.Contains(html, "<form") || strings.Contains(html, "hx-post=") {
		t.Fatal("system rules must be displayed without mutation controls")
	}
	seen := make(map[string]bool)
	for _, rule := range systemAlertRules() {
		if rule.Key == "" || seen[rule.Key] || !strings.Contains(html, rule.Name) || rule.Description == "" {
			t.Errorf("invalid system alert rule %q", rule.Key)
		}
		seen[rule.Key] = true
	}
	if len(seen) != 10 {
		t.Errorf("expected 10 system alert rules, got %d", len(seen))
	}
	for _, key := range []string{"supply_low_stock", "supply_expiring"} {
		if !seen[key] {
			t.Errorf("missing supply alert rule %q", key)
		}
	}
}
