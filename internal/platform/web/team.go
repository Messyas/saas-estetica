package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func parseFormRoles(r *http.Request) identity.Roles {
	return identity.Roles{
		Owner:    r.PostForm.Get("role_owner") == "on",
		Operator: r.PostForm.Get("role_operator") == "on",
		Finance:  r.PostForm.Get("role_finance") == "on",
		Clinical: r.PostForm.Get("role_clinical") == "on",
	}
}

func readTeamFilters(r *http.Request) (q, role, status string) {
	firstNonEmpty := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(r.PostForm.Get(k)); v != "" {
				return v
			}
			if v := strings.TrimSpace(r.URL.Query().Get(k)); v != "" {
				return v
			}
		}
		return ""
	}
	return strings.TrimSpace(r.PostForm.Get("filter_q")), firstNonEmpty("filter_role", "role"), firstNonEmpty("filter_status", "status")
}

func filterMembers(all []identity.Member, q, role, status string) []identity.Member {
	q = strings.ToLower(strings.TrimSpace(q))
	role = strings.TrimSpace(role)
	status = strings.TrimSpace(status)
	out := make([]identity.Member, 0, len(all))
	for _, m := range all {
		if q != "" && !strings.Contains(strings.ToLower(m.Email), q) {
			continue
		}
		switch role {
		case "owner":
			if !m.Roles.Owner {
				continue
			}
		case "operator":
			if !m.Roles.Operator {
				continue
			}
		case "finance":
			if !m.Roles.Finance {
				continue
			}
		case "clinical":
			if !m.Roles.Clinical {
				continue
			}
		}
		switch status {
		case "active":
			if !m.Active {
				continue
			}
		case "inactive":
			if m.Active {
				continue
			}
		}
		out = append(out, m)
	}
	return out
}

func setHXTriggerAfterSwap(w http.ResponseWriter, closeOverlay bool, toastMsg, toastKind string) {
	payload := map[string]any{}
	if closeOverlay {
		payload["closeOverlay"] = map[string]any{}
	}
	if toastMsg != "" {
		payload["showToast"] = map[string]string{"message": toastMsg, "kind": toastKind}
	}
	if len(payload) == 0 {
		return
	}
	if b, err := json.Marshal(payload); err == nil {
		w.Header().Set("HX-Trigger-After-Swap", string(b))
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

func (a *app) buildTeamTableView(ctx context.Context, account identity.AccountSummary, q, role, status string) (view, error) {
	all, err := a.store.ListMembers(ctx, account.ClinicID)
	if err != nil {
		return view{}, err
	}
	filtered := filterMembers(all, q, role, status)
	v := a.baseClinicView(account)
	v.Team = true
	v.TeamCount = len(all)
	v.TeamFilteredCount = len(filtered)
	v.TeamHasFilter = q != "" || role != "" || status != ""
	v.TeamQuery = q
	v.TeamRole = role
	v.TeamStatus = status
	v.Members = filtered
	return v, nil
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
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			reject(w, fault.CodeInvalidForm, "team.search", http.StatusBadRequest)
			return
		}
	}
	fq, frole, fstatus := readTeamFilters(r)
	v, err := a.buildTeamTableView(r.Context(), account, fq, frole, fstatus)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "team.list", err)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) teamNewPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "team.new", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	v := a.baseClinicView(account)
	v.TeamNew = true
	v.TeamFormRoles.Operator = true
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "team-create-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) teamRolesPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "team.roles_form", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	targetID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || targetID <= 0 {
		reject(w, fault.CodeInvalidForm, "team.roles_form", http.StatusBadRequest)
		return
	}
	all, err := a.store.ListMembers(r.Context(), account.ClinicID)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "team.list", err)
		return
	}
	var target *identity.Member
	for i := range all {
		if all[i].AccountID == targetID {
			target = &all[i]
			break
		}
	}
	if target == nil {
		reject(w, fault.CodeResourceNotFound, "team.roles_form", http.StatusNotFound)
		return
	}
	v := a.baseClinicView(account)
	v.TeamRolesPage = true
	v.TeamTarget = *target
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "team-roles-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) teamRenderError(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, issue *fault.Error) {
	fq, frole, fstatus := readTeamFilters(r)
	v, err := a.buildTeamTableView(r.Context(), account, fq, frole, fstatus)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "team.list", err)
		return
	}
	renderError(w, issue, v)
}

func (a *app) teamRenderTableSuccess(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, closeOverlay bool, toast string) {
	fq, frole, fstatus := readTeamFilters(r)
	v, err := a.buildTeamTableView(r.Context(), account, fq, frole, fstatus)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "team.list", err)
		return
	}
	setHXTriggerAfterSwap(w, closeOverlay, toast, "success")
	renderFragment(w, http.StatusOK, "team-table-oob", v)
}

