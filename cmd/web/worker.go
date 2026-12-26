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
	"estetica/internal/appointments"
	"estetica/internal/billing"
	"estetica/internal/campaigns"
	"estetica/internal/dashboard"
	"estetica/internal/messaging"
	"estetica/internal/payments"
	"estetica/internal/platform/paygateway/asaas"
	"estetica/internal/platform/paygateway/infinitepay"
	"estetica/internal/platform/web"
)

const (
	clinicCursorWorkerName = "clinic_maintenance"
	clinicBatchLimit       = 50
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

// processClinicBatch advances fairly through all active clinics using a persistent cursor in worker_cursors.
// A failure in one clinic is logged and recorded without blocking any other clinic in the batch.
func processClinicBatch(ctx context.Context, db *sql.DB, alStore alerts.Store, cpStore campaigns.Store, batchSize int, now time.Time, logger *slog.Logger) (int, bool, error) {
	if batchSize <= 0 {
		batchSize = clinicBatchLimit
	}
	var lastID int64
	err := db.QueryRowContext(ctx, `SELECT last_clinic_id FROM worker_cursors WHERE worker_name=$1`, clinicCursorWorkerName).Scan(&lastID)
	if err != nil && err != sql.ErrNoRows {
		return 0, true, err
	}

	type cl struct {
		id int64
		tz string
	}
	fetch := func(after int64) ([]cl, error) {
		rows, err := db.QueryContext(ctx, `SELECT id, timezone FROM clinics WHERE active=true AND id > $1 ORDER BY id ASC LIMIT $2`, after, batchSize)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []cl
		for rows.Next() {
			var c cl
			if err := rows.Scan(&c.id, &c.tz); err != nil {
				return nil, err
			}
			out = append(out, c)
		}
		return out, rows.Err()
	}

	list, err := fetch(lastID)
	if err != nil {
		return 0, true, err
	}
	if len(list) == 0 && lastID > 0 {
		lastID = 0
		list, err = fetch(0)
		if err != nil {
			return 0, true, err
		}
	}

	processed := 0
	hadErr := false
	nextCursor := lastID
	for _, c := range list {
		nextCursor = c.id
		if n, err := cpStore.ProcessDueCampaigns(ctx, c.id, c.tz, now); err != nil {
			hadErr = true
			if logger != nil {
				logger.Warn("campaign_worker_error", "clinic_id", c.id, "error_code", "DATABASE_QUERY_FAILED")
			}
		} else {
			processed += n
		}
		if err := alStore.EvaluateClinic(ctx, c.id, c.tz, now); err != nil {
			hadErr = true
			if logger != nil {
				logger.Warn("alerts_worker_error", "clinic_id", c.id, "error_code", "DATABASE_QUERY_FAILED")
			}
		}
		processed++
	}
	if len(list) < batchSize {
		nextCursor = 0
	}
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO worker_cursors(worker_name, last_clinic_id, updated_at)
		 VALUES($1, $2, $3)
		 ON CONFLICT (worker_name) DO UPDATE SET last_clinic_id = EXCLUDED.last_clinic_id, updated_at = EXCLUDED.updated_at`,
		clinicCursorWorkerName, nextCursor, now.UTC(),
	); err != nil {
		hadErr = true
		return processed, hadErr, err
	}
	return processed, hadErr, nil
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
	cpStore := campaigns.NewStore(db, time.Now)
	msgStore := messaging.NewStore(db, time.Now)
	if n, err := msgStore.ProcessBatch(tickCtx, sender, alStore, 20, 2*time.Minute); err != nil {
		hadErr = true
		logger.Warn("outbox_worker_error", "error_code", "DATABASE_QUERY_FAILED")
	} else {
		processed += n
	}

	if n, batchErr, err := processClinicBatch(tickCtx, db, alStore, cpStore, clinicBatchLimit, time.Now(), logger); err != nil {
		hadErr = true
		logger.Warn("clinic_batch_worker_error", "error_code", "DATABASE_QUERY_FAILED")
	} else {
		processed += n
		if batchErr {
			hadErr = true
		}
	}

	if payKey, err := payments.ParseKey(os.Getenv("PAYMENTS_KEY")); err == nil {
		payStore := payments.NewStore(payments.Config{
			DB:           db,
			Billing:      billing.NewStore(db, time.Now),
			Appointments: appointments.NewStore(db, time.Now),
			Key:          payKey,
			Gateways: map[string]payments.Gateway{
				payments.ProviderInfinitePay: infinitepay.NewClient("", nil),
				payments.ProviderAsaas:       asaas.NewClient("", "", nil),
			},
			AppURL:    os.Getenv("APP_URL"),
			AllowFake: false,
			Now:       time.Now,
		})
		if n, err := payStore.ReconcilePendingBatch(tickCtx, 10, 2*time.Minute); err != nil {
			hadErr = true
			logger.Warn("payments_reconcile_worker_error", "error_code", "DATABASE_QUERY_FAILED")
		} else {
			processed += n
		}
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
