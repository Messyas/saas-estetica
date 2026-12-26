package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/payments"
	"estetica/internal/platform/fault"
	qrcode "github.com/skip2/go-qrcode"
)

// ChargeView adapts payments.Charge for template rendering without exposing internal tokens.
type ChargeView struct {
	ID            int64
	InstallmentID int64
	AppointmentID int64
	SaleID        int64
	Provider      string
	Status        string
	AmountCents   int64
	CaptureMethod string
	CheckoutURL   string
	PixEMV        string
	QRCodeURL     string
	WhatsAppURL   string
	ExpiresLabel  string
	PaidLabel     string
}

// FakeCheckoutView backs the local-only simulator page.
type FakeCheckoutView struct {
	ClinicName  string
	OrderNSU    string
	Description string
	AmountCents int64
	Status      string
}

func chargeStatusLabel(status string) string {
	switch status {
	case payments.StatusPending:
		return "Aguardando pagamento"
	case payments.StatusPaid:
		return "Pago online"
	case payments.StatusExpired:
		return "Expirado"
	case payments.StatusCancelled:
		return "Cancelado"
	case payments.StatusConflict:
		return "Conferir baixa"
	case payments.StatusFailed:
		return "Falhou"
	default:
		return status
	}
}

func chargeStatusState(status string) string {
	switch status {
	case payments.StatusPaid:
		return "completed"
	case payments.StatusPending:
		return "waiting"
	case payments.StatusConflict, payments.StatusFailed:
		return "no_show"
	case payments.StatusCancelled, payments.StatusExpired:
		return "cancelled"
	default:
		return status
	}
}

func providerLabel(provider string) string {
	switch provider {
	case payments.ProviderInfinitePay:
		return "InfinitePay"
	case payments.ProviderAsaas:
		return "Asaas"
	case payments.ProviderPixStatic:
		return "Pix estático"
	case payments.ProviderFake:
		return "Simulador local"
	default:
		return provider
	}
}

func (a *app) buildChargeView(c payments.Charge, tz, clientName, clientPhone string) ChargeView {
	loc := dashboard.LoadLocation(tz)
	cv := ChargeView{
		ID:            c.ID,
		InstallmentID: c.InstallmentID,
		AppointmentID: c.AppointmentID,
		SaleID:        c.SaleID,
		Provider:      c.Provider,
		Status:        c.Status,
		AmountCents:   c.AmountCents,
		CaptureMethod: c.CaptureMethod,
		CheckoutURL:   c.CheckoutURL,
		PixEMV:        c.PixEMV,
		ExpiresLabel:  c.ExpiresAt.In(loc).Format("02/01/2006 15:04"),
	}
	if c.PixEMV != "" {
		cv.QRCodeURL = "/payments/charges/" + strconv.FormatInt(c.ID, 10) + "/qr.png"
	}
	if !c.PaidAt.IsZero() {
		cv.PaidLabel = c.PaidAt.In(loc).Format("02/01/2006 15:04")
	}
	if c.Status == payments.StatusPending && strings.TrimSpace(clientPhone) != "" {
		var msg string
		if c.PixEMV != "" {
			msg = fmt.Sprintf("Oi, %s! Segue o Pix Copia e Cola de %s (%s): %s", clientName, catalog.FormatMoneyBRL(c.AmountCents), c.Description, c.PixEMV)
		} else if c.CheckoutURL != "" {
			msg = fmt.Sprintf("Oi, %s! Segue o link para pagamento de %s (%s): %s", clientName, catalog.FormatMoneyBRL(c.AmountCents), c.Description, c.CheckoutURL)
		}
		if msg != "" {
			if u, err := messaging.BuildWhatsAppURL(clientPhone, msg); err == nil {
				cv.WhatsAppURL = u
			}
		}
	}
	return cv
}

func (a *app) loadClientPhone(r *http.Request, clinicID, clientID int64) string {
	if clientID <= 0 {
		return ""
	}
	det, err := a.clients.GetDetail(r.Context(), clinicID, clientID)
	if err != nil {
		return ""
	}
	return det.PhoneE164
}

func (a *app) paymentSettingsView(r *http.Request, account identity.AccountSummary) (view, error) {
	v := a.baseClinicView(account)
	v.PaymentSettings = true
	v.PaymentKeyReady = a.payments.KeyConfigured()
	v.PaymentAllowFake = a.payments.AllowFake()
	cfg, ok, err := a.payments.GetActiveProviderConfig(r.Context(), account.ClinicID)
	if err != nil {
		return view{}, err
	}
	if ok {
		v.PaymentProvider = cfg
		v.OnlinePayConfigured = true
		v.OnlinePayCardEnabled = cfg.SupportsCard()
	}
	return v, nil
}

