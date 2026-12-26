package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

func newIdempotencyKey() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func isValidIdempotencyKey(raw string) bool {
	raw = strings.TrimSpace(raw)
	if len(raw) != 32 {
		return false
	}
	_, err := hex.DecodeString(raw)
	return err == nil
}

type SaleFormView struct {
	ClientID       int64
	ClientName     string
	ProfessionalID int64
	CatalogItemID  int64
	AppointmentID  int64
	Quantity       int
	Discount       string
	DiscountKind   string // "amount" | "percent"
	PaymentTiming  string // "paid_now" | "credit"
	PaymentMethod  string
	Installments   int
	FirstDueOn     string
	Notes          string
}

func (a *app) loadBillingRefs(r *http.Request, account identity.AccountSummary) ([]catalog.Professional, []catalog.Item, clients.Page, error) {
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		return nil, nil, clients.Page{}, err
	}
	items, err := a.catalog.ListItems(r.Context(), account.ClinicID, true)
	if err != nil {
		return nil, nil, clients.Page{}, err
	}
	clientPage, err := a.clientPickerPage(r, account)
	if err != nil {
		return nil, nil, clients.Page{}, err
	}
	return profs, items, clientPage, nil
}

func (a *app) buildBillingView(r *http.Request, account identity.AccountSummary, filter billing.Filter) (view, error) {
	if filter.Month == "" {
		loc := dashboard.LoadLocation(account.Timezone)
		filter.Month = time.Now().In(loc).Format("2006-01")
	}
	if filter.Limit == 0 {
		filter.Limit = pagination.DefaultLimit
	}
	ind, err := a.billing.Indicators(r.Context(), account.ClinicID, account.Timezone, filter.Month, time.Now())
	if err != nil {
		return view{}, err
	}
	page, err := a.billing.ListPage(r.Context(), a.pager, account.ClinicID, roleScope(account.Roles), filter)
	if err != nil {
		return view{}, err
	}
	profs, items, cliList, err := a.loadBillingRefs(r, account)
	if err != nil {
		return view{}, err
	}
	v := a.baseClinicView(account)
	v.Billing = true
	v.BillingIndicators = ind
	nowLocal := time.Now().In(dashboard.LoadLocation(account.Timezone))
	v.BillingCurrentMonth = nowLocal.Format("2006-01")
	v.BillingPreviousMonth = time.Date(nowLocal.Year(), nowLocal.Month(), 1, 0, 0, 0, 0, nowLocal.Location()).AddDate(0, -1, 0).Format("2006-01")
	selectedMonth, parseErr := time.Parse("2006-01", filter.Month)
	if parseErr == nil {
		previous, previousErr := a.billing.Indicators(r.Context(), account.ClinicID, account.Timezone, selectedMonth.AddDate(0, -1, 0).Format("2006-01"), time.Now())
		if previousErr != nil {
			return view{}, previousErr
		}
		v.BillingSalesTrend = billingTrend(ind.BilledCents, previous.BilledCents)
		v.BillingReceivedTrend = billingTrend(ind.ReceivedCents, previous.ReceivedCents)
	}
	v.SalePage = page
	v.SaleFilter = filter
	v.Professionals = profs
	v.CatalogItems = items
	v.AgendaClients = cliList.Items
	return v, nil
}

func billingTrend(current, previous int64) string {
	if previous <= 0 || current < 0 {
		return ""
	}
	change := (float64(current) - float64(previous)) * 100 / float64(previous)
	if change > 0 {
		return fmt.Sprintf("↑ %.1f%% em relação ao mês anterior", change)
	}
	if change < 0 {
		return fmt.Sprintf("↓ %.1f%% em relação ao mês anterior", -change)
	}
	return "→ Sem variação em relação ao mês anterior"
}

