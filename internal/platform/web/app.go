package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"
)

//go:generate sass --style=compressed --no-source-map scss/ui.scss assets/ui.css

//go:embed assets/* templates
var files embed.FS
var tmpl = template.Must(template.ParseFS(files, "templates/layout.html", "templates/components/*.html", "templates/pages/*.html"))

type app struct {
	db     *sql.DB
	secure bool
	slots  chan bool
}
type view struct {
	Mail, Verified, Recover               bool
	Google, MFA, Linked, Ready, Challenge bool
	Secret                                string
	Continue                              string
	Codes                                 []string
	Clinic, Email, Error                  string
	Account                               bool
	Demo                                  bool
	Rows                                  [][4]string
}

func fail(w http.ResponseWriter) { http.Error(w, "Serviço indisponível", 503) }
func render(w http.ResponseWriter, status int, v view) {
	var b bytes.Buffer
	if tmpl.Execute(&b, v) != nil {
		fail(w)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(b.Bytes())
}

var total, failures, micros, rejected atomic.Uint64

func Metrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	fmt.Fprintf(w, "studio_requests_total %d\nstudio_errors_total %d\nstudio_request_seconds_total %f\nstudio_login_rejections_total %d\n", total.Load(), failures.Load(), float64(micros.Load())/1e6, rejected.Load())
}

type recorder struct {
	http.ResponseWriter
	code int
}

func (w *recorder) WriteHeader(n int) { w.code = n; w.ResponseWriter.WriteHeader(n) }
func New(db *sql.DB, log *slog.Logger, secure bool) http.Handler {
	a := app{db, secure, make(chan bool, 4)}
	m := http.NewServeMux()
	for _, name := range []string{"ui.css", "theme.js", "htmx.min.js"} {
		m.HandleFunc("GET /assets/"+name, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, files, "assets/"+name) })
	}
	m.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, c := context.WithTimeout(r.Context(), 2*time.Second)
		defer c()
		if db.PingContext(ctx) != nil {
			fail(w)
			return
		}
		w.WriteHeader(204)
	})
	m.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		render(w, 200, view{Mail: mailbox() != "", Google: googleConfig() != nil})
	})
	m.HandleFunc("POST /login", a.login)
	m.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) {
		if _, e := db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token=$1", token(r)); e != nil {
			fail(w)
			return
		}
		a.cookie(w, "", -1)
		http.Redirect(w, r, "/login", 303)
	})
	panel := func(w http.ResponseWriter, r *http.Request) {
		v := view{Mail: mailbox() != "", Google: googleConfig() != nil, Ready: vault() != nil, Account: r.URL.Path == "/conta"}
		err := sql.ErrNoRows
		if key := token(r); key != nil {
			err = db.QueryRowContext(r.Context(), `SELECT clinic,email,email_verified,factor IS NOT NULL,google_sub IS NOT NULL FROM accounts JOIN sessions ON accounts.id=sessions.account WHERE token=$1 AND NOT pending AND expires>now()`, key).Scan(&v.Clinic, &v.Email, &v.Verified, &v.MFA, &v.Linked)
		}
		if err == sql.ErrNoRows {
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", "/login")
				w.WriteHeader(401)
				return
			}
			http.Redirect(w, r, "/login", 303)
			return
		}
		if err != nil {
			fail(w)
			return
		}
		render(w, 200, v)
	}
	m.HandleFunc("GET /{$}", panel)
	m.HandleFunc("GET /conta", panel)
	m.HandleFunc("GET /segundo-fator", func(w http.ResponseWriter, r *http.Request) { render(w, 200, view{Challenge: true}) })
	m.HandleFunc("POST /segundo-fator", a.security)
	m.HandleFunc("POST /seguranca/{action}", a.security)
	for _, route := range []string{"GET /recuperar", "POST /recuperar", "POST /recuperar/confirmar", "POST /email/enviar", "POST /email/confirmar"} {
		m.HandleFunc(route, a.mail)
	}
	m.HandleFunc("GET /google", func(w http.ResponseWriter, r *http.Request) { a.googleStart(w, r, nil) })
	m.HandleFunc("GET /google/callback", a.googleFinish)
	h := http.NewCrossOriginProtection().Handler(m)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		start := time.Now()
		id := rand.Text()
		w.Header().Set("X-Request-ID", id)
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		rw := &recorder{w, 200}
		h.ServeHTTP(rw, r)
		d := time.Since(start).Microseconds()
		total.Add(1)
		micros.Add(uint64(d))
		if rw.code >= 500 {
			failures.Add(1)
		}
		log.Info("http", "request_id", id, "route", r.Pattern, "status", rw.code, "duration_us", d)
	})
}
