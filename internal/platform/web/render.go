package web

import (
	"bytes"
	"embed"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/appointments"
	"estetica/internal/billing"
	"estetica/internal/campaigns"
	"estetica/internal/care"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/payments"
	"estetica/internal/platform/fault"
)

//go:generate sass --style=compressed --no-source-map scss/ui.scss assets/ui.css

//go:embed assets/* templates
var files embed.FS
var tmpl = template.Must(template.New("layout.html").Funcs(template.FuncMap{
	"monthBR": func(value string) string {
		month, err := time.Parse("2006-01", value)
		if err != nil {
			return value
		}
		return month.Format("01/2006")
	},
	"dateBR": func(value string) string {
		date, err := time.Parse(time.DateOnly, value)
		if err != nil {
			return value
		}
		return date.Format("02/01/2006")
	},
	"nameInitials":       nameInitials,
	"intakeRows":         intakeRows,
	"blankIntake":        func(n int) intakeRow { return intakeRow{Position: n, Blank: true} },
	"nextPosition":       func(n int) int { return n + 1 },
	"stateLabel":         stateLabel,
	"alertTypeLabel":     alertTypeLabel,
	"systemAlertRules":   systemAlertRules,
	"alertStatusLabel":   alertStatusLabel,
	"alertActionHref":    alertActionHref,
	"alertActionLabel":   alertActionLabel,
	"alertMeta":          alertMeta,
	"outboxStatusLabel":  outboxStatusLabel,
	"outboxErrorLabel":   outboxErrorLabel,
	"saleStatusLabel":    saleStatusLabel,
	"paymentStatusLabel": paymentStatusLabel,
	"paymentStatusState": paymentStatusState,
	"paymentMethodLabel": paymentMethodLabel,
	"chargeStatusLabel":  chargeStatusLabel,
	"chargeStatusState":  chargeStatusState,
	"providerLabel":      providerLabel,
	"ratePercentLabel": func(bps int) string {
		if bps%100 == 0 {
			return strconv.Itoa(bps/100) + "%"
		}
		return strconv.Itoa(bps/100) + "," + strings.Repeat("0", 2-len(strconv.Itoa(bps%100))) + strconv.Itoa(bps%100) + "%"
	},
	"absInt": func(n int) int {
		if n < 0 {
			return -n
		}
		return n
	},
	"clientAdvFilterCount": clientAdvFilterCount,
	"clientActivityLabel":  clientActivityLabel,
	"clientContactLabel":   clientContactLabel,
	"appointmentEditable":  appointments.CanEditDetails,
	"moneyBRL":             catalog.FormatMoneyBRL,
	"pct": func(part, total int64) int {
		if total <= 0 || part <= 0 {
			return 0
		}
		v := int((part * 100) / total)
		if v > 100 {
			return 100
		}
		return v
	},
	"dict": func(pairs ...any) map[string]any {
		m := make(map[string]any, len(pairs)/2)
		for i := 0; i+1 < len(pairs); i += 2 {
			if k, ok := pairs[i].(string); ok {
				m[k] = pairs[i+1]
			}
		}
		return m
	},
}).ParseFS(files, "templates/layout.html", "templates/components/*.html", "templates/pages/*.html", "templates/fragments/*.html"))