func (a *app) billingPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "billing.view", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	q := r.URL.Query()
	req, err := pagination.ParseRequest(q.Get("limit"), q.Get("sort"), q.Get("after"), q.Get("before"), []string{"recent"})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidForm, "billing.view", http.StatusBadRequest)
		return
	}
	var profID int64
	if raw := strings.TrimSpace(q.Get("professional_id")); raw != "" {
		profID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || profID < 0 {
			reject(w, fault.CodeInvalidForm, "billing.view", http.StatusBadRequest)
			return
		}
	}
	filter := billing.Filter{
		Month:          strings.TrimSpace(q.Get("month")),
		ProfessionalID: profID,
		Limit:          req.Limit,
		Dir:            req.Dir,
		Cursor:         req.Cursor,
	}
	v, err := a.buildBillingView(r, account, filter)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.view", err)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) saleNewPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "billing.create_sale", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if err := r.ParseForm(); err != nil {
			reject(w, fault.CodeInvalidForm, "clients.picker", 400)
			return
		}
	}
	profs, items, cliList, err := a.loadBillingRefs(r, account)
	if err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) && issue.Status < 500 {
			respond(w, issue)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.sale_new", err)
		return
	}
	saleKey, err := newIdempotencyKey()
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.idempotency_key", err)
		return
	}
	loc := dashboard.LoadLocation(account.Timezone)
	q := r.URL.Query()
	month := strings.TrimSpace(q.Get("month"))
	if month == "" {
		month = time.Now().In(loc).Format("2006-01")
	}
	var profID int64
	if raw := strings.TrimSpace(q.Get("professional_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			profID = id
		}
	}
	v := a.baseClinicView(account)
	v.SaleNew = true
	v.SaleFilter = billing.Filter{Month: month, ProfessionalID: profID}
	v.Professionals = profs
	v.CatalogItems = items
	v.AgendaClients = cliList.Items
	v.ClientPicker = cliList
	v.ClientSearch = r.PostForm.Get("client_search")
	v.SaleIdempotencyKey = saleKey
	var apptID int64
	if raw := strings.TrimSpace(q.Get("appointment_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			apptID = id
		}
	}
	discount := "0,00"
	var paidDeposit int64
	if apptID > 0 {
		if dep, derr := a.payments.SumPaidDepositsByAppointment(r.Context(), account.ClinicID, apptID); derr == nil && dep > 0 {
			paidDeposit = dep
			discount = strings.TrimSpace(strings.TrimPrefix(catalog.FormatMoneyBRL(dep), "R$"))
		}
	}
	v.PaidDepositCents = paidDeposit
	v.SaleForm = SaleFormView{
		ProfessionalID: profID,
		AppointmentID:  apptID,
		Quantity:       1,
		Discount:       discount,
		DiscountKind:   "amount",
		PaymentTiming:  "paid_now",
		PaymentMethod:  "pix",
		Installments:   1,
	}
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "sale-create-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func readBillingFilterPost(r *http.Request) billing.Filter {
	var profID int64
	if raw := strings.TrimSpace(r.PostForm.Get("filter_professional_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			profID = id
		}
	}
	return billing.Filter{
		Month:          strings.TrimSpace(r.PostForm.Get("filter_month")),
		ProfessionalID: profID,
		Limit:          pagination.DefaultLimit,
	}
}

func (a *app) renderSaleCreateError(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, form SaleFormView, filter billing.Filter, idemKey string, issue *fault.Error) {
	profs, items, cliList, err := a.loadBillingRefs(r, account)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.sale_new", err)
		return
	}
	if form.ClientID > 0 {
		if d, dErr := a.clients.GetDetail(r.Context(), account.ClinicID, form.ClientID); dErr == nil {
			form.ClientName = d.Name
		}
	}
	if issue.Code == fault.CodeIdempotencyConflict {
		if fresh, kErr := newIdempotencyKey(); kErr == nil {
			idemKey = fresh
		}
	}
	v := a.baseClinicView(account)
	v.SaleFilter = filter
	v.Professionals = profs
	v.CatalogItems = items
	v.AgendaClients = cliList.Items
	v.SaleForm = form
	v.SaleIdempotencyKey = idemKey
	v.Error = publicMessage(issue.Code, issue.Status)
	w.Header().Set("HX-Retarget", "#modal-dialog [data-dialog-body]")
	w.Header().Set("HX-Reswap", "innerHTML")
	w.Header().Set("X-Error-Code", string(issue.Code))
	w.Header().Set("X-Error-Fragment", "1")
	renderFragment(w, issue.Status, "sale-create-form", v)
}

