package web

import "net/http"

func (a *app) adminDashboard(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requirePlatformAdmin(w, r, false)
	if !ok {
		return
	}
	v := view{
		Admin:        true,
		AdminFinance: account.Platform.FinanceRead,
		HasClinic:    account.MembershipActive,
		Email:        account.Email,
		MFA:          account.MFA,
	}
	render(w, http.StatusOK, v)
}
