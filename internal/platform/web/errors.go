package web

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"

	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func report(w http.ResponseWriter, issue *fault.Error) {
	logger := slog.Default()
	if rw, ok := w.(*recorder); ok && rw.logger != nil {
		logger = rw.logger
	}
	attrs := append(issue.Attrs(), slog.String("request_id", w.Header().Get("X-Request-ID")))
	level := slog.LevelWarn
	if issue.Status >= 500 {
		level = slog.LevelError
	}
	logger.LogAttrs(context.Background(), level, "request_failed", attrs...)
}

func respond(w http.ResponseWriter, issue *fault.Error) {
	w.Header().Set("X-Error-Code", string(issue.Code))
	report(w, issue)
	http.Error(w, publicMessage(issue.Code, issue.Status), issue.Status)
}

func renderError(w http.ResponseWriter, issue *fault.Error, v view) {
	w.Header().Set("X-Error-Code", string(issue.Code))
	report(w, issue)
	v.Error = publicMessage(issue.Code, issue.Status)
	render(w, issue.Status, v)
}

func reject(w http.ResponseWriter, code fault.Code, op string, status int) {
	if status == 401 || status == 429 {
		rejected.Add(1)
	}
	respond(w, fault.New(code, op, status, nil))
}

func unavailable(w http.ResponseWriter, code fault.Code, op string, cause error) {
	respond(w, fault.New(code, op, http.StatusServiceUnavailable, cause))
}

func queryFailure(w http.ResponseWriter, err error, code fault.Code, op string, status int) {
	if errors.Is(err, sql.ErrNoRows) {
		reject(w, code, op, status)
		return
	}
	unavailable(w, fault.CodeDatabaseQueryFailed, op, err)
}

// A deferred rollback also runs after a successful commit. ErrTxDone is expected.
func rollback(w http.ResponseWriter, tx *identity.Tx, op string) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		report(w, fault.New(fault.CodeTransactionRollbackFailed, op, 503, err))
	}
}
