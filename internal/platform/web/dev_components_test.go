package web

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestDevComponentsRouteGuardedByLocalEnv(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	h := New(nil, logger, false)

	t.Setenv("APP_ENV", "production")
	wProd := httptest.NewRecorder()
	h.ServeHTTP(wProd, httptest.NewRequest(http.MethodGet, "/_dev/components", nil))
	if wProd.Code != http.StatusNotFound {
		t.Fatalf("expected 404 outside local env, got %d", wProd.Code)
	}

	t.Setenv("APP_ENV", "local")
	wLocal := httptest.NewRecorder()
	h.ServeHTTP(wLocal, httptest.NewRequest(http.MethodGet, "/_dev/components", nil))
	if wLocal.Code != http.StatusOK || !strings.Contains(wLocal.Body.String(), "Biblioteca de componentes") {
		t.Fatalf("expected 200 dev components showcase in local env, got %d", wLocal.Code)
	}
}
