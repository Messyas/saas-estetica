package web

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"time"

	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

type app struct {
	store  identity.Store
	secure bool
	slots  chan bool
	logger *slog.Logger
}

func New(db *sql.DB, log *slog.Logger, secure bool) http.Handler {
	a := app{store: identity.NewStore(db), secure: secure, slots: make(chan bool, 4), logger: log}
	m := http.NewServeMux()
	for _, name := range []string{"ui.css", "theme.js", "htmx.min.js"} {
		m.HandleFunc("GET /assets/"+name, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, files, "assets/"+name) })
	}
	m.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, c := context.WithTimeout(r.Context(), 2*time.Second)
		defer c()
		if err := db.PingContext(ctx); err != nil {
			unavailable(w, fault.CodeDatabaseUnavailable, "database.ping", err)
			return
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		render(w, 200, view{Mail: mailbox() != "", Google: googleConfig() != nil})
	})
	m.HandleFunc("POST /login", a.login)
	m.HandleFunc("POST /logout", a.logout)
	m.HandleFunc("GET /{$}", a.panel)
	m.HandleFunc("GET /account", a.panel)
	m.HandleFunc("POST /account/clinic", a.switchClinic)
	m.HandleFunc("GET /team", a.team)
	m.HandleFunc("POST /team", a.teamCreate)
	m.HandleFunc("POST /team/{id}/roles", a.teamRoles)
	m.HandleFunc("POST /team/{id}/disable", a.teamDisable)
	m.HandleFunc("POST /team/{id}/enable", a.teamEnable)
	m.HandleFunc("GET /admin/dashboard", a.adminDashboard)
	m.HandleFunc("GET /second-factor", func(w http.ResponseWriter, r *http.Request) { render(w, 200, view{Challenge: true}) })
	m.HandleFunc("POST /second-factor", a.security)
	m.HandleFunc("POST /security/{action}", a.security)
	for _, route := range []string{"GET /recover", "POST /recover", "POST /recover/confirm", "POST /email/send", "POST /email/confirm"} {
		m.HandleFunc(route, a.mail)
	}
	m.HandleFunc("GET /google", func(w http.ResponseWriter, r *http.Request) { a.googleStart(w, r, nil) })
	m.HandleFunc("GET /google/callback", a.googleFinish)
	return protect(m, log)
}