type view struct {
	CarePhotos                                 bool
	Care                                       *care.Page
	CareEnabled                                bool
	CareQuestionnaires                         bool
	CareQuestionnaireEdit                      *care.QuestionnaireSummary
	QuestionnaireList                          []care.QuestionnaireSummary
	QuestionnairePresets                       []care.Preset
	CreatedInvite                              *CreatedInviteView
	PublicIntake                               *PublicIntakeView
	Signing                                    care.Document
	Mail, Verified, Recover                    bool
	Google, MFA, Linked, Ready, Challenge      bool
	Secret                                     string
	Continue                                   string
	Codes                                      []string
	ClinicID                                   int64
	Clinic, Email, Error, Notice               string
	Account, Team, TeamNew, TeamRolesPage      bool
	Admin, AdminFinance                        bool
	TeamCount                                  int
	TeamFilteredCount                          int
	TeamHasFilter                              bool
	TeamQuery, TeamRole, TeamStatus            string
	Standalone                                 bool
	TeamFormRoles                              identity.Roles
	TeamFormEmail                              string
	TeamEmailError                             string
	TeamPasswordError                          string
	TeamRolesError                             string
	TeamTarget                                 identity.Member
	AdminClinics, ClinicDashboard              bool
	Catalog, CatalogProfNew, CatalogItemNew    bool
	CatalogShowItems                           bool
	CatalogShowSupplies                        bool
	CatalogArchived                            bool
	CatalogMutation                            *catalogMutationView
	Clients, ClientNew, ClientDetail           bool
	AppointmentNew, AppointmentDetail          bool
	AppointmentEdit                            *appointmentEditView
	AppointmentSection                         string
	Billing, SaleNew, SaleDetail               bool
	Campaigns, CampaignNew, CampaignDetail     bool
	CampaignAction                             string
	CampaignReturn                             string
	Templates, TemplateNew                     bool
	TemplateEditing, TemplateViewing           bool
	MessageTemplate                            messaging.Template
	Alerts, Notifications, NotificationRuleNew bool
	ClientSearchPOST                           bool
	HasClinic                                  bool
	Roles                                      identity.Roles
	Clinics                                    []identity.ClinicMembership
	Members                                    []identity.Member
	Professionals                              []catalog.Professional
	CatalogItems                               []catalog.Item
	ClientPage                                 clients.Page
	ClientFilter                               clients.Filter
	ClientTracking                             clients.TrackingPage
	ClientTrackingFilter                       clients.TrackingFilter
	ClientTrackingRows                         []ClientTrackingRowView
	Client                                     clients.Detail
	ClientForm                                 clients.Input
	ClientAction                               string
	ClientActionQuery                          string
	ClientReturnURL                            string
	ClientReturnFragment                       string
	ClientFromList                             bool
	AppointmentDialog                          bool
	ClientNameError                            string
	ClientSection                              string
	ClientSections                             []clientSection
	ClientTimeline                             timelineView
	ClientSheet                                bool
	ClientPackages                             []billing.Entitlement
	NextVisit                                  AgendaRow
	ClientOverview                             billing.ClientOverview
	ReturnPending                              bool
	ClientAppointments                         []AgendaRow
	ClientSales                                []billing.SaleSummary
	Duplicates                                 []clients.Summary
	AgendaDate                                 string
	AgendaToday                                string
	AgendaPrevDate                             string
	AgendaNextDate                             string
	AgendaHeading                              string
	AgendaView                                 string
	AgendaProfID                               int64
	AgendaItems                                []AgendaRow
	AgendaTotal                                int
	AgendaAttended                             int
	AgendaCompleted                            int
	AgendaDay                                  AgendaDayTimeline
	AgendaWeek                                 AgendaWeekTimeline
	AgendaCanOperate                           bool
	ClientPicker                               clients.Page
	ClientSearch                               string
	AgendaClients                              []clients.Summary
	Appointment                                AppointmentView
	AppointmentForm                            AppointmentFormView
	AppointmentEvents                          []EventRow
	AllowedTransitions                         []string
	BillingIndicators                          billing.Indicators
	BillingPreviousMonth, BillingCurrentMonth  string
	BillingSalesTrend, BillingReceivedTrend    string
	SalePage                                   billing.Page
	SaleFilter                                 billing.Filter
	Sale                                       billing.SaleDetail
	SaleForm                                   SaleFormView
	PaidDepositCents                           int64
	SaleIdempotencyKey                         string
	AdjustIdempotencyKey                       string
	PaymentIdempotencyKeys                     map[int64]string
	PackageIdempotencyKeys                     map[int64]string
	ChargeIdempotencyKeys                      map[int64]string
	DepositIdempotencyKey                      string
	PaymentSettings                            bool
	PaymentKeyReady                            bool
	PaymentAllowFake                           bool
	OnlinePayConfigured                        bool
	OnlinePayCardEnabled                       bool
	PaymentProvider                            payments.ProviderConfig
	PaymentReturn                              *payments.PublicChargeStatus
	FakeCheckout                               *FakeCheckoutView
	InstallmentCharges                         map[int64]ChargeView
	DepositCharges                             []ChargeView
	CampaignYear                               int
	CampaignList                               []campaigns.Campaign
	Campaign                                   campaigns.Campaign
	CampaignOccurrences                        []campaigns.Occurrence
	CampaignEligible                           []campaigns.EligibleClient
	CampaignEligibleTotal                      int
	CampaignTasks                              []campaigns.Task
	CampaignTaskPage                           campaigns.TaskPage
	CampaignResults                            campaigns.Results
	CampaignTransitions                        []string
	MessageTemplates                           []messaging.Template
	WhatsAppPreview                            *WhatsAppPreview
	OpenAlertCount                             int
	OpenAlertCountUnknown                      bool
	AlertPage                                  alerts.Page
	AlertStatus                                string
	AlertRule                                  string
	AlertTimezone                              string
	NotificationRules                          []messaging.NotificationRule
	NotificationRuleForm                       messaging.NotificationRule
	NotificationCurrentTemplateMissing         bool
	OutboxJobs                                 []messaging.OutboxJob
	BookingSettings                            bool
	BookingForm                                *BookingSettingsFormView
	PublicBooking                              *PublicBookingView
	PostCareSettings                           appointments.PostCareSettings
	PostCareTasks                              []PostCareTaskView
	AppointmentPostCare                        []PostCareTaskView
	Proposals                                  bool
	ProposalNew                                bool
	ProposalStatus                             string
	ProposalList                               []ProposalView
	ProposalDetail                             *ProposalDetailView
	ProposalValidDefault                       string
	PublicProposal                             *billing.PublicProposal
	PublicProposalToken                        string
	Commissions                                bool
	CommissionReport                           *billing.CommissionReport
	CommissionRules                            []billing.CommissionRule
	CommissionClosings                         []billing.CommissionClosing
	SupplyItems                                []catalog.SupplyItem
	AvailableSupplyLots                        []catalog.SupplyLot
	SupplyMovements                            []catalog.SupplyMovement
	AppointmentSupplies                        []catalog.SupplyMovement
	SupplyIdempotencyKey                       string
	DashboardBalanceAsOf                       string
	DashboardSnap                              dashboard.ClinicDashboard
	DashboardFreshText                         string
	DashboardUpcoming                          []UpcomingRowView
	DashboardPoll                              bool
	DashboardRefreshURL                        string
	DashboardRetryURL                          string
	DashboardPollAttempt                       int
	DashboardTimedOut                          bool
	AdminSnap                                  dashboard.AdminDashboard
	AdminClinicPage                            dashboard.AdminClinicPage
	AdminClinicMonth                           string
	Demo                                       bool
	DevComponents                              bool
	DevProposal                                string
	Rows                                       [][4]string
}

