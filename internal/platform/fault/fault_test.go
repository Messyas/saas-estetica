package fault

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

type privateDriverError struct{}

func (privateDriverError) Error() string    { return "password=private-secret email=private@example.org" }
func (privateDriverError) SQLState() string { return "23505" }

func TestErrorPreservesCauseWithoutDisclosingIt(t *testing.T) {
	cause := privateDriverError{}
	wrapped := fmt.Errorf("driver rejected private-secret: %w", cause)
	issue := New(CodeAccountAlreadyExists, "account.create", 409, wrapped)
	if !errors.Is(issue, cause) {
		t.Fatal("underlying cause lost")
	}
	var driverError privateDriverError
	if !errors.As(issue, &driverError) {
		t.Fatal("driver type lost")
	}
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).LogAttrs(context.Background(), slog.LevelError, "Operation failed", issue.Attrs()...)
	attrs := buf.String()
	for _, value := range []string{issue.Error(), attrs} {
		if strings.Contains(value, "private-secret") || strings.Contains(value, "private@example.org") {
			t.Fatal("private cause leaked")
		}
	}
	if !strings.Contains(attrs, "23505") || !strings.Contains(attrs, "ACCOUNT_ALREADY_EXISTS") {
		t.Fatal("missing safe diagnostics")
	}
}
