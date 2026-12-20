package web

import (
	"net/http"

	"estetica/internal/platform/fault"
)

func (a *app) panel(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/account" {
		account, ok := a.loadSession(w, r)
		if !ok {
			return
		}
		v := a.baseClinicView(account)
		v.Account = true
		clinics, err := a.store.ListAccountClinics(r.Context(), account.AccountID)
		if err != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "account.list_clinics", err)
			return
		}
		v.Clinics = clinics
		render(w, http.StatusOK, v)
		return
	}
	account, ok := a.loadSession(w, r)
	if !ok {
		return
	}
	if !account.MembershipActive {
		if account.Platform.Admin {
			target := "/admin/dashboard"
			if !account.MFA {
				target = "/account"
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
			return
		}
		reject(w, fault.CodeMembershipInactive, "authz.clinic", http.StatusForbidden)
		return
	}
	render(w, http.StatusOK, a.baseClinicView(account))
}