func (a *app) saleCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "billing.create_sale", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "billing.create_sale", http.StatusBadRequest)
		return
	}
	idemKey := strings.TrimSpace(r.PostForm.Get("idempotency_key"))
	if !isValidIdempotencyKey(idemKey) {
		reject(w, fault.CodeInvalidForm, "billing.create_sale", http.StatusBadRequest)
		return
	}
	filter := readBillingFilterPost(r)
	if len(r.PostForm["client_id"]) != 1 {
		reject(w, fault.CodeInvalidForm, "clients.selection", 400)
		return
	}
	parseOptID := func(raw string) (int64, bool) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return 0, true
		}
		v, err := strconv.ParseInt(raw, 10, 64)
		return v, err == nil && v >= 0
	}
	clientID, cOK := parseOptID(r.PostForm.Get("client_id"))
	profID, pOK := parseOptID(r.PostForm.Get("professional_id"))
	itemID, iOK := parseOptID(r.PostForm.Get("catalog_item_id"))
	if !cOK || !pOK || !iOK {
		reject(w, fault.CodeInvalidForm, "billing.create_sale", http.StatusBadRequest)
		return
	}
	qty := 1
	if raw := strings.TrimSpace(r.PostForm.Get("quantity")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			qty = n
		} else {
			qty = 0
		}
	}
	installments := 1
	if raw := strings.TrimSpace(r.PostForm.Get("installments")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			installments = n
		} else {
			installments = 0
		}
	}
	discountKind := strings.TrimSpace(r.PostForm.Get("discount_kind"))
	if discountKind == "" {
		discountKind = "amount"
	}
	paymentTiming := strings.TrimSpace(r.PostForm.Get("payment_timing"))
	if paymentTiming == "" {
		paymentTiming = "credit"
	}
	paymentMethod := strings.TrimSpace(r.PostForm.Get("payment_method"))
	if paymentTiming == "paid_now" {
		installments = 1
	}
	var apptID int64
	if raw := strings.TrimSpace(r.PostForm.Get("appointment_id")); raw != "" {
		var err error
		apptID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || apptID < 0 {
			reject(w, fault.CodeInvalidForm, "billing.create_sale", http.StatusBadRequest)
			return
		}
	}
	form := SaleFormView{
		ClientID:       clientID,
		ProfessionalID: profID,
		CatalogItemID:  itemID,
		AppointmentID:  apptID,
		Quantity:       qty,
		Discount:       strings.TrimSpace(r.PostForm.Get("discount")),
		DiscountKind:   discountKind,
		PaymentTiming:  paymentTiming,
		PaymentMethod:  paymentMethod,
		Installments:   installments,
		FirstDueOn:     r.PostForm.Get("first_due_on"),
		Notes:          r.PostForm.Get("notes"),
	}
	if clientID <= 0 || profID <= 0 {
		issue := fault.New(fault.CodeInactiveReference, "billing.create_sale", http.StatusBadRequest, nil)
		if isHTMX {
			a.renderSaleCreateError(w, r, account, form, filter, idemKey, issue)
			return
		}
		respond(w, issue)
		return
	}
	if itemID <= 0 {
		issue := fault.New(fault.CodeInvalidCatalogItem, "billing.create_sale", http.StatusBadRequest, nil)
		if isHTMX {
			a.renderSaleCreateError(w, r, account, form, filter, idemKey, issue)
			return
		}
		respond(w, issue)
		return
	}
	if qty <= 0 {
		issue := fault.New(fault.CodeInvalidForm, "billing.create_sale", http.StatusBadRequest, nil)
		if isHTMX {
			a.renderSaleCreateError(w, r, account, form, filter, idemKey, issue)
			return
		}
		respond(w, issue)
		return
	}
	if discountKind != "amount" && discountKind != "percent" {
		issue := fault.New(fault.CodeInvalidForm, "billing.create_sale", http.StatusBadRequest, nil)
		if isHTMX {
			a.renderSaleCreateError(w, r, account, form, filter, idemKey, issue)
			return
		}
		respond(w, issue)
		return
	}
	var discount int64
	var discountBps int
	if form.Discount != "" {
		if discountKind == "percent" {
			var err error
			discountBps, err = billing.ParsePercentBps(form.Discount)
			if err != nil {
				var fe *fault.Error
				if errors.As(err, &fe) {
					if isHTMX {
						a.renderSaleCreateError(w, r, account, form, filter, idemKey, fe)
						return
					}
					respond(w, fe)
					return
				}
				issue := fault.New(fault.CodeInvalidForm, "billing.create_sale", http.StatusBadRequest, err)
				if isHTMX {
					a.renderSaleCreateError(w, r, account, form, filter, idemKey, issue)
					return
				}
				respond(w, issue)
				return
			}
		} else {
			var err error
			discount, err = catalog.ParseMoneyBRL(form.Discount)
			if err != nil {
				var fe *fault.Error
				if errors.As(err, &fe) {
					if isHTMX {
						a.renderSaleCreateError(w, r, account, form, filter, idemKey, fe)
						return
					}
					respond(w, fe)
					return
				}
				issue := fault.New(fault.CodeInvalidMoney, "billing.create_sale", http.StatusBadRequest, err)
				if isHTMX {
					a.renderSaleCreateError(w, r, account, form, filter, idemKey, issue)
					return
				}
				respond(w, issue)
				return
			}
		}
	}
	if paymentTiming != "paid_now" && paymentTiming != "credit" {
		issue := fault.New(fault.CodeInvalidForm, "billing.create_sale", http.StatusBadRequest, nil)
		if isHTMX {
			a.renderSaleCreateError(w, r, account, form, filter, idemKey, issue)
			return
		}
		respond(w, issue)
		return
	}
	if installments < 1 || installments > 24 {
		issue := fault.New(fault.CodeInvalidInstallments, "billing.create_sale", http.StatusBadRequest, nil)
		if isHTMX {
			a.renderSaleCreateError(w, r, account, form, filter, idemKey, issue)
			return
		}
		respond(w, issue)
		return
	}
	saleID, err := a.billing.CreateAndConfirmSale(r.Context(), account.ClinicID, account.AccountID, billing.CreateSaleInput{
		ClientID:           clientID,
		ProfessionalID:     profID,
		AppointmentID:      apptID,
		Items:              []billing.SaleItemInput{{CatalogItemID: itemID, Quantity: qty}},
		DiscountCents:      discount,
		DiscountPercentBps: discountBps,
		Installments:       installments,
		FirstDueOn:         form.FirstDueOn,
		SettleImmediately:  paymentTiming == "paid_now",
		PaymentMethod:      paymentMethod,
		Notes:              form.Notes,
		IdempotencyKey:     idemKey,
	})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX && fe.Status < 500 {
				a.renderSaleCreateError(w, r, account, form, filter, idemKey, fe)
				return
			}
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.create_sale", err)
		return
	}
	if isHTMX {
		v, err := a.buildBillingView(r, account, filter)
		if err != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "billing.view", err)
			return
		}
		setHXTriggerAfterSwap(w, true, "Venda registrada com sucesso.", "success")
		renderFragment(w, http.StatusOK, "billing-workspace", v)
		return
	}
	http.Redirect(w, r, "/sales/"+strconv.FormatInt(saleID, 10), http.StatusSeeOther)
}

