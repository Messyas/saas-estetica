package web

import (
	"crypto/rand"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"estetica/internal/platform/fault"
)

type recorder struct {
	http.ResponseWriter
	code      int
	logger    *slog.Logger
	committed bool
}

func (w *recorder) Unwrap() http.ResponseWriter { return w.ResponseWriter }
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
func protect(mux *http.ServeMux, log *slog.Logger) http.Handler {
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reject(w, fault.CodeCrossOriginDenied, "http.origin", 403)
	}))
	h := protection.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := mux.Handler(r)
		if pattern == "" {
			// ServeMux distinguishes an unknown path from an unsupported method.
			probe := r.Clone(r.Context())
			var allowed []string
			for _, method := range []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
				probe.Method = method
				if _, p := mux.Handler(probe); p != "" {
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
		mux.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		start := time.Now()
		id := rand.Text()
		w.Header().Set("X-Request-ID", id)
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "private, no-store")
		}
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
