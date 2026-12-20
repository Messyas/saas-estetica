package web

import (
	"database/sql"
	"errors"
	"net/http"

	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func (a *app) loadSession(w http.ResponseWriter, r *http.Request) (identity.AccountSummary, bool) {
	key := token(r)
	if key == nil {
		a.unauthenticated(w, r)
		return identity.AccountSummary{}, false
	}
	account, err := a.store.Account(r.Context(), key)
	if errors.Is(err, sql.ErrNoRows) {
		a.unauthenticated(w, r)
		return identity.AccountSummary{}, false
	}
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "auth.session", err)
		return identity.AccountSummary{}, false
	}
	return account, true
}

func (a *app) unauthenticated(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/login")
		reject(w, fault.CodeInvalidSession, "auth.session", 401)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		reject(w, fault.CodeInvalidSession, "auth.session", 401)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (a *app) requireClinic(w http.ResponseWriter, r *http.Request) (identity.AccountSummary, bool) {
	account, ok := a.loadSession(w, r)
	if !ok {
		return identity.AccountSummary{}, false
	}
	if account.ClinicID <= 0 || !account.MembershipActive {
		reject(w, fault.CodeMembershipInactive, "authz.clinic", http.StatusForbidden)
		return identity.AccountSummary{}, false
	}
	return account, true
}

func (a *app) requireClinicRole(w http.ResponseWriter, r *http.Request, op string, allowed func(identity.Roles) bool) (identity.AccountSummary, bool) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return identity.AccountSummary{}, false
	}
	if !allowed(account.Roles) {
		reject(w, fault.CodeForbidden, op, http.StatusForbidden)
		return identity.AccountSummary{}, false
	}
	return account, true
}

func (a *app) requirePlatformAdmin(w http.ResponseWriter, r *http.Request, requireFinance bool) (identity.AccountSummary, bool) {
	account, ok := a.loadSession(w, r)
	if !ok {
		return identity.AccountSummary{}, false
	}
	if !account.Platform.Admin {
		reject(w, fault.CodeForbidden, "admin.authorize", http.StatusForbidden)
		return identity.AccountSummary{}, false
	}
	if !account.MFA {
		reject(w, fault.CodeMFARequired, "admin.require_mfa", http.StatusForbidden)
		return identity.AccountSummary{}, false
	}
	if requireFinance && !account.Platform.FinanceRead {
		reject(w, fault.CodeForbidden, "admin.authorize_finance", http.StatusForbidden)
		return identity.AccountSummary{}, false
	}
	return account, true
}
