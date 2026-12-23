package web

import (
	"bytes"
	"strings"
	"testing"

	"estetica/internal/dashboard"
	"estetica/internal/identity"
)

func TestClinicFinancialSummarySeparatesPeriods(t *testing.T) {
	v := view{DashboardBalanceAsOf: "22/12/2026 09:41", Roles: identity.Roles{Finance: true}, DashboardSnap: dashboard.ClinicDashboard{
		Month: "2026-11", Freshness: dashboard.FreshnessFresh, MonthBilledCents: 10000, MonthReceivedCents: 15000,
	}}
	var output bytes.Buffer
	if err := tmpl.ExecuteTemplate(&output, "dashboard-summary", v); err != nil {
		t.Fatal(err)
	}
	html := output.String()
	for _, expected := range []string{"2026-11", "Confirmadas no mês", "Recebimentos brutos no mês", "Saldo calculado em 22/12/2026 09:41"} {
		if !strings.Contains(html, expected) {
			t.Errorf("missing %q", expected)
		}
	}
	if strings.Contains(html, "<progress") || strings.Contains(html, "% do faturamento") {
		t.Error("misleading collection progress")
	}
}
