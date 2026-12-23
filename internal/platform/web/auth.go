package web

import (
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"

	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func token(r *http.Request) []byte {
	c, e := r.Cookie("studio")
	if e != nil {
		return nil
	}
	return identity.Digest(c.Value)
}
func (a *app) cookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "studio", Value: value, MaxAge: age, Path: "/", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode})
}
func (a *app) login(w http.ResponseWriter, r *http.Request) {
	loginError := func(issue *fault.Error) {
		renderError(w, issue, view{Google: googleConfig() != nil, Mail: mailbox() != ""})
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.ParseForm() != nil {
		loginError(fault.New(fault.CodeInvalidForm, "auth.login", 400, nil))
		return
	}
	email, p := identity.Normalize(r.PostForm.Get("email")), r.PostForm.Get("password")
	ctx := r.Context()
	if issue := a.checkAttempts(r, "login:"+email); issue != nil {
		if issue.Status == http.StatusTooManyRequests {
			rejected.Add(1)
		}
		loginError(issue)
		return
	}
	select {
	case a.slots <- true:
		defer func() { <-a.slots }()
	default:
		loginError(fault.New(fault.CodeAuthCapacityExceeded, "auth.login", 503, nil))
		return
	}
	id, rev, salt, hash, err := a.store.Credentials(ctx, email)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		loginError(fault.New(fault.CodeDatabaseQueryFailed, "auth.lookup_account", 503, err))
		return
	}
	if subtle.ConstantTimeCompare(identity.Derive(p, salt), hash) != 1 || err != nil {
		rejected.Add(1)
		renderError(w, fault.New(fault.CodeInvalidCredentials, "auth.login", 401, nil), view{Google: googleConfig() != nil, Mail: mailbox() != ""})
		return
	}
	if err := a.store.ResetAttempts(ctx, identity.Digest("login:"+email)); err != nil {
		loginError(fault.New(fault.CodeRateLimitResetFailed, "auth.login", 503, err))
		return
	}
	a.issue(w, r, id, rev)
}
func (a *app) issue(w http.ResponseWriter, r *http.Request, id, rev int64) {
	v := rand.Text()
	tx, err := a.store.Begin(r.Context())
	if err != nil {
		unavailable(w, fault.CodeTransactionBeginFailed, "auth.issue_session", err)
		return
	}
	defer rollback(w, tx, "auth.issue_session")
	pending, err := tx.IssueSession(identity.Digest(v), id, rev)
	if err != nil {
		queryFailure(w, err, fault.CodeInvalidSession, "auth.issue_session", 401)
		return
	}
	if err = tx.RevokePrevious(token(r)); err != nil {
		unavailable(w, fault.CodeSessionRevokeFailed, "auth.rotate_session", err)
		return
	}
	if err = tx.Commit(); err != nil {
		unavailable(w, fault.CodeTransactionCommitFailed, "auth.issue_session", err)
		return
	}
	if pending {
		a.cookie(w, v, 300)
		http.Redirect(w, r, "/second-factor", 303)
		return
	}
	a.cookie(w, v, 28800)
	http.Redirect(w, r, "/", 303)
}
func (a *app) allow(w http.ResponseWriter, r *http.Request, key string) bool {
	if issue := a.checkAttempts(r, key); issue != nil {
		respond(w, issue)
		return false
	}
	return true
}

func (a *app) checkAttempts(r *http.Request, key string) *fault.Error {
	ctx := r.Context()
	n, err := a.store.IncrementAttempts(ctx, identity.Digest(key))
	if err != nil {
		return fault.New(fault.CodeRateLimitUpdateFailed, "auth.rate_limit", 503, err)
	}
	if n > 5 {
		return fault.New(fault.CodeRateLimitExceeded, "auth.rate_limit", 429, nil)
	}
	return nil
}

func (a *app) logout(w http.ResponseWriter, r *http.Request) {
	if e := a.store.Revoke(r.Context(), token(r)); e != nil {
		unavailable(w, fault.CodeSessionRevokeFailed, "auth.logout", e)
		return
	}
	a.cookie(w, "", -1)
	http.Redirect(w, r, "/login", 303)
}
