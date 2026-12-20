package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/hex"
	"estetica/internal/platform/web"
	_ "github.com/lib/pq"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func transportTLS() *tls.Config { return &tls.Config{MinVersion: tls.VersionTLS13} }
func main() {
	l := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	stop := func(m string) { l.Error(m); os.Exit(1) }
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		stop("configure DATABASE_URL")
	}
	db, e := sql.Open("postgres", dsn)
	if e != nil {
		stop("configuração inválida")
	}
	defer db.Close()
	db.SetMaxOpenConns(12)
	if db.Ping() != nil || web.Migrate(db) != nil {
		stop("falha ao preparar PostgreSQL")
	}
	if len(os.Args) > 1 {
		if os.Args[1] != "create-user" || len(os.Args) != 4 {
			stop("create-user CLINICA EMAIL, senha via stdin")
		}
		s := bufio.NewScanner(os.Stdin)
		if !s.Scan() || web.Create(db, os.Args[2], os.Args[3], s.Text()) != nil {
			stop("confira os dados, a senha e se o e-mail já existe")
		}
		l.Info("conta criada")
		return
	}
	cert, key := os.Getenv("TLS_CERT_FILE"), os.Getenv("TLS_KEY_FILE")
	if (cert == "") != (key == "") {
		stop("configure certificado e chave TLS juntos")
	}
	if x := os.Getenv("MFA_KEY"); x != "" {
		v, e := hex.DecodeString(x)
		if e != nil || len(v) != 32 {
			stop("MFA_KEY deve conter 64 dígitos hexadecimais")
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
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
	servers := []*http.Server{{Addr: addr, TLSConfig: transportTLS(), Handler: web.New(db, l, cert != "" || os.Getenv("APP_ENV") != "local")}, {Addr: metrics, Handler: mux}}
	for _, srv := range servers {
		srv.ReadHeaderTimeout = 5 * time.Second
		srv.ReadTimeout = 10 * time.Second
		srv.WriteTimeout = 15 * time.Second
		srv.IdleTimeout = time.Minute
		go func() {
			l.Info("iniciando", "addr", srv.Addr)
			var e error
			if srv == servers[0] && cert != "" {
				e = srv.ListenAndServeTLS(cert, key)
			} else {
				e = srv.ListenAndServe()
			}
			if e != http.ErrServerClosed {
				stop("falha ao abrir porta")
			}
		}()
	}
	<-ctx.Done()
	end, c := context.WithTimeout(context.Background(), 10*time.Second)
	defer c()
	for _, srv := range servers {
		srv.Shutdown(end)
	}
}