// PageTitle resolves the localized page title without fragile chained conditionals in templates.
func (v view) PageTitle() string {
	if v.Care != nil {
		return "Atendimento"
	}
	if v.CareQuestionnaires || v.CareQuestionnaireEdit != nil {
		return "Modelos de anamnese"
	}
	switch {
	case v.DevProposal != "":
		return "Proposta visual"
	case v.DevComponents:
		return "Componentes"
	case v.AdminClinics:
		return "Clínicas da plataforma"
	case v.Admin:
		return "Administração da plataforma"
	case v.ClinicDashboard:
		return "Dashboard"
	case v.TeamNew:
		return "Adicionar membro"
	case v.TeamRolesPage:
		return "Editar permissões"
	case v.Team:
		return "Equipe"
	case v.CatalogProfNew:
		return "Nova profissional"
	case v.CatalogItemNew:
		return "Novo item"
	case v.CatalogMutation != nil:
		return v.CatalogMutation.Title
	case v.Catalog && v.CatalogShowSupplies:
		return "Estoque de insumos"
	case v.Catalog && v.CatalogShowItems:
		return "Catálogo de itens"
	case v.Catalog:
		return "Catálogo"
	case v.ClientNew:
		return "Cadastrar cliente"
	case v.ClientDetail:
		return "Ficha do cliente"
	case v.Clients:
		return "Clientes"
	case v.AppointmentNew:
		return "Novo agendamento"
	case v.AppointmentEdit != nil:
		return "Editar agendamento"
	case v.BookingSettings:
		return "Agendamento online"
	case v.AppointmentDetail:
		return "Atendimento"
	case v.SaleNew:
		return "Registrar venda"
	case v.SaleDetail:
		return "Detalhe da venda"
	case v.PaymentSettings:
		return "Pagamentos online"
	case v.PaymentReturn != nil:
		return "Status do pagamento"
	case v.FakeCheckout != nil:
		return "Checkout simulado"
	case v.Proposals || v.ProposalNew || v.ProposalDetail != nil:
		return "Orçamentos"
	case v.Commissions:
		return "Comissões"
	case v.Billing:
		return "Financeiro"
	case v.CampaignNew:
		return "Nova campanha"
	case v.CampaignAction == "edit":
		return "Editar campanha"
	case v.CampaignAction == "delete":
		return "Excluir campanha"
	case v.CampaignAction == "discard":
		return "Descartar rascunho"
	case v.CampaignDetail:
		return "Campanha"
	case v.Campaigns:
		return "Campanhas"
	case v.TemplateNew:
		return "Novo modelo"
	case v.Templates:
		return "Modelos"
	case v.Alerts:
		return "Alertas"
	case v.NotificationRuleNew && v.NotificationRuleForm.ID > 0:
		return "Editar regra de notificação"
	case v.NotificationRuleNew:
		return "Nova regra"
	case v.Notifications:
		return "E-mails"
	case v.Account:
		return "Minha conta"
	case v.Clinic != "":
		return "Agenda"
	default:
		return "Acesso"
	}
}