func (a *app) paymentSettingsPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "payments.settings", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	v, err := a.paymentSettingsView(r, account)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "payments.settings", err)
		return
	}
	if r.URL.Query().Get("saved") == "1" {
		v.Notice = "Configuração de pagamentos atualizada."
	}
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "payment-settings-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) paymentSettingsSave(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "payments.settings_save", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "payments.settings_save", http.StatusBadRequest)
		return
	}
	provider := strings.TrimSpace(r.PostForm.Get("provider"))
	if provider == "" {
		provider = payments.ProviderInfinitePay
	}
	handle := strings.TrimSpace(r.PostForm.Get("account_handle"))
	apiKey := strings.TrimSpace(r.PostForm.Get("api_key"))
	mode := strings.TrimSpace(r.PostForm.Get("methods"))
	methods := []string{payments.MethodPix, payments.MethodCreditCard}
	if mode == "pix_only" {
		methods = []string{payments.MethodPix}
	}
	active := r.PostForm.Get("active") != "0"
	merchantName := strings.TrimSpace(r.PostForm.Get("merchant_name"))
	merchantCity := strings.TrimSpace(r.PostForm.Get("merchant_city"))
	sandbox := r.PostForm.Get("sandbox") == "1"

	if _, err := a.payments.UpsertProviderSettings(r.Context(), account.ClinicID, account.AccountID, payments.ProviderSettingsInput{
		Provider:       provider,
		Handle:         handle,
		APIKey:         apiKey,
		MerchantName:   merchantName,
		MerchantCity:   merchantCity,
		Sandbox:        sandbox,
		AllowedMethods: methods,
		Active:         active,
	}); err != nil {
		v, vErr := a.paymentSettingsView(r, account)
		if vErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "payments.settings_save", vErr)
			return
		}
		var fe *fault.Error
		if errors.As(err, &fe) {
			v.Error = publicMessage(fe.Code, fe.Status)
			if isHTMX {
				w.Header().Set("X-Error-Code", string(fe.Code))
				w.Header().Set("X-Error-Fragment", "1")
				renderFragment(w, fe.Status, "payment-settings-form", v)
				return
			}
			render(w, fe.Status, v)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "payments.settings_save", err)
		return
	}
	if isHTMX {
		v, vErr := a.paymentSettingsView(r, account)
		if vErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "payments.settings_save", vErr)
			return
		}
		v.Notice = "Configuração de pagamentos atualizada."
		setHXTriggerAfterSwap(w, true, "Configuração de pagamentos atualizada.", "success")
		renderFragment(w, http.StatusOK, "payment-settings-form", v)
		return
	}
	http.Redirect(w, r, "/settings/payments?saved=1", http.StatusSeeOther)
}

func (a *app) installmentChargeCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "payments.create_installment_charge", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	instID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || instID <= 0 {
		reject(w, fault.CodeInvalidForm, "payments.create_installment_charge", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "payments.create_installment_charge", http.StatusBadRequest)
		return
	}
	idemKey := strings.TrimSpace(r.PostForm.Get("idempotency_key"))
	if !isValidIdempotencyKey(idemKey) {
		reject(w, fault.CodeInvalidForm, "payments.create_installment_charge", http.StatusBadRequest)
		return
	}
	var saleID int64
	if raw := strings.TrimSpace(r.PostForm.Get("sale_id")); raw != "" {
		saleID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || saleID < 0 {
			reject(w, fault.CodeInvalidForm, "payments.create_installment_charge", http.StatusBadRequest)
			return
		}
	}
	filter := readBillingFilterPost(r)
	charge, err := a.payments.CreateInstallmentCharge(r.Context(), account.ClinicID, account.AccountID, payments.CreateInstallmentChargeInput{
		InstallmentID:  instID,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX && saleID > 0 {
				if v, vErr := a.buildSaleDetailView(r, account, saleID, filter); vErr == nil {
					v.Error = publicMessage(fe.Code, fe.Status)
					w.Header().Set("X-Error-Code", string(fe.Code))
					w.Header().Set("X-Error-Fragment", "1")
					renderFragment(w, fe.Status, "sale-detail-card", v)
					return
				}
			}
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodePaymentProviderUnavailable, "payments.create_installment_charge", err)
		return
	}
	targetSale := charge.SaleID
	if targetSale <= 0 {
		targetSale = saleID
	}
	if isHTMX && targetSale > 0 {
		a.renderSaleMutationSuccess(w, r, account, targetSale, filter, "Link de pagamento gerado.")
		return
	}
	http.Redirect(w, r, "/sales/"+strconv.FormatInt(targetSale, 10), http.StatusSeeOther)
}

