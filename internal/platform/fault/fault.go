// Package fault defines structured errors without exposing private dependency messages.
package fault

import (
	"errors"
	"fmt"
	"log/slog"
)

type Error struct {
	Code      Code
	Operation string
	Status    int
	Cause     error
}

func New(code Code, operation string, status int, cause error) *Error {
	return &Error{Code: code, Operation: operation, Status: status, Cause: cause}
}

func (e *Error) Error() string { return e.Operation + ": " + string(e.Code) }
func (e *Error) Unwrap() error { return e.Cause }

// Attrs uses an allowlist. Driver/provider errors may contain credentials or PII.
func (e *Error) Attrs() []slog.Attr {
	attrs := []slog.Attr{slog.String("error_code", string(e.Code)), slog.String("operation", e.Operation), slog.Int("status", e.Status)}
	if e.Cause != nil {
		attrs = append(attrs, slog.String("cause_type", fmt.Sprintf("%T", e.Cause)))
		var dbError interface{ SQLState() string }
		if errors.As(e.Cause, &dbError) {
			attrs = append(attrs, slog.String("sqlstate", dbError.SQLState()))
		}
	}
	return attrs
}
