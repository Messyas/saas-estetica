package web

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

func (a *app) buildAdminDashboardView(r *http.Request, account identity.AccountSummary, month string, attempt int) (view, error) {
	snap, err := dashboard.GetAdminDashboard(r.Context(), a.db, month, time.Now(), account.Platform.FinanceRead)
	if err != nil {
		return view{}, err
	}
	v := view{
		Admin:              true,
		AdminFinance:       account.Platform.FinanceRead,
		HasClinic:          account.MembershipActive,
		Email:              account.Email,
		MFA:                account.MFA,
		AdminSnap:          snap,
		DashboardFreshText: freshnessLabel(snap.Freshness, snap.RefreshedAt, time.UTC),
	}
	configureDashboardPoll(&v, "/admin/dashboard/summary", snap.Month, snap.Freshness, attempt)
	return v, nil
}

func (a *app) adminDashboard(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requirePlatformAdmin(w, r, false)
	if !ok {
		return
	}
	q := r.URL.Query()
	v, err := a.buildAdminDashboardView(r, account, strings.TrimSpace(q.Get("month")), parsePollAttempt(q.Get("attempt")))
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "admin.dashboard", err)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) adminDashboardSummary(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requirePlatformAdmin(w, r, false)
	if !ok {
		return
	}
	q := r.URL.Query()
	v, err := a.buildAdminDashboardView(r, account, strings.TrimSpace(q.Get("month")), parsePollAttempt(q.Get("attempt")))
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "admin.dashboard_summary", err)
		return
	}
	renderFragment(w, http.StatusOK, "admin-summary", v)
}

func (a *app) adminClinicsPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requirePlatformAdmin(w, r, false)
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
		reject(w, fault.CodeInvalidForm, "admin.clinics", http.StatusBadRequest)
		return
	}
	month := strings.TrimSpace(q.Get("month"))
	if month == "" {
		month = time.Now().UTC().Format("2006-01")
	}
	page, err := dashboard.ListAdminClinics(r.Context(), a.db, a.pager, month, req.Limit, req.Dir, req.Cursor)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "admin.clinics", err)
		return
	}
	v := view{
		Admin:            true,
		AdminClinics:     true,
		AdminFinance:     account.Platform.FinanceRead,
		HasClinic:        account.MembershipActive,
		Email:            account.Email,
		MFA:              account.MFA,
		AdminClinicPage:  page,
		AdminClinicMonth: month,
	}
	render(w, http.StatusOK, v)
}