func (a *app) buildSaleDetailView(r *http.Request, account identity.AccountSummary, saleID int64, filter billing.Filter) (view, error) {
	det, err := a.billing.GetDetail(r.Context(), account.ClinicID, saleID)
	if err != nil {
		return view{}, err
	}
	adjustKey, err := newIdempotencyKey()
	if err != nil {
		return view{}, err
	}
	payKeys := make(map[int64]string, len(det.Installments))
	for _, inst := range det.Installments {
		if inst.OpenCents() > 0 {
			k, err := newIdempotencyKey()
			if err != nil {
				return view{}, err
			}
			payKeys[inst.ID] = k
		}
	}
	pkgKeys := make(map[int64]string, len(det.Entitlements))
	for _, ent := range det.Entitlements {
		if ent.RemainingSessions > 0 {
			k, err := newIdempotencyKey()
			if err != nil {
				return view{}, err
			}
			pkgKeys[ent.ID] = k
		}
	}
	v := a.baseClinicView(account)
	v.SaleDetail = true
	v.Sale = det
	v.SaleFilter = filter
	v.AdjustIdempotencyKey = adjustKey
	v.PaymentIdempotencyKeys = payKeys
	v.PackageIdempotencyKeys = pkgKeys
	if err := a.enrichSaleCharges(r, account, det, &v); err != nil {
		return view{}, err
	}
	return v, nil
}