func (a *app) appointmentDepositChargeCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "payments.create_deposit_charge", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	apptID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || apptID <= 0 {
		reject(w, fault.CodeInvalidForm, "payments.create_deposit_charge", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "payments.create_deposit_charge", http.StatusBadRequest)
		return
	}
	idemKey := strings.TrimSpace(r.PostForm.Get("idempotency_key"))
	if !isValidIdempotencyKey(idemKey) {
		reject(w, fault.CodeInvalidForm, "payments.create_deposit_charge", http.StatusBadRequest)
		return
	}
	filterView := strings.TrimSpace(r.PostForm.Get("filter_view"))
	filterDate := strings.TrimSpace(r.PostForm.Get("filter_date"))
	filterProfID, _ := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("filter_professional_id")), 10, 64)

	cents, err := catalog.ParseMoneyBRL(r.PostForm.Get("amount"))
	if err != nil || cents <= 0 {
		if isHTMX {
			if v, vErr := a.buildAppointmentDetailView(r, account, apptID, filterView, filterDate, filterProfID); vErr == nil {
				v.Error = publicMessage(fault.CodeInvalidMoney, http.StatusBadRequest)
				w.Header().Set("X-Error-Code", string(fault.CodeInvalidMoney))
				w.Header().Set("X-Error-Fragment", "1")
				renderFragment(w, http.StatusBadRequest, "appointment-detail-card", v)
				return
			}
		}
		reject(w, fault.CodeInvalidMoney, "payments.create_deposit_charge", http.StatusBadRequest)
		return
	}

	_, err = a.payments.CreateAppointmentDepositCharge(r.Context(), account.ClinicID, account.AccountID, payments.CreateAppointmentDepositInput{
		AppointmentID:  apptID,
		AmountCents:    cents,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX {
				if v, vErr := a.buildAppointmentDetailView(r, account, apptID, filterView, filterDate, filterProfID); vErr == nil {
					v.Error = publicMessage(fe.Code, fe.Status)
					w.Header().Set("X-Error-Code", string(fe.Code))
					w.Header().Set("X-Error-Fragment", "1")
					renderFragment(w, fe.Status, "appointment-detail-card", v)
					return
				}
			}
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodePaymentProviderUnavailable, "payments.create_deposit_charge", err)
		return
	}
	if isHTMX {
		v, vErr := a.buildAppointmentDetailView(r, account, apptID, filterView, filterDate, filterProfID)
		if vErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.detail", vErr)
			return
		}
		v.Notice = "Link de sinal gerado."
		setHXTriggerAfterSwap(w, false, "Link de sinal gerado.", "success")
		renderFragment(w, http.StatusOK, "appointment-detail-card", v)
		return
	}
	http.Redirect(w, r, "/appointments/"+strconv.FormatInt(apptID, 10), http.StatusSeeOther)
}

func (a *app) chargeCheck(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "payments.check_charge", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	chargeID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || chargeID <= 0 {
		reject(w, fault.CodeInvalidForm, "payments.check_charge", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	_ = r.ParseForm()
	saleID, _ := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("sale_id")), 10, 64)
	apptID, _ := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("appointment_id")), 10, 64)
	filter := readBillingFilterPost(r)

	charge, err := a.payments.VerifyAndSettle(r.Context(), chargeID, "", false, account.ClinicID, "", "")
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodePaymentProviderUnavailable, "payments.check_charge", err)
		return
	}
	msg := "Pagamento ainda não confirmado."
	switch charge.Status {
	case payments.StatusPaid:
		msg = "Pagamento confirmado e baixado automaticamente."
	case payments.StatusConflict:
		msg = "Pagamento confirmado, mas a parcela já estava quitada. Revise em ajustes."
	}
	if charge.SaleID > 0 || saleID > 0 {
		target := charge.SaleID
		if target <= 0 {
			target = saleID
		}
		if isHTMX {
			a.renderSaleMutationSuccess(w, r, account, target, filter, msg)
			return
		}
		http.Redirect(w, r, "/sales/"+strconv.FormatInt(target, 10), http.StatusSeeOther)
		return
	}
	target := charge.AppointmentID
	if target <= 0 {
		target = apptID
	}
	if isHTMX && target > 0 {
		v, vErr := a.buildAppointmentDetailView(r, account, target, r.PostForm.Get("filter_view"), r.PostForm.Get("filter_date"), 0)
		if vErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.detail", vErr)
			return
		}
		v.Notice = msg
		setHXTriggerAfterSwap(w, false, msg, "success")
		renderFragment(w, http.StatusOK, "appointment-detail-card", v)
		return
	}
	http.Redirect(w, r, "/appointments/"+strconv.FormatInt(target, 10), http.StatusSeeOther)
}

