package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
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
	loc := dashboard.LoadLocation(account.Timezone)
	month := strings.TrimSpace(q.Get("month"))
	if month == "" {
		month = time.Now().In(loc).Format("2006-01")
	}
	var profID int64
	if raw := strings.TrimSpace(q.Get("professional_id")); raw != "" {
		profID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || profID < 0 {
			reject(w, fault.CodeInvalidForm, "billing.view", http.StatusBadRequest)
			return
		}
	}
	ind, err := a.billing.Indicators(r.Context(), account.ClinicID, account.Timezone, month, time.Now())
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.indicators", err)
		return
	}
	filter := billing.Filter{
		Month:          month,
		ProfessionalID: profID,
		Limit:          req.Limit,
		Dir:            req.Dir,
		Cursor:         req.Cursor,
	}
	page, err := a.billing.ListPage(r.Context(), a.pager, account.ClinicID, roleScope(account.Roles), filter)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.list", err)
		return
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.list_professionals", err)
		return
	}
	items, err := a.catalog.ListItems(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.list_items", err)
		return
	}
	clientPage, err := a.clients.ListPage(r.Context(), a.pager, account.ClinicID, roleScope(account.Roles), clients.Filter{
		Status: "active", Sort: "name", Limit: pagination.DefaultLimit,
	})
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.list_clients", err)
		return
	}

	saleKey, err := newIdempotencyKey()
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.idempotency_key", err)
		return
	}
	v := a.baseClinicView(account)
	v.Billing = true
	v.BillingIndicators = ind
	v.SalePage = page
	v.SaleFilter = filter
	v.Professionals = profs
	v.CatalogItems = items
	v.AgendaClients = clientPage.Items
	v.SaleIdempotencyKey = saleKey
	render(w, http.StatusOK, v)
}

func (a *app) saleCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "billing.create_sale", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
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
	clientID, err := strconv.ParseInt(r.PostForm.Get("client_id"), 10, 64)
	if err != nil || clientID <= 0 {
		reject(w, fault.CodeInactiveReference, "billing.create_sale", http.StatusBadRequest)
		return
	}
	profID, err := strconv.ParseInt(r.PostForm.Get("professional_id"), 10, 64)
	if err != nil || profID <= 0 {
		reject(w, fault.CodeInactiveReference, "billing.create_sale", http.StatusBadRequest)
		return
	}
	itemID, err := strconv.ParseInt(r.PostForm.Get("catalog_item_id"), 10, 64)
	if err != nil || itemID <= 0 {
		reject(w, fault.CodeInvalidCatalogItem, "billing.create_sale", http.StatusBadRequest)
		return
	}
	qty := 1
	if raw := strings.TrimSpace(r.PostForm.Get("quantity")); raw != "" {
		qty, err = strconv.Atoi(raw)
		if err != nil || qty <= 0 {
			reject(w, fault.CodeInvalidForm, "billing.create_sale", http.StatusBadRequest)
			return
		}
	}
	var discount int64
	if raw := strings.TrimSpace(r.PostForm.Get("discount")); raw != "" {
		discount, err = catalog.ParseMoneyBRL(raw)
		if err != nil {
			var fe *fault.Error
			if errors.As(err, &fe) {
				respond(w, fe)
				return
			}
			reject(w, fault.CodeInvalidMoney, "billing.create_sale", http.StatusBadRequest)
			return
		}
	}
	installments := 1
	if raw := strings.TrimSpace(r.PostForm.Get("installments")); raw != "" {
		installments, err = strconv.Atoi(raw)
		if err != nil {
			reject(w, fault.CodeInvalidInstallments, "billing.create_sale", http.StatusBadRequest)
			return
		}
	}
	var apptID int64
	if raw := strings.TrimSpace(r.PostForm.Get("appointment_id")); raw != "" {
		apptID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || apptID < 0 {
			reject(w, fault.CodeInvalidForm, "billing.create_sale", http.StatusBadRequest)
			return
		}
	}
	saleID, err := a.billing.CreateAndConfirmSale(r.Context(), account.ClinicID, account.AccountID, billing.CreateSaleInput{
		ClientID:       clientID,
		ProfessionalID: profID,
		AppointmentID:  apptID,
		Items:          []billing.SaleItemInput{{CatalogItemID: itemID, Quantity: qty}},
		DiscountCents:  discount,
		Installments:   installments,
		FirstDueOn:     r.PostForm.Get("first_due_on"),
		Notes:          r.PostForm.Get("notes"),
		IdempotencyKey: idemKey,
	})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.create_sale", err)
		return
	}
	http.Redirect(w, r, "/sales/"+strconv.FormatInt(saleID, 10), http.StatusSeeOther)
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
	det, err := a.billing.GetDetail(r.Context(), account.ClinicID, saleID)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.sale_detail", err)
		return
	}
	adjustKey, err := newIdempotencyKey()
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.idempotency_key", err)
		return
	}
	payKeys := make(map[int64]string, len(det.Installments))
	for _, inst := range det.Installments {
		if inst.OpenCents() > 0 {
			k, err := newIdempotencyKey()
			if err != nil {
				unavailable(w, fault.CodeDatabaseQueryFailed, "billing.idempotency_key", err)
				return
			}
			payKeys[inst.ID] = k
		}
	}
	pkgKeys := make(map[int64]string, len(det.Entitlements))
	for _, ent := range det.Entitlements {
		if ent.RemainingSessions > 0 {
			k, err := newIdempotencyKey()
			if err != nil {
				unavailable(w, fault.CodeDatabaseQueryFailed, "billing.idempotency_key", err)
				return
			}
			pkgKeys[ent.ID] = k
		}
	}
	v := a.baseClinicView(account)
	v.SaleDetail = true
	v.Sale = det
	v.AdjustIdempotencyKey = adjustKey
	v.PaymentIdempotencyKeys = payKeys
	v.PackageIdempotencyKeys = pkgKeys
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

func (a *app) installmentPay(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "billing.record_payment", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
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
	cents, err := catalog.ParseMoneyBRL(r.PostForm.Get("amount"))
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidMoney, "billing.record_payment", http.StatusBadRequest)
		return
	}
	if _, err := a.billing.RecordPayment(r.Context(), account.ClinicID, account.AccountID, instID, cents, r.PostForm.Get("method"), time.Now(), idemKey); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.record_payment", err)
		return
	}
	http.Redirect(w, r, "/billing", http.StatusSeeOther)
}

func (a *app) saleAdjust(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "billing.record_return", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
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
	cents, err := catalog.ParseMoneyBRL(r.PostForm.Get("amount"))
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidMoney, "billing.record_return", http.StatusBadRequest)
		return
	}
	if err := a.billing.RecordReturn(r.Context(), account.ClinicID, account.AccountID, saleID, cents, time.Now(), r.PostForm.Get("reason"), idemKey); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.record_return", err)
		return
	}
	http.Redirect(w, r, "/sales/"+strconv.FormatInt(saleID, 10), http.StatusSeeOther)
}

func (a *app) packageConsume(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "billing.consume_package", identity.Roles.CanOperate)
	if !ok {
		return
	}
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
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "billing.consume_package", err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
