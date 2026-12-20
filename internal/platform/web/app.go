package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"estetica/internal/platform/fault"
)

//go:generate sass --style=compressed --no-source-map scss/ui.scss assets/ui.css

//go:embed assets/* templates
var files embed.FS
var tmpl = template.Must(template.New("layout.html").Funcs(template.FuncMap{"stateLabel": stateLabel}).ParseFS(files, "templates/layout.html", "templates/components/*.html", "templates/pages/*.html"))

type app struct {
	db     *sql.DB
	secure bool
	slots  chan bool
	logger *slog.Logger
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

func render(w http.ResponseWriter, status int, v view) {
	var b bytes.Buffer
	if err := tmpl.Execute(&b, v); err != nil {
		unavailable(w, fault.CodeTemplateRenderFailed, "html.render", err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(b.Bytes()); err != nil {
		report(w, fault.New(fault.CodeResponseWriteFailed, "html.write", 503, err))
	}
}

var total, failures, micros, rejected atomic.Uint64

func Metrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	_, err := fmt.Fprintf(w, "studio_requests_total %d\nstudio_errors_total %d\nstudio_request_seconds_total %f\nstudio_login_rejections_total %d\n", total.Load(), failures.Load(), float64(micros.Load())/1e6, rejected.Load())
	if err != nil {
		report(w, fault.New(fault.CodeMetricsWriteFailed, "metrics.write", 503, err))
	}
}

type recorder struct {
	http.ResponseWriter
	code      int
	logger    *slog.Logger
	committed bool
}

func (w *recorder) WriteHeader(n int) {
	if w.committed {
		return
	}
	w.committed = true
	w.code = n
	w.ResponseWriter.WriteHeader(n)
}
func (w *recorder) Write(p []byte) (int, error) {
	if !w.committed {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}
func New(db *sql.DB, log *slog.Logger, secure bool) http.Handler {
	a := app{db, secure, make(chan bool, 4), log}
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
	m.HandleFunc("POST /logout", func(w http.ResponseWriter, r *http.Request) {
		if _, e := db.ExecContext(r.Context(), "DELETE FROM sessions WHERE token=$1", token(r)); e != nil {
			unavailable(w, fault.CodeSessionRevokeFailed, "auth.logout", e)
			return
		}
		a.cookie(w, "", -1)
		http.Redirect(w, r, "/login", 303)
	})
	panel := func(w http.ResponseWriter, r *http.Request) {
		v := view{Mail: mailbox() != "", Google: googleConfig() != nil, Ready: vault() != nil, Account: r.URL.Path == "/account"}
		err := sql.ErrNoRows
		if key := token(r); key != nil {
			err = db.QueryRowContext(r.Context(), `SELECT clinic,email,email_verified,factor IS NOT NULL,google_sub IS NOT NULL FROM accounts JOIN sessions ON accounts.id=sessions.account WHERE token=$1 AND NOT pending AND expires>now()`, key).Scan(&v.Clinic, &v.Email, &v.Verified, &v.MFA, &v.Linked)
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
	m.HandleFunc("GET /{$}", panel)
	m.HandleFunc("GET /account", panel)
	m.HandleFunc("GET /second-factor", func(w http.ResponseWriter, r *http.Request) { render(w, 200, view{Challenge: true}) })
	m.HandleFunc("POST /second-factor", a.security)
	m.HandleFunc("POST /security/{action}", a.security)
	for _, route := range []string{"GET /recover", "POST /recover", "POST /recover/confirm", "POST /email/send", "POST /email/confirm"} {
		m.HandleFunc(route, a.mail)
	}
	m.HandleFunc("GET /google", func(w http.ResponseWriter, r *http.Request) { a.googleStart(w, r, nil) })
	m.HandleFunc("GET /google/callback", a.googleFinish)
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reject(w, fault.CodeCrossOriginDenied, "http.origin", 403)
	}))
	h := protection.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := m.Handler(r)
		if pattern == "" {
			// ServeMux distinguishes an unknown path from an unsupported method.
			probe := r.Clone(r.Context())
			var allowed []string
			for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
				probe.Method = method
				if _, p := m.Handler(probe); p != "" {
					allowed = append(allowed, method)
				}
			}
			if len(allowed) > 0 {
				w.Header().Set("Allow", strings.Join(allowed, ", "))
				reject(w, fault.CodeMethodNotAllowed, "http.route", 405)
				return
			}
			reject(w, fault.CodeResourceNotFound, "http.route", 404)
			return
		}
		m.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		start := time.Now()
		id := rand.Text()
		w.Header().Set("X-Request-ID", id)
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		rw := &recorder{ResponseWriter: w, code: 200, logger: log}
		defer func() {
			if recovered := recover(); recovered != nil {
				if recovered == http.ErrAbortHandler {
					panic(recovered)
				}
				issue := fault.New(fault.CodeUnexpectedPanic, "http.handler", 500, nil)
				if rw.committed {
					report(rw, issue)
					panic(http.ErrAbortHandler)
				}
				respond(rw, issue)
			}
			d := time.Since(start).Microseconds()
			total.Add(1)
			micros.Add(uint64(d))
			if rw.code >= 500 {
				failures.Add(1)
			}
			log.Info("http_request", "request_id", id, "route", r.Pattern, "status", rw.code, "duration_us", d)
		}()
		h.ServeHTTP(rw, r)
	})
}