func (a *app) renderTeamCreateFormError(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, email string, roles identity.Roles, issue *fault.Error) {
	v := a.baseClinicView(account)
	v.TeamFormEmail = email
	v.TeamFormRoles = roles
	msg := publicMessage(issue.Code, issue.Status)
	v.Error = msg
	switch issue.Code {
	case fault.CodeInvalidEmail, fault.CodeAccountAlreadyExists:
		v.TeamEmailError = msg
	case fault.CodePasswordPolicyViolation, fault.CodePasswordInputRequired:
		v.TeamPasswordError = msg
	case fault.CodeInvalidRole:
		v.TeamRolesError = msg
	}
	if r.Header.Get("HX-Request") != "true" {
		v.TeamNew = true
		renderError(w, issue, v)
		return
	}
	w.Header().Set("HX-Retarget", "#modal-dialog [data-dialog-body]")
	w.Header().Set("HX-Reswap", "innerHTML")
	w.Header().Set("X-Error-Code", string(issue.Code))
	w.Header().Set("X-Error-Fragment", "1")
	renderFragment(w, issue.Status, "team-create-form", v)
}

func (a *app) teamCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "team.create", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "team.create", http.StatusBadRequest)
		return
	}
	email := strings.TrimSpace(r.PostForm.Get("email"))
	roles := parseFormRoles(r)
	if !roles.Valid() {
		issue := fault.New(fault.CodeInvalidRole, "team.create", http.StatusBadRequest, nil)
		a.renderTeamCreateFormError(w, r, account, email, roles, issue)
		return
	}
	select {
	case a.slots <- true:
		defer func() { <-a.slots }()
	default:
		unavailable(w, fault.CodeAuthCapacityExceeded, "team.create", nil)
		return
	}
	_, err := a.store.CreateMember(r.Context(), account.ClinicID, account.AccountID, email, r.PostForm.Get("password"), roles)
	if err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			if issue.Status >= 500 {
				respond(w, issue)
				return
			}
			a.renderTeamCreateFormError(w, r, account, email, roles, issue)
			return
		}
		unavailable(w, fault.CodeAccountCreateFailed, "team.create", err)
		return
	}
	if isHTMX {
		a.teamRenderTableSuccess(w, r, account, true, "Membro adicionado com sucesso.")
		return
	}
	http.Redirect(w, r, "/team", http.StatusSeeOther)
}

func (a *app) renderTeamRolesFormError(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, targetID int64, roles identity.Roles, issue *fault.Error) {
	all, err := a.store.ListMembers(r.Context(), account.ClinicID)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "team.list", err)
		return
	}
	var target identity.Member
	for _, m := range all {
		if m.AccountID == targetID {
			target = m
			break
		}
	}
	v := a.baseClinicView(account)
	if target.AccountID == 0 {
		reject(w, fault.CodeResourceNotFound, "team.roles_form", 404)
		return
	}
	target.Roles = roles
	v.TeamTarget = target
	msg := publicMessage(issue.Code, issue.Status)
	v.Error = msg
	v.TeamRolesError = msg
	if r.Header.Get("HX-Request") != "true" {
		v.TeamRolesPage = true
		renderError(w, issue, v)
		return
	}
	w.Header().Set("HX-Retarget", "#modal-dialog [data-dialog-body]")
	w.Header().Set("HX-Reswap", "innerHTML")
	w.Header().Set("X-Error-Code", string(issue.Code))
	w.Header().Set("X-Error-Fragment", "1")
	renderFragment(w, issue.Status, "team-roles-form", v)
}

func (a *app) teamRoles(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "team.update_roles", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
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
		issue := fault.New(fault.CodeInvalidRole, "team.update_roles", http.StatusBadRequest, nil)
		a.renderTeamRolesFormError(w, r, account, targetID, roles, issue)
		return
	}
	if err := a.store.UpdateMemberRoles(r.Context(), account.ClinicID, targetID, account.AccountID, roles); err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			if issue.Status >= 500 {
				respond(w, issue)
				return
			}
			a.renderTeamRolesFormError(w, r, account, targetID, roles, issue)
			return
		}
		unavailable(w, fault.CodeSecurityUpdateFailed, "team.update_roles", err)
		return
	}
	if isHTMX {
		a.teamRenderTableSuccess(w, r, account, true, "Permissões atualizadas.")
		return
	}
	http.Redirect(w, r, "/team", http.StatusSeeOther)
}

func (a *app) teamToggle(w http.ResponseWriter, r *http.Request, active bool) {
	account, ok := a.requireClinicRole(w, r, "team.toggle_active", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	targetID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || targetID <= 0 {
		reject(w, fault.CodeInvalidForm, "team.toggle_active", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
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
			if isHTMX {
				setHXTriggerAfterSwap(w, false, publicMessage(issue.Code, issue.Status), "error")
				a.teamRenderError(w, r, account, issue)
				return
			}
			a.teamRenderError(w, r, account, issue)
			return
		}
		unavailable(w, fault.CodeSecurityUpdateFailed, "team.toggle_active", err)
		return
	}
	if isHTMX {
		msg := "Membro desativado."
		if active {
			msg = "Membro reativado."
		}
		a.teamRenderTableSuccess(w, r, account, true, msg)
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