func (a *app) chargeCancel(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "payments.cancel_charge", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	chargeID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || chargeID <= 0 {
		reject(w, fault.CodeInvalidForm, "payments.cancel_charge", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	_ = r.ParseForm()
	saleID, _ := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("sale_id")), 10, 64)
	apptID, _ := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("appointment_id")), 10, 64)
	filter := readBillingFilterPost(r)

	charge, err := a.payments.CancelCharge(r.Context(), account.ClinicID, account.AccountID, chargeID)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "payments.cancel_charge", err)
		return
	}
	if charge.SaleID > 0 || saleID > 0 {
		target := charge.SaleID
		if target <= 0 {
			target = saleID
		}
		if isHTMX {
			a.renderSaleMutationSuccess(w, r, account, target, filter, "Link de pagamento cancelado.")
			return
		}
		http.Redirect(w, r, "/sales/"+strconv.FormatInt(target, 10), http.StatusSeeOther)
		return
	}
	target := charge.AppointmentID
	if target <= 0 {
		target = apptID
	}
	if isHTMX && target > 0 {
		v, vErr := a.buildAppointmentDetailView(r, account, target, r.PostForm.Get("filter_view"), r.PostForm.Get("filter_date"), 0)
		if vErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.detail", vErr)
			return
		}
		v.Notice = "Link de sinal cancelado."
		setHXTriggerAfterSwap(w, false, "Link de sinal cancelado.", "success")
		renderFragment(w, http.StatusOK, "appointment-detail-card", v)
		return
	}
	http.Redirect(w, r, "/appointments/"+strconv.FormatInt(target, 10), http.StatusSeeOther)
}

type webhookBody struct {
	TransactionNSU string `json:"transaction_nsu"`
	InvoiceSlug    string `json:"invoice_slug"`
	Slug           string `json:"slug"`
}

func (a *app) paymentWebhook(w http.ResponseWriter, r *http.Request) {
	provider := strings.TrimSpace(r.PathValue("provider"))
	if !payments.ValidProvider(provider) {
		reject(w, fault.CodeResourceNotFound, "payments.webhook", http.StatusNotFound)
		return
	}
	chargeID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || chargeID <= 0 {
		reject(w, fault.CodeResourceNotFound, "payments.webhook", http.StatusNotFound)
		return
	}
	token := strings.TrimSpace(r.PathValue("token"))
	if token == "" {
		reject(w, fault.CodeResourceNotFound, "payments.webhook", http.StatusNotFound)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var body webhookBody
	raw, err := io.ReadAll(r.Body)
	if err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		_ = json.Unmarshal(raw, &body)
	}
	slug := strings.TrimSpace(body.InvoiceSlug)
	if slug == "" {
		slug = strings.TrimSpace(body.Slug)
	}
	if _, err := a.payments.VerifyAndSettle(r.Context(), chargeID, token, true, 0, body.TransactionNSU, slug); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodePaymentProviderUnavailable, "payments.webhook", err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (a *app) paymentReturnPage(w http.ResponseWriter, r *http.Request) {
	chargeID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || chargeID <= 0 {
		reject(w, fault.CodeResourceNotFound, "payments.return", http.StatusNotFound)
		return
	}
	status, err := a.payments.GetChargePublicStatus(r.Context(), chargeID)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "payments.return", err)
		return
	}
	v := view{
		PaymentReturn: &status,
	}
	render(w, http.StatusOK, v)
}