// ActiveSection identifies the highlighted sidebar destination.
func (v view) ActiveSection() string {
	if v.Care != nil || v.CareQuestionnaires || v.CareQuestionnaireEdit != nil {
		return "clients"
	}
	switch {
	case v.DevComponents || v.DevProposal != "":
		return ""
	case v.AdminClinics:
		return "admin-clinics"
	case v.Admin:
		return "admin"
	case v.ClinicDashboard:
		return "dashboard"
	case v.Team || v.TeamNew || v.TeamRolesPage:
		return "team"
	case v.Catalog || v.CatalogProfNew || v.CatalogItemNew || v.CatalogMutation != nil:
		return "catalog"
	case v.Clients || v.ClientNew || v.ClientDetail:
		return "clients"
	case v.Billing || v.SaleNew || v.SaleDetail || v.PaymentSettings || v.Proposals || v.ProposalNew || v.ProposalDetail != nil || v.Commissions:
		return "billing"
	case v.BookingSettings:
		return "agenda"
	case v.Campaigns || v.CampaignNew || v.CampaignDetail || v.CampaignAction != "":
		return "campaigns"
	case v.Templates || v.TemplateNew:
		return "templates"
	case v.Alerts || v.Notifications || v.NotificationRuleNew:
		return "alerts"
	case v.Account:
		return "account"
	case v.Clinic != "":
		return "agenda"
	default:
		return ""
	}
}

func render(w http.ResponseWriter, status int, v view) {
	v.Standalone = true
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

type intakeRow struct {
	Position int
	Blank    bool
	care.Intake
}

func intakeRows(items []care.Intake) []intakeRow {
	rows := make([]intakeRow, max(1, len(items)))
	for i := range rows {
		rows[i].Position = i + 1
		if i < len(items) {
			rows[i].Intake = items[i]
		}
	}
	return rows
}
