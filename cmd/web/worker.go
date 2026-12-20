package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/dashboard"
	"estetica/internal/messaging"
	"estetica/internal/platform/web"
)

type unconfiguredSender struct{}

func (unconfiguredSender) Send(_ context.Context, _ messaging.OutgoingEmail) error {
	return &messaging.SendError{Kind: messaging.SendErrTransient, Code: "smtp_not_configured"}
}

const defaultLocalSMTPFrom = "no-reply@estudio.local"

func configuredSender() messaging.Sender {
	addr := strings.TrimSpace(os.Getenv("SMTP_ADDR"))
	from := strings.TrimSpace(os.Getenv("SMTP_FROM"))
	if addr == "" && os.Getenv("APP_ENV") == "local" {
		addr = strings.TrimSpace(os.Getenv("MAILPIT_ADDR"))
		if addr != "" && from == "" {
			from = defaultLocalSMTPFrom
		}
	}
	if addr == "" || from == "" {
		return unconfiguredSender{}
	}
	return messaging.LocalSMTPSender{Addr: addr, From: from}
}

func workerTickInterval() time.Duration {
	if raw := os.Getenv("WORKER_TICK_SECONDS"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 3600 {
			return time.Duration(n) * time.Second
		}
	}
	return 5 * time.Second
}

func runWorkerTick(ctx context.Context, db *sql.DB, sender messaging.Sender, logger *slog.Logger) {
	tickCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	var processed int
	hadErr := false

	dw := dashboard.NewWorker(db, time.Now)
	if n, err := dw.ProcessOnce(tickCtx, 20); err != nil {
		hadErr = true
		logger.Warn("dashboard_worker_error", "error_code", "DATABASE_QUERY_FAILED")
	} else {
		processed += n
	}

	alStore := alerts.NewStore(db, time.Now)
	msgStore := messaging.NewStore(db, time.Now)
	if n, err := msgStore.ProcessBatch(tickCtx, sender, alStore, 20, 2*time.Minute); err != nil {
		hadErr = true
		logger.Warn("outbox_worker_error", "error_code", "DATABASE_QUERY_FAILED")
	} else {
		processed += n
	}

	rows, err := db.QueryContext(tickCtx, `SELECT id, timezone FROM clinics WHERE active=true ORDER BY id ASC LIMIT 50`)
	if err == nil {
		type cl struct {
			id int64
			tz string
		}
		var list []cl
		for rows.Next() {
			var c cl
			if rows.Scan(&c.id, &c.tz) == nil {
				list = append(list, c)
			}
		}
		rows.Close()
		now := time.Now()
		for _, c := range list {
			if err := alStore.EvaluateClinic(tickCtx, c.id, c.tz, now); err != nil {
				hadErr = true
			}
		}
	} else {
		hadErr = true
	}

	web.RecordWorkerCycle(processed, hadErr)
}

func startWorker(ctx context.Context, db *sql.DB, logger *slog.Logger) <-chan struct{} {
	done := make(chan struct{})
	interval := workerTickInterval()
	sender := configuredSender()
	go func() {
		defer close(done)
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				runWorkerTick(ctx, db, sender, logger)
			}
		}
	}()
	return done
}
