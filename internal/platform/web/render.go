package web

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"

	"estetica/internal/alerts"
	"estetica/internal/billing"
	"estetica/internal/campaigns"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/platform/fault"
)

//go:generate sass --style=compressed --no-source-map scss/ui.scss assets/ui.css

//go:embed assets/* templates
var files embed.FS
var tmpl = template.Must(template.New("layout.html").Funcs(template.FuncMap{
	"stateLabel": stateLabel,
	"moneyBRL":   catalog.FormatMoneyBRL,
}).ParseFS(files, "templates/layout.html", "templates/components/*.html", "templates/pages/*.html"))

type view struct {
	Mail, Verified, Recover               bool
	Google, MFA, Linked, Ready, Challenge bool
	Secret                                string
	Continue                              string
	Codes                                 []string
	ClinicID                              int64
	Clinic, Email, Error, Notice          string
	Account, Team, Admin, AdminFinance    bool
	AdminClinics, ClinicDashboard         bool
	Catalog, Clients, ClientDetail        bool
	AppointmentDetail                     bool
	Billing, SaleDetail                   bool
	Campaigns, CampaignDetail, Templates  bool
	Alerts, Notifications                 bool
	ClientSearchPOST                      bool
	HasClinic                             bool
	Roles                                 identity.Roles
	Clinics                               []identity.ClinicMembership
	Members                               []identity.Member
	Professionals                         []catalog.Professional
	CatalogItems                          []catalog.Item
	ClientPage                            clients.Page
	ClientFilter                          clients.Filter
	ClientTracking                        clients.TrackingPage
	ClientTrackingFilter                  clients.TrackingFilter
	ClientTrackingRows                    []ClientTrackingRowView
	Client                                clients.Detail
	ClientAppointments                    []AgendaRow
	ClientSales                           []billing.SaleSummary
	Duplicates                            []clients.Summary
	AgendaDate                            string
	AgendaView                            string
	AgendaProfID                          int64
	AgendaItems                           []AgendaRow
	AgendaTotal                           int
	AgendaAttended                        int
	AgendaCompleted                       int
	AgendaClients                         []clients.Summary
	Appointment                           AppointmentView
	AppointmentEvents                     []EventRow
	AllowedTransitions                    []string
	BillingIndicators                     billing.Indicators
	SalePage                              billing.Page
	SaleFilter                            billing.Filter
	Sale                                  billing.SaleDetail
	SaleIdempotencyKey                    string
	AdjustIdempotencyKey                  string
	PaymentIdempotencyKeys                map[int64]string
	CampaignYear                          int
	CampaignList                          []campaigns.Campaign
	Campaign                              campaigns.Campaign
	CampaignOccurrences                   []campaigns.Occurrence
	CampaignEligible                      []campaigns.EligibleClient
	CampaignTasks                         []campaigns.Task
	CampaignResults                       campaigns.Results
	CampaignTransitions                   []string
	MessageTemplates                      []messaging.Template
	WhatsAppPreview                       *WhatsAppPreview
	OpenAlertCount                        int
	OpenAlertCountUnknown                 bool
	AlertPage                             alerts.Page
	AlertStatus                           string
	AlertRule                             string
	NotificationRules                     []messaging.NotificationRule
	OutboxJobs                            []messaging.OutboxJob
	DashboardSnap                         dashboard.ClinicDashboard
	DashboardFreshText                    string
	DashboardUpcoming                     []UpcomingRowView
	AdminSnap                             dashboard.AdminDashboard
	AdminClinicPage                       dashboard.AdminClinicPage
	AdminClinicMonth                      string
	Demo                                  bool
	Rows                                  [][4]string
}

func render(w http.ResponseWriter, status int, v view) {
	renderFragment(w, status, "layout.html", v)
}

func renderFragment(w http.ResponseWriter, status int, name string, v view) {
	var b bytes.Buffer
	if err := tmpl.ExecuteTemplate(&b, name, v); err != nil {
		unavailable(w, fault.CodeTemplateRenderFailed, "html.render", err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(b.Bytes()); err != nil {
		report(w, fault.New(fault.CodeResponseWriteFailed, "html.write", 503, err))
	}
}
