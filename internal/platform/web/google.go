package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"estetica/internal/platform/fault"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/lib/pq"
	"golang.org/x/oauth2"
)

func googleConfig() *oauth2.Config {
	base := strings.TrimRight(os.Getenv("APP_URL"), "/")
	u, e := url.Parse(base)
	id, secret := os.Getenv("GOOGLE_CLIENT_ID"), os.Getenv("GOOGLE_CLIENT_SECRET")
	if id == "" || secret == "" || e != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")) {
		return nil
	}
	return &oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: base + "/google/callback", Scopes: []string{"openid", "email"}, Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token", AuthStyle: oauth2.AuthStyleInParams}}
}
func (a *app) googleStart(w http.ResponseWriter, r *http.Request, link []byte) {
	cfg := googleConfig()
	if cfg == nil {
		reject(w, fault.CodeOAuthNotConfigured, "oauth.start", 404)
		return
	}
	state, binding, nonce, verifier := rand.Text(), rand.Text(), rand.Text(), oauth2.GenerateVerifier()
	if _, err := a.db.ExecContext(r.Context(), "DELETE FROM oauth_flow WHERE expires<=now()"); err != nil {
		unavailable(w, fault.CodeOAuthCleanupFailed, "oauth.start", err)
		return
	}
	_, e := a.db.ExecContext(r.Context(), "INSERT INTO oauth_flow VALUES($1,$2,$3,$4,$5,now()+interval '5 minutes')", digest(state), digest(binding), verifier, nonce, link)
	if e != nil {
		unavailable(w, fault.CodeOAuthStateStoreFailed, "oauth.start", e)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "studio_flow", Value: binding, Path: "/google/callback", Secure: a.secure, HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 300})
	target := cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce), oauth2.SetAuthURLParam("prompt", "select_account"))
	if link != nil {
		render(w, 200, view{Continue: target})
		return
	}
	http.Redirect(w, r, target, 303)
}
func (a *app) googleFinish(w http.ResponseWriter, r *http.Request) {
	cfg := googleConfig()
	cookie, e := r.Cookie("studio_flow")
	q := r.URL.Query()
	if cfg == nil || e != nil || q.Get("code") == "" {
		reject(w, fault.CodeOAuthCallbackInvalid, "oauth.callback", 400)
		return
	}
	var nonce, verifier string
	var link []byte
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	e = a.db.QueryRowContext(ctx, "DELETE FROM oauth_flow WHERE state=$1 AND binding=$2 AND expires>now() RETURNING nonce,verifier,link", digest(q.Get("state")), digest(cookie.Value)).Scan(&nonce, &verifier, &link)
	if e != nil {
		queryFailure(w, e, fault.CodeOAuthStateInvalid, "oauth.consume_state", 400)
		return
	}
	t, e := cfg.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(verifier))
	if e != nil {
		unavailable(w, fault.CodeOAuthExchangeFailed, "oauth.exchange", e)
		return
	}
	raw, ok := t.Extra("id_token").(string)
	if !ok || raw == "" {
		reject(w, fault.CodeOAuthIdentityInvalid, "oauth.token_missing", 401)
		return
	}
	v := oidc.NewVerifier("https://accounts.google.com", oidc.NewRemoteKeySet(ctx, "https://www.googleapis.com/oauth2/v3/certs"), &oidc.Config{ClientID: cfg.ClientID, SupportedSigningAlgs: []string{oidc.RS256}})
	id, e := v.Verify(ctx, raw)
	var claims struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
	}
	if e != nil {
		reject(w, fault.CodeOAuthIdentityInvalid, "oauth.verify_token", 401)
		return
	}
	if e = id.Claims(&claims); e != nil {
		reject(w, fault.CodeOAuthIdentityInvalid, "oauth.decode_claims", 401)
		return
	}
	if id.Nonce != nonce || id.Subject == "" || !claims.Verified || claims.Email == "" {
		reject(w, fault.CodeOAuthIdentityInvalid, "oauth.validate_claims", 401)
		return
	}
	a.googleIdentity(w, r, link, id.Subject, normalize(claims.Email))
}
func (a *app) googleIdentity(w http.ResponseWriter, r *http.Request, link []byte, sub, email string) {
	var uid, rev int64
	if link != nil {
		if subtle.ConstantTimeCompare(token(r), link) != 1 {
			reject(w, fault.CodeOAuthLinkDenied, "oauth.check_binding", 401)
			return
		}
		res, e := a.db.ExecContext(r.Context(), `UPDATE accounts SET google_sub=$1,email_verified=true WHERE email=$2 AND google_sub IS NULL AND id IN (SELECT account FROM sessions WHERE token=$3 AND NOT pending AND expires>now())`, sub, email, link)
		if e != nil {
			var pg *pq.Error
			if errors.As(e, &pg) && pg.Code == "23505" {
				reject(w, fault.CodeOAuthLinkDenied, "oauth.link_unique", 401)
				return
			}
			unavailable(w, fault.CodeOAuthLinkFailed, "oauth.link", e)
			return
		}
		n, err := res.RowsAffected()
		if err != nil {
			unavailable(w, fault.CodeOAuthLinkFailed, "oauth.link_result", err)
			return
		}
		if n != 1 {
			reject(w, fault.CodeOAuthLinkDenied, "oauth.link", 401)
			return
		}
		http.Redirect(w, r, "/account", 303)
		return
	}
	if err := a.db.QueryRowContext(r.Context(), "SELECT id,revision FROM accounts WHERE google_sub=$1 AND email=$2", sub, email).Scan(&uid, &rev); err != nil {
		queryFailure(w, err, fault.CodeOAuthAccountNotLinked, "oauth.lookup_account", 401)
		return
	}
	a.issue(w, r, uid, rev)
}