func (a *app) chargeQRCodePNG(w http.ResponseWriter, r *http.Request) {
	chargeID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || chargeID <= 0 {
		reject(w, fault.CodeResourceNotFound, "payments.qr_code", http.StatusNotFound)
		return
	}
	status, err := a.payments.GetChargePublicStatus(r.Context(), chargeID)
	if err != nil || strings.TrimSpace(status.PixEMV) == "" {
		reject(w, fault.CodeResourceNotFound, "payments.qr_code", http.StatusNotFound)
		return
	}
	png, err := qrcode.Encode(status.PixEMV, qrcode.Medium, 256)
	if err != nil {
		unavailable(w, fault.CodePaymentProviderUnavailable, "payments.qr_code", err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}

func (a *app) fakeCheckoutPage(w http.ResponseWriter, r *http.Request) {
	if os.Getenv("APP_ENV") != "local" || a.fakeGateway == nil {
		reject(w, fault.CodeResourceNotFound, "dev.fake_checkout", http.StatusNotFound)
		return
	}
	nsu := strings.TrimSpace(r.PathValue("order_nsu"))
	c, clinicName, err := a.payments.GetChargeByOrderNSU(r.Context(), nsu)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "dev.fake_checkout", err)
		return
	}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			reject(w, fault.CodeInvalidForm, "dev.fake_checkout", http.StatusBadRequest)
			return
		}
		method := strings.TrimSpace(r.PostForm.Get("method"))
		if method != payments.MethodCreditCard {
			method = payments.MethodPix
		}
		a.fakeGateway.MarkPaid(c.OrderNSU, method, c.AmountCents)
		if _, err := a.payments.VerifyAndSettle(r.Context(), c.ID, "", false, c.ClinicID, "fake-tx-"+c.OrderNSU, "fake-"+c.OrderNSU); err != nil {
			unavailable(w, fault.CodePaymentProviderUnavailable, "dev.fake_checkout", err)
			return
		}
		http.Redirect(w, r, "/payments/return/"+strconv.FormatInt(c.ID, 10), http.StatusSeeOther)
		return
	}
	v := view{
		FakeCheckout: &FakeCheckoutView{
			ClinicName:  clinicName,
			OrderNSU:    c.OrderNSU,
			Description: c.Description,
			AmountCents: c.AmountCents,
			Status:      c.Status,
		},
	}
	render(w, http.StatusOK, v)
}

func (a *app) enrichSaleCharges(r *http.Request, account identity.AccountSummary, det billing.SaleDetail, v *view) error {
	charges, err := a.payments.ListChargesBySale(r.Context(), account.ClinicID, det.ID)
	if err != nil {
		return err
	}
	phone := ""
	if len(charges) > 0 {
		phone = a.loadClientPhone(r, account.ClinicID, det.ClientID)
	}
	byInst := make(map[int64]ChargeView, len(charges))
	for _, c := range charges {
		if _, exists := byInst[c.InstallmentID]; exists && c.Status != payments.StatusPending && c.Status != payments.StatusPaid {
			continue
		}
		if cur, exists := byInst[c.InstallmentID]; exists && (cur.Status == payments.StatusPending || cur.Status == payments.StatusPaid) {
			continue
		}
		byInst[c.InstallmentID] = a.buildChargeView(c, account.Timezone, det.ClientName, phone)
	}
	v.InstallmentCharges = byInst

	chargeKeys := make(map[int64]string, len(det.Installments))
	for _, inst := range det.Installments {
		if inst.OpenCents() > 0 {
			k, err := newIdempotencyKey()
			if err != nil {
				return err
			}
			chargeKeys[inst.ID] = k
		}
	}
	v.ChargeIdempotencyKeys = chargeKeys

	if cfg, ok, err := a.payments.GetActiveProviderConfig(r.Context(), account.ClinicID); err == nil && ok {
		v.OnlinePayConfigured = true
		v.OnlinePayCardEnabled = cfg.SupportsCard()
	}
	return nil
}

func (a *app) enrichAppointmentDeposit(r *http.Request, account identity.AccountSummary, apptID, clientID int64, clientName string, v *view) error {
	if !account.Roles.CanAccessFinance() {
		return nil
	}
	charges, err := a.payments.ListChargesByAppointment(r.Context(), account.ClinicID, apptID)
	if err != nil {
		return err
	}
	phone := ""
	if len(charges) > 0 {
		phone = a.loadClientPhone(r, account.ClinicID, clientID)
	}
	views := make([]ChargeView, 0, len(charges))
	for _, c := range charges {
		views = append(views, a.buildChargeView(c, account.Timezone, clientName, phone))
	}
	v.DepositCharges = views
	if k, err := newIdempotencyKey(); err == nil {
		v.DepositIdempotencyKey = k
	}
	if cfg, ok, err := a.payments.GetActiveProviderConfig(r.Context(), account.ClinicID); err == nil && ok {
		v.OnlinePayConfigured = true
		v.OnlinePayCardEnabled = cfg.SupportsCard()
	}
	return nil
}
