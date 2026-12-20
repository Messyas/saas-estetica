package web

import (
	"database/sql"
	"errors"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
	"net/http"
)

func (a *app) panel(w http.ResponseWriter, r *http.Request) {
	v := view{Mail: mailbox() != "", Google: googleConfig() != nil, Ready: vault() != nil, Account: r.URL.Path == "/account"}
	err := sql.ErrNoRows
	if key := token(r); key != nil {
		var account identity.AccountSummary
		account, err = a.store.Account(r.Context(), key)
		v.Clinic, v.Email, v.Verified, v.MFA, v.Linked = account.Clinic, account.Email, account.Verified, account.MFA, account.Linked
	}
	if errors.Is(err, sql.ErrNoRows) {
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Redirect", "/login")
			reject(w, fault.CodeInvalidSession, "auth.session", 401)
			return
		}
		http.Redirect(w, r, "/login", 303)
		return
	}
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "auth.session", err)
		return
	}
	render(w, 200, v)
}
