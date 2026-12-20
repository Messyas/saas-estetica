package web

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func parseFormRoles(r *http.Request) identity.Roles {
	return identity.Roles{
		Owner:    r.PostForm.Get("role_owner") == "on",
		Operator: r.PostForm.Get("role_operator") == "on",
		Finance:  r.PostForm.Get("role_finance") == "on",
	}
}

func (a *app) baseClinicView(account identity.AccountSummary) view {
	alertCount := 0
	alertCountUnknown := false
	if account.ClinicID > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		n, err := a.alerts.CountOpen(ctx, account.ClinicID)
		cancel()
		if err != nil {
			alertCountUnknown = true
			if a.logger != nil {
				a.logger.Warn("alert_count_unavailable", "clinic_id", account.ClinicID, "error_code", "DATABASE_QUERY_FAILED")
			}
		} else {
			alertCount = n
		}
	}
	return view{
		Mail:                  mailbox() != "",
		Google:                googleConfig() != nil,
		Ready:                 vault() != nil,
		ClinicID:              account.ClinicID,
		Clinic:                account.Clinic,
		Email:                 account.Email,
		Verified:              account.Verified,
		MFA:                   account.MFA,
		Linked:                account.Linked,
		Roles:                 account.Roles,
		HasClinic:             account.MembershipActive,
		OpenAlertCount:        alertCount,
		OpenAlertCountUnknown: alertCountUnknown,
	}
}

func (a *app) switchClinic(w http.ResponseWriter, r *http.Request) {
	_, ok := a.loadSession(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "account.switch_clinic", http.StatusBadRequest)
		return
	}
	clinicID, err := strconv.ParseInt(r.PostForm.Get("clinic_id"), 10, 64)
	if err != nil || clinicID <= 0 {
		reject(w, fault.CodeInvalidForm, "account.switch_clinic", http.StatusBadRequest)
		return
	}
	err = a.store.SwitchSessionClinic(r.Context(), token(r), clinicID)
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, fault.CodeForbidden, "account.switch_clinic", http.StatusForbidden)
		return
	}
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "account.switch_clinic", err)
		return
	}
	http.Redirect(w, r, "/account", http.StatusSeeOther)
}

func (a *app) team(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "team.view", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	members, err := a.store.ListMembers(r.Context(), account.ClinicID)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "team.list", err)
		return
	}
	v := a.baseClinicView(account)
	v.Team = true
	v.Members = members
	render(w, http.StatusOK, v)
}

func (a *app) teamRenderError(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, issue *fault.Error) {
	members, err := a.store.ListMembers(r.Context(), account.ClinicID)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "team.list", err)
		return
	}
	v := a.baseClinicView(account)
	v.Team = true
	v.Members = members
	renderError(w, issue, v)
}

func (a *app) teamCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "team.create", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "team.create", http.StatusBadRequest)
		return
	}
	// Never read or accept any platform_admin field from clinic forms.
	roles := parseFormRoles(r)
	if !roles.Valid() {
		a.teamRenderError(w, r, account, fault.New(fault.CodeInvalidRole, "team.create", http.StatusBadRequest, nil))
		return
	}
	select {
	case a.slots <- true:
		defer func() { <-a.slots }()
	default:
		unavailable(w, fault.CodeAuthCapacityExceeded, "team.create", nil)
		return
	}
	_, err := a.store.CreateMember(r.Context(), account.ClinicID, account.AccountID, r.PostForm.Get("email"), r.PostForm.Get("password"), roles)
	if err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			if issue.Status >= 500 {
				respond(w, issue)
				return
			}
			a.teamRenderError(w, r, account, issue)
			return
		}
		unavailable(w, fault.CodeAccountCreateFailed, "team.create", err)
		return
	}
	http.Redirect(w, r, "/team", http.StatusSeeOther)
}

func (a *app) teamRoles(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "team.update_roles", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	targetID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || targetID <= 0 {
		reject(w, fault.CodeInvalidForm, "team.update_roles", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "team.update_roles", http.StatusBadRequest)
		return
	}
	roles := parseFormRoles(r)
	if !roles.Valid() {
		a.teamRenderError(w, r, account, fault.New(fault.CodeInvalidRole, "team.update_roles", http.StatusBadRequest, nil))
		return
	}
	if err := a.store.UpdateMemberRoles(r.Context(), account.ClinicID, targetID, account.AccountID, roles); err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			if issue.Status >= 500 {
				respond(w, issue)
				return
			}
			a.teamRenderError(w, r, account, issue)
			return
		}
		unavailable(w, fault.CodeSecurityUpdateFailed, "team.update_roles", err)
		return
	}
	http.Redirect(w, r, "/team", http.StatusSeeOther)
}

func (a *app) teamToggle(w http.ResponseWriter, r *http.Request, active bool) {
	account, ok := a.requireClinicRole(w, r, "team.toggle_active", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	targetID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || targetID <= 0 {
		reject(w, fault.CodeInvalidForm, "team.toggle_active", http.StatusBadRequest)
		return
	}
	if err := a.store.SetMemberActive(r.Context(), account.ClinicID, targetID, account.AccountID, active); err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			if issue.Status >= 500 {
				respond(w, issue)
				return
			}
			a.teamRenderError(w, r, account, issue)
			return
		}
		unavailable(w, fault.CodeSecurityUpdateFailed, "team.toggle_active", err)
		return
	}
	http.Redirect(w, r, "/team", http.StatusSeeOther)
}

func (a *app) teamDisable(w http.ResponseWriter, r *http.Request) {
	a.teamToggle(w, r, false)
}

func (a *app) teamEnable(w http.ResponseWriter, r *http.Request) {
	a.teamToggle(w, r, true)
}
