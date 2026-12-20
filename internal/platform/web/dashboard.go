package web

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/platform/fault"
)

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
		return "Aguardando primeira consolidação"
	}
}

func (a *app) clinicDashboard(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	month := strings.TrimSpace(r.URL.Query().Get("month"))
	includeFinance := account.Roles.CanAccessFinance()
	now := time.Now()
	snap, err := dashboard.GetClinicDashboard(r.Context(), a.db, account.ClinicID, account.Timezone, month, now, includeFinance)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "dashboard.clinic", err)
		return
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
	render(w, http.StatusOK, v)
}