func (a *app) saleDetailView(w http.ResponseWriter, r *http.Request, fragment bool) {
	account, ok := a.requireClinicRole(w, r, "billing.sale_detail", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	saleID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || saleID <= 0 {
		reject(w, fault.CodeInvalidForm, "billing.sale_detail", http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	var profID int64
	if raw := strings.TrimSpace(q.Get("professional_id")); raw != "" {
		if id, pErr := strconv.ParseInt(raw, 10, 64); pErr == nil && id > 0 {
			profID = id
		}
	}
	filter := billing.Filter{
		Month:          strings.TrimSpace(q.Get("month")),
		ProfessionalID: profID,
		Limit:          pagination.DefaultLimit,
	}
	v, err := a.buildSaleDetailView(r, account, saleID, filter)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.sale_detail", err)
		return
	}
	if fragment {
		renderFragment(w, http.StatusOK, "sale-detail-card", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) saleDetailPage(w http.ResponseWriter, r *http.Request) {
	a.saleDetailView(w, r, false)
}

func (a *app) saleDetailFragment(w http.ResponseWriter, r *http.Request) {
	a.saleDetailView(w, r, true)
}

func (a *app) renderSaleMutationSuccess(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, saleID int64, filter billing.Filter, toast string) {
	v, err := a.buildSaleDetailView(r, account, saleID, filter)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.sale_detail", err)
		return
	}
	billV, bErr := a.buildBillingView(r, account, filter)
	if bErr != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.view", bErr)
		return
	}
	v.BillingIndicators = billV.BillingIndicators
	v.SalePage = billV.SalePage
	v.SaleFilter = billV.SaleFilter
	v.Notice = toast
	setHXTriggerAfterSwap(w, false, toast, "success")
	renderFragment(w, http.StatusOK, "sale-detail-with-summary-oob", v)
}

func (a *app) installmentPay(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "billing.record_payment", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	instID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || instID <= 0 {
		reject(w, fault.CodeInvalidForm, "billing.record_payment", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "billing.record_payment", http.StatusBadRequest)
		return
	}
	idemKey := strings.TrimSpace(r.PostForm.Get("idempotency_key"))
	if !isValidIdempotencyKey(idemKey) {
		reject(w, fault.CodeInvalidForm, "billing.record_payment", http.StatusBadRequest)
		return
	}
	var saleID int64
	if raw := strings.TrimSpace(r.PostForm.Get("sale_id")); raw != "" {
		saleID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || saleID < 0 {
			reject(w, fault.CodeInvalidForm, "billing.record_payment", http.StatusBadRequest)
			return
		}
	}
	filter := readBillingFilterPost(r)
	cents, err := catalog.ParseMoneyBRL(r.PostForm.Get("amount"))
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
		reject(w, fault.CodeInvalidMoney, "billing.record_payment", http.StatusBadRequest)
		return
	}
	if _, err := a.billing.RecordPayment(r.Context(), account.ClinicID, account.AccountID, instID, cents, r.PostForm.Get("method"), time.Now(), idemKey); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX && saleID > 0 && fe.Status < 500 {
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
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.record_payment", err)
		return
	}
	if isHTMX && saleID > 0 {
		a.renderSaleMutationSuccess(w, r, account, saleID, filter, "Pagamento registrado com sucesso.")
		return
	}
	http.Redirect(w, r, "/billing", http.StatusSeeOther)
}

func (a *app) saleAdjust(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "billing.record_return", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	saleID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || saleID <= 0 {
		reject(w, fault.CodeInvalidForm, "billing.record_return", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "billing.record_return", http.StatusBadRequest)
		return
	}
	idemKey := strings.TrimSpace(r.PostForm.Get("idempotency_key"))
	if !isValidIdempotencyKey(idemKey) {
		reject(w, fault.CodeInvalidForm, "billing.record_return", http.StatusBadRequest)
		return
	}
	filter := readBillingFilterPost(r)
	cents, err := catalog.ParseMoneyBRL(r.PostForm.Get("amount"))
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX {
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
		reject(w, fault.CodeInvalidMoney, "billing.record_return", http.StatusBadRequest)
		return
	}
	if err := a.billing.RecordReturn(r.Context(), account.ClinicID, account.AccountID, saleID, cents, time.Now(), r.PostForm.Get("reason"), idemKey); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX && fe.Status < 500 {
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
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.record_return", err)
		return
	}
	if isHTMX {
		a.renderSaleMutationSuccess(w, r, account, saleID, filter, "Devolução registrada com sucesso.")
		return
	}
	http.Redirect(w, r, "/sales/"+strconv.FormatInt(saleID, 10), http.StatusSeeOther)
}

func (a *app) packageConsume(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "billing.consume_package", identity.Roles.CanOperate)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true" && account.Roles.CanAccessFinance()
	entID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || entID <= 0 {
		reject(w, fault.CodeInvalidForm, "billing.consume_package", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "billing.consume_package", http.StatusBadRequest)
		return
	}
	idemKey := strings.TrimSpace(r.PostForm.Get("idempotency_key"))
	if !isValidIdempotencyKey(idemKey) {
		reject(w, fault.CodeInvalidForm, "billing.consume_package", http.StatusBadRequest)
		return
	}
	var saleID int64
	if raw := strings.TrimSpace(r.PostForm.Get("sale_id")); raw != "" {
		saleID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || saleID < 0 {
			reject(w, fault.CodeInvalidForm, "billing.consume_package", http.StatusBadRequest)
			return
		}
	}
	filter := readBillingFilterPost(r)
	var apptID int64
	if raw := strings.TrimSpace(r.PostForm.Get("appointment_id")); raw != "" {
		apptID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || apptID < 0 {
			reject(w, fault.CodeInvalidForm, "billing.consume_package", http.StatusBadRequest)
			return
		}
	}
	if err := a.billing.ConsumePackageSession(r.Context(), account.ClinicID, account.AccountID, entID, apptID, time.Now(), idemKey); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX && saleID > 0 && fe.Status < 500 {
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
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.consume_package", err)
		return
	}
	if isHTMX && saleID > 0 {
		a.renderSaleMutationSuccess(w, r, account, saleID, filter, "Sessão do pacote consumida.")
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
