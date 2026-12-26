package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func (a *app) commissionsPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "commissions.view", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	loc := dashboard.LoadLocation(account.Timezone)
	month := strings.TrimSpace(r.URL.Query().Get("month"))
	if month == "" {
		month = time.Now().In(loc).Format("2006-01")
	}
	report, err := a.billing.PreviewCommissions(r.Context(), account.ClinicID, account.Timezone, month)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "commissions.view", err)
		return
	}
	rules, err := a.billing.ListCommissionRules(r.Context(), account.ClinicID)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "commissions.rules", err)
		return
	}
	closings, err := a.billing.ListCommissionClosings(r.Context(), account.ClinicID)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "commissions.closings", err)
		return
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "commissions.profs", err)
		return
	}
	items, err := a.catalog.ListItems(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "commissions.items", err)
		return
	}
	v := a.baseClinicView(account)
	v.Commissions = true
	v.CommissionReport = &report
	v.CommissionRules = rules
	v.CommissionClosings = closings
	v.Professionals = profs
	v.CatalogItems = items
	switch r.URL.Query().Get("msg") {
	case "rule_saved":
		v.Notice = "Regra de comissão salva."
	case "rule_deleted":
		v.Notice = "Regra de comissão removida."
	case "closed":
		v.Notice = "Fechamento mensal registrado."
	case "paid":
		v.Notice = "Fechamento marcado como pago."
	}
	render(w, http.StatusOK, v)
}

func (a *app) commissionRuleUpsert(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "commissions.rule_upsert", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "commissions.rule_upsert", http.StatusBadRequest)
		return
	}
	profID, err := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("professional_id")), 10, 64)
	if err != nil || profID <= 0 {
		reject(w, fault.CodeInactiveReference, "commissions.rule_upsert", http.StatusBadRequest)
		return
	}
	var itemID int64
	if raw := strings.TrimSpace(r.PostForm.Get("catalog_item_id")); raw != "" && raw != "0" {
		parsed, pErr := strconv.ParseInt(raw, 10, 64)
		if pErr != nil || parsed < 0 {
			reject(w, fault.CodeInvalidCatalogItem, "commissions.rule_upsert", http.StatusBadRequest)
			return
		}
		itemID = parsed
	}
	mode := strings.TrimSpace(r.PostForm.Get("calc_mode"))
	var rateBps int
	var fixedCents int64
	if mode == billing.CommissionModePercent {
		bps, bErr := billing.ParsePercentBps(r.PostForm.Get("rate_percent"))
		if bErr != nil {
			reject(w, fault.CodeInvalidForm, "commissions.rule_upsert", http.StatusBadRequest)
			return
		}
		rateBps = bps
	} else if mode == billing.CommissionModeFixed {
		cents, cErr := catalog.ParseMoneyBRL(r.PostForm.Get("fixed_amount"))
		if cErr != nil {
			reject(w, fault.CodeInvalidMoney, "commissions.rule_upsert", http.StatusBadRequest)
			return
		}
		fixedCents = cents
	} else {
		reject(w, fault.CodeInvalidForm, "commissions.rule_upsert", http.StatusBadRequest)
		return
	}
	if _, err := a.billing.UpsertCommissionRule(r.Context(), account.ClinicID, account.AccountID, billing.CommissionRuleInput{
		ProfessionalID: profID,
		CatalogItemID:  itemID,
		CalcMode:       mode,
		Basis:          r.PostForm.Get("basis"),
		RateBps:        rateBps,
		FixedCents:     fixedCents,
	}); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "commissions.rule_upsert", err)
		return
	}
	month := strings.TrimSpace(r.PostForm.Get("month"))
	target := "/commissions?msg=rule_saved"
	if month != "" {
		target += "&month=" + month
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (a *app) commissionRuleDelete(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "commissions.rule_delete", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "commissions.rule_delete", http.StatusBadRequest)
		return
	}
	if err := a.billing.DeleteCommissionRule(r.Context(), account.ClinicID, account.AccountID, id); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "commissions.rule_delete", err)
		return
	}
	http.Redirect(w, r, "/commissions?msg=rule_deleted", http.StatusSeeOther)
}

func (a *app) commissionMonthClose(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "commissions.close", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "commissions.close", http.StatusBadRequest)
		return
	}
	month := strings.TrimSpace(r.PostForm.Get("month"))
	if _, err := a.billing.CloseCommissionMonth(r.Context(), account.ClinicID, account.AccountID, account.Timezone, month); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "commissions.close", err)
		return
	}
	http.Redirect(w, r, "/commissions?month="+month+"&msg=closed", http.StatusSeeOther)
}

func (a *app) commissionClosingPaid(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "commissions.paid", identity.Roles.CanAccessFinance)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "commissions.paid", http.StatusBadRequest)
		return
	}
	if err := a.billing.MarkCommissionClosingPaid(r.Context(), account.ClinicID, account.AccountID, id); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "commissions.paid", err)
		return
	}
	http.Redirect(w, r, "/commissions?msg=paid", http.StatusSeeOther)
}

