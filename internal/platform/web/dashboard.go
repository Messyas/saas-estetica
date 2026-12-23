package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

const maxDashboardPollAttempts = 12

type UpcomingRowView struct {
	ID               int64
	ClientName       string
	ServiceName      string
	ProfessionalName string
	TimeLabel        string
	Status           string
}

func freshnessLabel(state string, refreshedAt *time.Time, loc *time.Location) string {
	switch state {
	case dashboard.FreshnessFresh:
		if refreshedAt != nil {
			return "Atualizado às " + refreshedAt.In(loc).Format("15:04")
		}
		return "Atualizado"
	case dashboard.FreshnessUpdating:
		return "Atualizando"
	case dashboard.FreshnessStale:
		return "Dados desatualizados"
	default:
		return "Atualizando indicadores"
	}
}

func parsePollAttempt(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 0 {
		return 0
	}
	if n > maxDashboardPollAttempts {
		return maxDashboardPollAttempts
	}
	return n
}

func configureDashboardPoll(v *view, baseURL, month, freshness string, attempt int) {
	pending := freshness == dashboard.FreshnessUnavailable || freshness == dashboard.FreshnessUpdating
	v.DashboardPollAttempt = attempt
	v.DashboardRetryURL = baseURL + "?month=" + url.QueryEscape(month) + "&attempt=0"
	if pending && attempt < maxDashboardPollAttempts {
		v.DashboardPoll = true
		v.DashboardRefreshURL = baseURL + "?month=" + url.QueryEscape(month) + "&attempt=" + strconv.Itoa(attempt+1)
	} else if pending {
		v.DashboardTimedOut = true
	}
}

func (a *app) buildClinicDashboardView(r *http.Request, account identity.AccountSummary, month string, attempt int) (view, error) {
	includeFinance := account.Roles.CanAccessFinance()
	now := time.Now()
	snap, err := dashboard.GetClinicDashboard(r.Context(), a.db, account.ClinicID, account.Timezone, month, now, includeFinance)
	if err != nil {
		return view{}, err
	}
	loc := dashboard.LoadLocation(account.Timezone)
	upcoming := make([]UpcomingRowView, 0, len(snap.Upcoming))
	for _, u := range snap.Upcoming {
		upcoming = append(upcoming, UpcomingRowView{
			ID:               u.ID,
			ClientName:       u.ClientName,
			ServiceName:      u.ServiceName,
			ProfessionalName: u.ProfessionalName,
			TimeLabel:        u.StartAt.In(loc).Format("02/01 15:04"),
			Status:           u.Status,
		})
	}
	// Build view directly without baseClinicView to stay strictly within the <= 5 SELECT query budget.
	v := view{
		Mail:               mailbox() != "",
		Google:             googleConfig() != nil,
		Ready:              vault() != nil,
		ClinicID:           account.ClinicID,
		Clinic:             account.Clinic,
		Email:              account.Email,
		Verified:           account.Verified,
		MFA:                account.MFA,
		Linked:             account.Linked,
		Roles:              account.Roles,
		HasClinic:          account.MembershipActive,
		OpenAlertCount:     snap.OpenAlerts,
		ClinicDashboard:    true,
		DashboardSnap:      snap,
		DashboardFreshText: freshnessLabel(snap.Freshness, snap.RefreshedAt, loc),
		DashboardUpcoming:  upcoming,
	}
	if snap.RefreshedAt != nil {
		v.DashboardBalanceAsOf = snap.RefreshedAt.In(loc).Format("02/01/2006 15:04")
	}
	configureDashboardPoll(&v, "/dashboard/summary", snap.Month, snap.Freshness, attempt)
	return v, nil
}

func (a *app) clinicDashboard(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	v, err := a.buildClinicDashboardView(r, account, strings.TrimSpace(q.Get("month")), parsePollAttempt(q.Get("attempt")))
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "dashboard.clinic", err)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) clinicDashboardSummary(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	v, err := a.buildClinicDashboardView(r, account, strings.TrimSpace(q.Get("month")), parsePollAttempt(q.Get("attempt")))
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "dashboard.clinic_summary", err)
		return
	}
	renderFragment(w, http.StatusOK, "dashboard-summary", v)
}
