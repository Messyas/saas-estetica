package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"estetica/internal/alerts"
	"estetica/internal/billing"
	"estetica/internal/campaigns"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/messaging"
)

func TestDashboardWithoutDemoData(t *testing.T) {
	w := httptest.NewRecorder()
	render(w, 200, view{Clinic: "Clínica <A>", Email: "teste@exemplo.org"})
	s := w.Body.String()
	for _, text := range []string{"Agenda de hoje", "Clínica &lt;A&gt;", "Nenhum horário", "Minha conta", "id=\"theme\""} {
		if !strings.Contains(s, text) {
			t.Errorf("missing %q", text)
		}
	}
	if strings.Contains(s, "Clínica <A>") || strings.Contains(s, "Ana Lima") {
		t.Fatal("unexpected content")
	}
}

func TestWorkspaceShell(t *testing.T) {
	for _, tc := range []struct {
		name string
		data view
		app  bool
	}{
		{"clinic", view{Clinic: "Studio", Team: true}, true},
		{"platform", view{Admin: true}, true},
		{"demo", view{Clinic: "Demo", Demo: true}, false},
		{"login", view{Error: "Invalid credentials"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			render(w, 200, tc.data)
			html := w.Body.String()
			for _, marker := range []string{`class="shell shell--app"`, `class="workspace__canvas" tabindex="0"`} {
				if strings.Contains(html, marker) != tc.app {
					t.Errorf("unexpected presence of %s", marker)
				}
			}
			if tc.app && !strings.Contains(html, `pathLength="1"`) {
				t.Error("sidebar icons need normalized outlines for drawing animations")
			}
		})
	}
}

