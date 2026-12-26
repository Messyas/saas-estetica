package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/appointments"
	"estetica/internal/billing"
	"estetica/internal/campaigns"
	"estetica/internal/care"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/payments"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
	"estetica/internal/platform/paygateway/asaas"
	"estetica/internal/platform/paygateway/fake"
	"estetica/internal/platform/paygateway/infinitepay"
	"estetica/internal/platform/paygateway/pixstatic"
)

type app struct {
	mediaSlots   chan struct{}
	care         care.Store
	db           *sql.DB
	store        identity.Store
	catalog      catalog.Store
	clients      clients.Store
	appointments appointments.Store
	billing      billing.Store
	payments     payments.Store
	fakeGateway  *fake.Gateway
	campaigns    campaigns.Store
	messaging    messaging.Store
	alerts       alerts.Store
	pager        pagination.Codec
	secure       bool
	slots        chan bool
	logger       *slog.Logger
}

func cursorKey() []byte {
	if raw := os.Getenv("MFA_KEY"); raw != "" {
		sum := sha256.Sum256([]byte("pagination:" + raw))
		return sum[:]
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic("cursorKey: crypto/rand failed: " + err.Error())
	}
	return k
}

func New(db *sql.DB, log *slog.Logger, secure bool) http.Handler {
	appURL := os.Getenv("APP_URL")
	if appURL == "" {
		appURL = "http://localhost:8080"
	}
	allowFake := os.Getenv("APP_ENV") == "local"
	var fakeGW *fake.Gateway
	gateways := map[string]payments.Gateway{
		payments.ProviderInfinitePay: infinitepay.NewClient("", nil),
		payments.ProviderAsaas:       asaas.NewClient("", "", nil),
		payments.ProviderPixStatic:   pixstatic.NewGateway(),
	}
	if allowFake {
		fakeGW = fake.NewGateway(appURL)
		gateways[payments.ProviderFake] = fakeGW
	}
	var payKey []byte
	if k, err := payments.ParseKey(os.Getenv("PAYMENTS_KEY")); err == nil {
		payKey = k
	}
	apptStore := appointments.NewStore(db, time.Now)
	billStore := billing.NewStore(db, time.Now)
	a := app{
		mediaSlots:   make(chan struct{}, 2),
		db:           db,
		store:        identity.NewStore(db),
		catalog:      catalog.NewStore(db),
		clients:      clients.NewStore(db),
		appointments: apptStore,
		billing:      billStore,
		payments: payments.NewStore(payments.Config{
			DB:           db,
			Billing:      billStore,
			Appointments: apptStore,
			Key:          payKey,
			Gateways:     gateways,
			AppURL:       appURL,
			AllowFake:    allowFake,
			Now:          time.Now,
		}),
		fakeGateway: fakeGW,
		campaigns:   campaigns.NewStore(db, time.Now),
		messaging:   messaging.NewStore(db, time.Now),
		alerts:      alerts.NewStore(db, time.Now),
		pager:       pagination.NewCodec(cursorKey(), time.Now),
		secure:      secure,
		slots:       make(chan bool, 4),
		logger:      log,
	}
	m := http.NewServeMux()
	careMembers := ""
	if os.Getenv("APP_ENV") == "local" {
		careMembers = os.Getenv("CARE_LOCAL_MEMBERS")
	}
	a.care = care.Store{DB: db, Members: careMembers}
	m.HandleFunc("GET /clients/{id}/care", a.carePage)
	m.HandleFunc("POST /clients/{id}/care", a.carePage)
	m.HandleFunc("POST /clients/{id}/care/invites", a.careInviteCreate)
	m.HandleFunc("POST /clients/{id}/care/invites/{invite_id}/cancel", a.careInviteCancel)
	m.HandleFunc("GET /clients/{id}/care/invites/{invite_id}/pdf", a.careInvitePDF)
	m.HandleFunc("POST /clients/{id}/care/bodymap", a.careBodyMapSave)
	m.HandleFunc("GET /clients/{id}/care/media/{asset}", a.carePage)
	m.HandleFunc("GET /intake/{token}", a.publicIntakePage)
	m.HandleFunc("POST /intake/{token}", a.publicIntakePage)
	m.HandleFunc("GET /signing", a.signing)
	m.HandleFunc("POST /signing", a.signing)
	m.HandleFunc("GET /care/questionnaires", a.careQuestionnairesPage)
	m.HandleFunc("POST /care/questionnaires/preset", a.careQuestionnairesInstallPreset)
	m.HandleFunc("GET /care/questionnaires/editor", a.careQuestionnairesEditor)
	m.HandleFunc("POST /care/questionnaires", a.careQuestionnairesPublish)
	for _, name := range []string{"ui.css", "proposals.css", "theme.js", "ui.js", "htmx.min.js", "js/dialog.js", "js/combobox.js", "js/dashboard.js", "js/command.js", "js/care.js", "js/playground.js", "js/agenda.js", "js/temporal-picker.js"} {
		asset := name
		content, err := files.ReadFile("assets/" + asset)
		var etag string
		if err != nil {
			log.Error("static_asset_unavailable", "asset", asset, "error", err)
		} else {
			digest := sha256.Sum256(content)
			etag = fmt.Sprintf("\"%x\"", digest)
		}
		m.HandleFunc("GET /assets/"+asset, func(w http.ResponseWriter, r *http.Request) {
			if etag != "" {
				w.Header().Set("ETag", etag)
			}
			if len(asset) > 3 && asset[len(asset)-3:] == ".js" {
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			}
			http.ServeFileFS(w, r, files, "assets/"+asset)
		})
	}
	m.HandleFunc("GET /_dev/components", func(w http.ResponseWriter, r *http.Request) {
		if os.Getenv("APP_ENV") != "local" {
			reject(w, fault.CodeResourceNotFound, "dev.components", http.StatusNotFound)
			return
		}
		render(w, http.StatusOK, view{DevComponents: true, Clinic: "Estúdio Demo"})
	})
	m.HandleFunc("GET /_dev/proposals/{variant}", func(w http.ResponseWriter, r *http.Request) {
		if os.Getenv("APP_ENV") != "local" {
			reject(w, fault.CodeResourceNotFound, "dev.proposals", http.StatusNotFound)
			return
		}
		variant := r.PathValue("variant")
		if variant != "a" && variant != "b" && variant != "c" {
			reject(w, fault.CodeResourceNotFound, "dev.proposals", http.StatusNotFound)
			return
		}
		render(w, http.StatusOK, view{DevProposal: variant, Clinic: "Estúdio Aurora Estética"})
	})
	m.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, c := context.WithTimeout(r.Context(), 2*time.Second)
		defer c()
		if err := db.PingContext(ctx); err != nil {
			unavailable(w, fault.CodeDatabaseUnavailable, "database.ping", err)
			return
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		render(w, 200, view{Mail: mailbox() != "", Google: googleConfig() != nil})
	})
	m.HandleFunc("POST /login", a.login)
	m.HandleFunc("POST /logout", a.logout)
	m.HandleFunc("GET /{$}", a.panel)
	m.HandleFunc("GET /dashboard", a.clinicDashboard)
	m.HandleFunc("GET /dashboard/summary", a.clinicDashboardSummary)
	m.HandleFunc("GET /account", a.panel)
	m.HandleFunc("POST /account/clinic", a.switchClinic)
	m.HandleFunc("GET /team", a.team)
	m.HandleFunc("POST /team/search", a.team)
	m.HandleFunc("GET /team/new", a.teamNewPage)
	m.HandleFunc("POST /team", a.teamCreate)
	m.HandleFunc("GET /team/{id}/roles", a.teamRolesPage)
	m.HandleFunc("POST /team/{id}/roles", a.teamRoles)
	m.HandleFunc("POST /team/{id}/disable", a.teamDisable)
	m.HandleFunc("POST /team/{id}/enable", a.teamEnable)
	m.HandleFunc("GET /catalog", a.catalogPage)
	m.HandleFunc("GET /catalog/professionals", a.catalogPage)
	m.HandleFunc("GET /catalog/items", a.catalogPage)
	m.HandleFunc("GET /catalog/supplies", a.catalogSuppliesPage)
	m.HandleFunc("POST /catalog/supplies", a.catalogSupplyCreate)
	m.HandleFunc("POST /catalog/supplies/{id}/toggle", a.catalogSupplyToggle)
	m.HandleFunc("POST /catalog/supplies/{id}/lots", a.catalogSupplyLotAdd)
	m.HandleFunc("POST /catalog/supplies/consume", a.catalogSupplyConsume)
	m.HandleFunc("GET /catalog/{collection}/{id}/{catalogAction}", a.catalogRecord)
	m.HandleFunc("POST /catalog/{collection}/{id}/edit", a.catalogRecord)
	m.HandleFunc("GET /catalog/professionals/new", a.catalogProfessionalNewPage)
	m.HandleFunc("POST /catalog/professionals", a.catalogCreateProfessional)
	m.HandleFunc("POST /catalog/professionals/{id}/toggle", a.catalogToggleProfessional)
	m.HandleFunc("GET /catalog/items/new", a.catalogItemNewPage)
	m.HandleFunc("POST /catalog/items", a.catalogCreateItem)
	m.HandleFunc("POST /catalog/items/{id}/toggle", a.catalogToggleItem)
	m.HandleFunc("GET /clients", a.clientsList)
	m.HandleFunc("POST /clients/search", a.clientsSearch)
	m.HandleFunc("GET /clients/lookup", a.clientsLookup)
	m.HandleFunc("POST /clients/lookup", a.clientsLookup)
	m.HandleFunc("GET /clients/new", a.clientNewPage)
	m.HandleFunc("POST /clients", a.clientsCreate)
	m.HandleFunc("GET /clients/{id}", a.clientDetailPage)
	m.HandleFunc("GET /clients/{id}/detail", a.clientDetailFragment)
	m.HandleFunc("GET /clients/{id}/edit", a.clientEdit)
	m.HandleFunc("GET /clients/{id}/archive", a.clientArchive)
	m.HandleFunc("GET /clients/{id}/restore", a.clientRestore)
	m.HandleFunc("POST /clients/{id}/edit", a.clientEdit)
	m.HandleFunc("POST /clients/{id}/archive", a.clientArchive)
	m.HandleFunc("POST /clients/{id}/restore", a.clientRestore)
	m.HandleFunc("GET /appointments", a.agendaPage)
	m.HandleFunc("GET /settings/booking", a.bookingSettingsPage)
	m.HandleFunc("POST /settings/booking", a.bookingSettingsSave)
	m.HandleFunc("POST /settings/postcare", a.postCareSettingsSave)
	m.HandleFunc("POST /postcare/{id}/{action}", a.postCareTaskAction)
	m.HandleFunc("GET /book/{slug}", a.publicBookingPage)
	m.HandleFunc("GET /book/{slug}/slots", a.publicBookingSlots)
	m.HandleFunc("POST /book/{slug}", a.publicBookingSubmit)
	m.HandleFunc("GET /appointments/new", a.appointmentNewPage)
	m.HandleFunc("POST /appointments/new", a.appointmentNewPage)
	m.HandleFunc("POST /appointments", a.appointmentBook)
	m.HandleFunc("GET /appointments/{id}", a.appointmentDetailPage)
	m.HandleFunc("GET /appointments/{id}/detail", a.appointmentDetailFragment)
	m.HandleFunc("GET /appointments/{id}/edit", a.appointmentEdit)
	m.HandleFunc("POST /appointments/{id}/edit", a.appointmentEdit)
	m.HandleFunc("POST /appointments/{id}/transition", a.appointmentTransition)
	m.HandleFunc("POST /appointments/{id}/reschedule", a.appointmentReschedule)
	m.HandleFunc("POST /appointments/{id}/supplies/consume", a.appointmentSupplyConsume)
	m.HandleFunc("GET /billing", a.billingPage)
	m.HandleFunc("GET /proposals", a.proposalsPage)
	m.HandleFunc("GET /proposals/new", a.proposalNewPage)
	m.HandleFunc("POST /proposals/new", a.proposalNewPage)
	m.HandleFunc("POST /proposals", a.proposalCreate)
	m.HandleFunc("GET /proposals/p/{token}", a.publicProposalPage)
	m.HandleFunc("POST /proposals/p/{token}/approve", a.publicProposalApprove)
	m.HandleFunc("GET /proposals/{id}", a.proposalDetailPage)
	m.HandleFunc("POST /proposals/{id}/cancel", a.proposalCancel)
	m.HandleFunc("POST /proposals/{id}/convert", a.proposalConvert)
	m.HandleFunc("GET /commissions", a.commissionsPage)
	m.HandleFunc("POST /commissions/rules", a.commissionRuleUpsert)
	m.HandleFunc("POST /commissions/rules/{id}/delete", a.commissionRuleDelete)
	m.HandleFunc("POST /commissions/close", a.commissionMonthClose)
	m.HandleFunc("POST /commissions/closings/{id}/paid", a.commissionClosingPaid)
	m.HandleFunc("GET /sales/new", a.saleNewPage)
	m.HandleFunc("POST /sales/new", a.saleNewPage)
	m.HandleFunc("POST /sales", a.saleCreate)
	m.HandleFunc("GET /sales/{id}", a.saleDetailPage)
	m.HandleFunc("GET /sales/{id}/detail", a.saleDetailFragment)
	m.HandleFunc("POST /installments/{id}/payments", a.installmentPay)
	m.HandleFunc("POST /installments/{id}/charges", a.installmentChargeCreate)
	m.HandleFunc("POST /appointments/{id}/charges", a.appointmentDepositChargeCreate)
	m.HandleFunc("POST /charges/{id}/check", a.chargeCheck)
	m.HandleFunc("POST /charges/{id}/cancel", a.chargeCancel)
	m.HandleFunc("GET /settings/payments", a.paymentSettingsPage)
	m.HandleFunc("POST /settings/payments", a.paymentSettingsSave)
	m.HandleFunc("POST /webhooks/payments/{provider}/{id}/{token}", a.paymentWebhook)
	m.HandleFunc("GET /payments/return/{id}", a.paymentReturnPage)
	m.HandleFunc("GET /payments/charges/{id}/qr.png", a.chargeQRCodePNG)
	m.HandleFunc("GET /dev/fake-checkout/{order_nsu}", a.fakeCheckoutPage)
	m.HandleFunc("POST /dev/fake-checkout/{order_nsu}", a.fakeCheckoutPage)
	m.HandleFunc("POST /sales/{id}/adjustments", a.saleAdjust)
	m.HandleFunc("POST /packages/{id}/consume", a.packageConsume)
	m.HandleFunc("GET /campaigns", a.campaignsPage)
	m.HandleFunc("GET /campaigns/new", a.campaignNewPage)
	m.HandleFunc("POST /campaigns", a.campaignCreate)
	m.HandleFunc("GET /campaigns/{id}", a.campaignDetailPage)
	m.HandleFunc("GET /campaigns/{id}/edit", a.campaignActionPage)
	m.HandleFunc("GET /campaigns/{id}/discard", a.campaignActionPage)
	m.HandleFunc("POST /campaigns/{id}/discard", a.campaignDiscard)
	m.HandleFunc("GET /campaigns/{id}/delete", a.campaignActionPage)
	m.HandleFunc("POST /campaigns/{id}/delete", a.campaignDelete)
	m.HandleFunc("POST /campaigns/{id}/edit", a.campaignEdit)
	m.HandleFunc("POST /campaigns/{id}/transition", a.campaignTransition)
	m.HandleFunc("POST /campaigns/{id}/duplicate", a.campaignDuplicate)
	m.HandleFunc("POST /campaigns/{id}/materialize", a.campaignMaterialize)
	m.HandleFunc("GET /templates", a.templatesPage)
	m.HandleFunc("GET /templates/new", a.templateNewPage)
	m.HandleFunc("POST /templates", a.templateCreate)
	m.HandleFunc("GET /templates/{id}/detail", a.templateDetail)
	m.HandleFunc("GET /templates/{id}/edit", a.templateDetail)
	m.HandleFunc("POST /templates/{id}/delete", a.templateDelete)
	m.HandleFunc("POST /templates/{id}/edit", a.templateEdit)
	m.HandleFunc("POST /contacts/{task_id}/open-whatsapp", a.contactOpenWhatsApp)
	m.HandleFunc("POST /contacts/{task_id}/mark-sent", a.contactMarkSent)
	m.HandleFunc("GET /alerts", a.alertsPage)
	m.HandleFunc("POST /alerts/{id}/snooze", a.alertSnooze)
	m.HandleFunc("POST /alerts/{id}/resolve", a.alertResolve)
	m.HandleFunc("POST /alerts/{id}/delete", a.alertDelete)
	m.HandleFunc("GET /notifications", a.notificationsPage)
	m.HandleFunc("GET /notifications/rules/new", a.notificationRuleNewPage)
	m.HandleFunc("POST /notifications/rules", a.notificationRuleUpsert)
	m.HandleFunc("GET /notifications/rules/{id}/edit", a.notificationRuleRecord)
	m.HandleFunc("POST /notifications/rules/{id}/{action}", a.notificationRuleRecord)
	m.HandleFunc("POST /outbox/{id}/resolve-unknown", a.outboxResolveUnknown)
	m.HandleFunc("GET /admin/dashboard", a.adminDashboard)
	m.HandleFunc("GET /admin/dashboard/summary", a.adminDashboardSummary)
	m.HandleFunc("GET /admin/clinics", a.adminClinicsPage)
	m.HandleFunc("GET /second-factor", func(w http.ResponseWriter, r *http.Request) { render(w, 200, view{Challenge: true}) })
	m.HandleFunc("POST /second-factor", a.security)
	m.HandleFunc("POST /security/{action}", a.security)
	for _, route := range []string{"GET /recover", "POST /recover", "POST /recover/confirm", "POST /email/send", "POST /email/confirm"} {
		m.HandleFunc(route, a.mail)
	}
	m.HandleFunc("GET /google", func(w http.ResponseWriter, r *http.Request) { a.googleStart(w, r, nil) })
	m.HandleFunc("GET /google/callback", a.googleFinish)
	return protect(m, log)
}
