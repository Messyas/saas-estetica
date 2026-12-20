package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"estetica/internal/identity"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/web"

	_ "github.com/lib/pq"
)

func transportTLS() *tls.Config { return &tls.Config{MinVersion: tls.VersionTLS13} }

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, logger, os.Args[1:], os.Stdin); err != nil {
		logger.LogAttrs(context.Background(), slog.LevelError, "application_failed", err.Attrs()...)
		os.Exit(1)
	}
}

func run(ctx context.Context, logger *slog.Logger, args []string, input io.Reader) *fault.Error {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return fault.New(fault.CodeDatabaseURLRequired, "startup.config", 500, nil)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return fault.New(fault.CodeDatabaseConfigurationInvalid, "startup.database", 500, err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			logger.LogAttrs(context.Background(), slog.LevelError, "database_close_failed", fault.New(fault.CodeDatabaseCloseFailed, "shutdown.database", 500, err).Attrs()...)
		}
	}()
	db.SetMaxOpenConns(12)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = db.PingContext(pingCtx)
	cancel()
	if err != nil {
		return fault.New(fault.CodeDatabaseUnavailable, "startup.database_ping", 503, err)
	}
	if err = database.Migrate(ctx, db); err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			return issue
		}
		return fault.New(fault.CodeSchemaMigrationFailed, "startup.migrate", 500, err)
	}
	if len(args) > 0 {
		if len(args) != 3 || args[0] != "create-user" {
			return fault.New(fault.CodeInvalidCommandArguments, "cli.create_user", 400, nil)
		}
		scanner := bufio.NewScanner(input)
		if !scanner.Scan() {
			return fault.New(fault.CodePasswordInputRequired, "cli.read_password", 400, scanner.Err())
		}
		if err = identity.NewStore(db).Create(ctx, args[1], args[2], scanner.Text()); err != nil {
			var issue *fault.Error
			if errors.As(err, &issue) {
				return issue
			}
			return fault.New(fault.CodeAccountCreateFailed, "cli.create_user", 500, err)
		}
		logger.Info("account_created")
		return nil
	}
	cert, key := os.Getenv("TLS_CERT_FILE"), os.Getenv("TLS_KEY_FILE")
	if (cert == "") != (key == "") {
		return fault.New(fault.CodeTLSPairRequired, "startup.config", 500, nil)
	}
	if x := os.Getenv("MFA_KEY"); x != "" {
		value, err := hex.DecodeString(x)
		if err != nil || len(value) != 32 {
			return fault.New(fault.CodeMFAKeyInvalid, "startup.config", 500, err)
		}
	}
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	metrics := os.Getenv("METRICS_ADDR")
	if metrics == "" {
		metrics = "127.0.0.1:9091"
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", web.Metrics)
	servers := []*http.Server{
		{Addr: addr, TLSConfig: transportTLS(), Handler: web.New(db, logger, cert != "" || os.Getenv("APP_ENV") != "local")},
		{Addr: metrics, Handler: mux},
	}
	serverErrors := make(chan *fault.Error, len(servers))
	for _, srv := range servers {
		srv.ReadHeaderTimeout = 5 * time.Second
		srv.ReadTimeout = 10 * time.Second
		srv.WriteTimeout = 15 * time.Second
		srv.IdleTimeout = time.Minute
		go func() {
			logger.Info("server_starting", "addr", srv.Addr)
			var err error
			if srv == servers[0] && cert != "" {
				err = srv.ListenAndServeTLS(cert, key)
			} else {
				err = srv.ListenAndServe()
			}
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				serverErrors <- fault.New(fault.CodeServerListenFailed, "server.listen", 500, err)
			}
		}()
	}
	var result *fault.Error
	select {
	case <-ctx.Done():
	case result = <-serverErrors:
	}
	end, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, srv := range servers {
		if err := srv.Shutdown(end); err != nil {
			issue := fault.New(fault.CodeServerShutdownFailed, "shutdown.http", 500, err)
			logger.LogAttrs(end, slog.LevelError, "server_shutdown_failed", issue.Attrs()...)
			if closeErr := srv.Close(); closeErr != nil {
				logger.LogAttrs(end, slog.LevelError, "server_close_failed", fault.New(fault.CodeServerCloseFailed, "shutdown.http", 500, closeErr).Attrs()...)
			}
			if result == nil {
				result = issue
			}
		}
	}
	return result
}