func TestLayoutContracts(t *testing.T) {
	for _, tc := range []struct {
		name string
		data view
		want []string
	}{
		{"login", view{Google: true, Mail: true, Error: "<erro>"}, []string{"Acessar o painel", "&lt;erro&gt;", `href="/google"`, `href="/recover"`}},
		{"account", view{Clinic: "Teste", Account: true}, []string{"Minha conta", `action="/security/password"`}},
		{"mfa", view{Clinic: "Teste", Account: true, Ready: true, MFA: true, Google: true}, []string{`action="/security/disable-mfa"`, `action="/security/link-google"`, `name="code"`}},
		{"code", view{Challenge: true}, []string{`action="/second-factor"`}},
		{"recovery", view{Recover: true}, []string{`action="/recover/confirm"`, `name="confirm"`}},
		{"demo", view{Demo: true, Clinic: "Demo"}, []string{`href="#schedule"`, `id="schedule"`}},
		{"team", view{Clinic: "Clínica <A>", Team: true, TeamCount: 1, Roles: identity.Roles{Owner: true}, Members: []identity.Member{{AccountID: 7, Email: "membro@example.test", Roles: identity.Roles{Operator: true}, Active: true}}}, []string{"Equipe", "Clínica &lt;A&gt;", `id="team-count"`, `href="/team/7/roles"`, `hx-get="/team/7/roles"`, `action="/team/7/disable"`, `hx-get="/team/new"`}},
		{"admin", view{Admin: true, AdminFinance: false, HasClinic: true, Email: "admin@example.test", MFA: true}, []string{"Administração da plataforma", "Restrita", `href="/"`}},
		{"catalog", view{Clinic: "Clínica <A>", Catalog: true, CatalogShowItems: true, Roles: identity.Roles{Owner: true}, CatalogItems: []catalog.Item{{ID: 1, Kind: catalog.KindService, Name: "Limpeza", PriceCents: 18000, DurationMinutes: 60, Active: true}}}, []string{"Catálogo", "R$ 180,00", `href="/catalog/professionals"`, `hx-get="/catalog/items/new"`}},
		{"catalog_prof_new", view{Clinic: "Clínica <A>", CatalogProfNew: true, Roles: identity.Roles{Owner: true}}, []string{"Nova profissional", `action="/catalog/professionals"`}},
		{"catalog_item_new", view{Clinic: "Clínica <A>", CatalogItemNew: true, Roles: identity.Roles{Owner: true}}, []string{"Novo item", `action="/catalog/items"`}},
		{"clients", view{Clinic: "Clínica <A>", Clients: true, Roles: identity.Roles{Operator: true}, ClientTracking: clients.TrackingPage{Month: "2026-12", Limit: 25, Sort: "recent", Items: []clients.TrackingRow{{ID: 2, Name: "Ana", Active: true}}}, ClientTrackingRows: []ClientTrackingRowView{{ID: 2, Name: "Ana", Active: true, LastVisitLabel: "—", NextApptLabel: "—", LastContactLabel: "—"}}, ClientTrackingFilter: clients.TrackingFilter{Status: "active", Month: "2026-12"}}, []string{"Clientes", "Acompanhamento mensal", `action="/clients/search"`, `hx-get="/clients/2/detail"`}},
		{"client_detail", view{Clinic: "Clínica <A>", ClientDetail: true, ClientSection: "profile", Roles: identity.Roles{Operator: true}, Client: clients.Detail{ID: 2, Name: "Ana", Notes: "Obs teste", PreferredChannel: "whatsapp", Active: true}}, []string{"Ficha do cliente", "Obs teste", `href="/clients/2/edit"`}},
		{"appointment_detail", view{Clinic: "Clínica <A>", AppointmentDetail: true, Roles: identity.Roles{Operator: true}, Appointment: AppointmentView{ID: 5, ClientID: 2, ClientName: "Ana", ServiceName: "Limpeza", ProfessionalName: "Dra. Sol", Status: "scheduled", StartLabel: "20/12/2026 09:00", EndLabel: "10:00"}, AllowedTransitions: []string{"confirmed", "cancelled"}}, []string{"Atendimento", `action="/appointments/5/transition"`, `hx-get="/appointments/5/detail?section=reschedule"`}},
		{"billing", view{Clinic: "Clínica <A>", Billing: true, Roles: identity.Roles{Finance: true}, BillingIndicators: billing.Indicators{Month: "2026-12", BilledCents: 60000, ReceivedCents: 20000, ReceivableCents: 40000, ValidSalesCount: 1, DistinctBuyers: 1, AverageTicketCents: 60000, HasAverageTicket: true}, SalePage: billing.Page{Limit: 25, Items: []billing.SaleSummary{{ID: 3, ClientName: "Clara", ProfessionalName: "Dra. Bia", NetCents: 60000}}}}, []string{"Financeiro", "R$ 600,00", "R$ 200,00", "R$ 400,00", `hx-get="/sales/3/detail"`}},
		{"sale_detail", view{Clinic: "Clínica <A>", SaleDetail: true, Roles: identity.Roles{Finance: true}, Sale: billing.SaleDetail{ID: 3, ClientName: "Clara", ProfessionalName: "Dra. Bia", GrossCents: 60000, NetCents: 60000, Installments: []billing.Installment{{ID: 9, SequenceNo: 1, DueOn: "2026-12-20", AmountCents: 20000}}}}, []string{"Detalhe da venda", "R$ 600,00", `action="/installments/9/payments"`, `action="/sales/3/adjustments"`}},
		{"campaigns", view{Clinic: "Clínica <A>", Campaigns: true, CampaignYear: 2026, Roles: identity.Roles{Operator: true}, CampaignList: []campaigns.Campaign{{ID: 4, Name: "Recompra <script>", Objective: "repurchase", Status: "draft", StartsOn: "2026-04-01", EndsOn: "2026-04-30", Channel: "whatsapp"}}}, []string{"Campanhas", "Recompra &lt;script&gt;", `hx-get="/campaigns/new"`}},
		{"campaign_new", view{Clinic: "Clínica <A>", CampaignNew: true, Roles: identity.Roles{Operator: true}}, []string{"Nova campanha", `action="/campaigns"`}},
		{"campaign_detail", view{Clinic: "Clínica <A>", CampaignDetail: true, Roles: identity.Roles{Operator: true}, Campaign: campaigns.Campaign{ID: 4, Name: "Recompra", Status: "active", StartsOn: "2026-04-01", EndsOn: "2026-04-30", Channel: "whatsapp"}, CampaignTasks: []campaigns.Task{{ID: 8, ClientName: "Ana", Channel: "whatsapp", Status: "pending"}}}, []string{"Fila de contatos", `action="/contacts/8/open-whatsapp"`, `action="/contacts/8/mark-sent"`, `href="/campaigns/4/edit"`}},
		{"templates", view{Clinic: "Clínica <A>", Templates: true, Roles: identity.Roles{Operator: true}, MessageTemplates: []messaging.Template{{ID: 1, Title: "Retorno", Channel: "whatsapp", Version: 1, Body: "Oi, {nome}!"}}}, []string{"Modelos de mensagem", "Oi, {nome}!", `hx-get="/templates/new"`}},
		{"template_new", view{Clinic: "Clínica <A>", TemplateNew: true, Roles: identity.Roles{Operator: true}}, []string{"Novo modelo", `action="/templates"`, `data-insert-token="{nome}"`, `Nome da cliente`}},
		{"alerts", view{Clinic: "Clínica <A>", Alerts: true, AlertStatus: "open", OpenAlertCount: 2, Roles: identity.Roles{Operator: true}, AlertPage: alerts.Page{Items: []alerts.Alert{{ID: 5, RuleKey: "return_due", EntityType: "client", EntityID: 9, Reason: "Retorno vencido", Status: "open"}}}}, []string{"Central de alertas", `id="nav-alert-badge">2</span>`, `action="/alerts/5/snooze"`, `action="/alerts/5/resolve"`}},
		{"notifications", view{Clinic: "Clínica <A>", Notifications: true, Roles: identity.Roles{Operator: true}, OutboxJobs: []messaging.OutboxJob{{ID: 7, Subject: "Lembrete", Status: "unknown", Attempts: 1, MaxAttempts: 3}}}, []string{"E-mails e regras", `hx-get="/notifications/rules/new"`, `action="/outbox/7/resolve-unknown"`}},
		{"notification_rule_new", view{Clinic: "Clínica <A>", NotificationRuleNew: true, Roles: identity.Roles{Operator: true}}, []string{"Nova regra de notificação", `action="/notifications/rules"`}},
		{"dashboard", view{Clinic: "Clínica <A>", ClinicDashboard: true, Roles: identity.Roles{Operator: true}, DashboardSnap: dashboard.ClinicDashboard{Month: "2026-12", Freshness: dashboard.FreshnessFresh, TodayScheduled: 3, TodayAttended: 2}, DashboardFreshText: "Atualizado às 10:00"}, []string{"Dashboard da clínica", "Atualizado às 10:00", "3 / 2"}},
		{"admin_clinics", view{Admin: true, AdminClinics: true, Email: "admin@example.test", MFA: true, AdminClinicMonth: "2026-12", AdminClinicPage: dashboard.AdminClinicPage{Items: []dashboard.AdminClinicRow{{ID: 1, Name: "Clínica X", Active: true, MemberCount: 2, MonthlyAppointments: 10}}}}, []string{"Clínicas da plataforma", "Clínica X"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			render(w, 200, tc.data)
			s := w.Body.String()
			if w.Code != 200 || strings.Count(s, "<h1") != 1 || strings.Count(s, "<main") != 1 || strings.Count(s, `id="shell"`) != 1 {
				t.Fatal("incomplete layout")
			}
			for _, x := range tc.want {
				if !strings.Contains(s, x) {
					t.Errorf("missing %s", x)
				}
			}
			if tc.name == "account" && strings.Count(s, `name="password"`) != 1 {
				t.Error("password input without an available action")
			}
			if (tc.name == "templates" || tc.name == "template_new") && (strings.Contains(s, "Variáveis permitidas") || strings.Contains(s, "sem HTML")) {
				t.Error("templates UI must not expose raw technical variable/HTML notice")
			}
			_, workspace, _ := strings.Cut(s, `<main `)
			if (tc.name == "campaigns" || tc.name == "templates" || tc.name == "catalog" || tc.name == "notifications") && strings.Contains(workspace, `<details`) {
				t.Error("creation forms on listing pages must use modal routes instead of inline disclosure")
			}
		})
	}
}
