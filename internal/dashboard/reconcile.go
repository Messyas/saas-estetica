package dashboard

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

type DriftReport struct {
	HadDrift bool
	Repaired bool
}

// ReconcileClinic compares monthly projection against independent source SQL outside HTTP handlers.
// When drift is found, it marks the bucket dirty and runs the worker to rebuild it.
func ReconcileClinic(ctx context.Context, db *sql.DB, clinicID int64, timezone, month string, now time.Time) (DriftReport, error) {
	if now.IsZero() {
		now = time.Now()
	}
	loc := LoadLocation(timezone)
	mStart, err := time.ParseInLocation("2006-01", month, loc)
	if err != nil {
		return DriftReport{}, err
	}
	mEnd := mStart.AddDate(0, 1, 0)
	monthStartKey := mStart.Format("2006-01-02")

	var refAppts int
	var refBilled int64
	if err := db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM appointments WHERE clinic_id=$1 AND start_at >= $2 AND start_at < $3`,
		clinicID, mStart.UTC(), mEnd.UTC(),
	).Scan(&refAppts); err != nil {
		return DriftReport{}, err
	}
	if err := db.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUM(s.net_cents - COALESCE((SELECT SUM(ad.amount_cents) FROM financial_adjustments ad WHERE ad.clinic_id=s.clinic_id AND ad.sale_id=s.id AND ad.kind='return'), 0)), 0)
		 FROM sales s WHERE s.clinic_id=$1 AND s.status='confirmed' AND s.confirmed_at >= $2 AND s.confirmed_at < $3`,
		clinicID, mStart.UTC(), mEnd.UTC(),
	).Scan(&refBilled); err != nil {
		return DriftReport{}, err
	}

	var projAppts int
	var projBilled int64
	err = db.QueryRowContext(
		ctx,
		`SELECT appointments_scheduled, billed_cents FROM dashboard_clinic_monthly WHERE clinic_id=$1 AND month_start=$2`,
		clinicID, monthStartKey,
	).Scan(&projAppts, &projBilled)
	if err == nil && projAppts == refAppts && projBilled == refBilled {
		return DriftReport{HadDrift: false, Repaired: false}, nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return DriftReport{HadDrift: true}, err
	}
	scope := strconv.FormatInt(clinicID, 10)
	if err := MarkDirtyTx(ctx, tx, KindClinicMonthly, scope, monthStartKey); err != nil {
		_ = tx.Rollback()
		return DriftReport{HadDrift: true}, err
	}
	if err := tx.Commit(); err != nil {
		return DriftReport{HadDrift: true}, err
	}
	w := NewWorker(db, func() time.Time { return time.Now().Add(time.Second) })
	if _, err := w.ProcessOnce(ctx, 20); err != nil {
		return DriftReport{HadDrift: true}, err
	}
	// Process cascading admin period bucket created by monthly publish.
	if _, err := w.ProcessOnce(ctx, 20); err != nil {
		return DriftReport{HadDrift: true, Repaired: false}, err
	}
	return DriftReport{HadDrift: true, Repaired: true}, nil
}

// ReconcileAdmin rebuilds the global admin period bucket from local projections.
func ReconcileAdmin(ctx context.Context, db *sql.DB, month string, now time.Time) (DriftReport, error) {
	if now.IsZero() {
		now = time.Now()
	}
	mStart, err := time.Parse("2006-01", month)
	if err != nil {
		return DriftReport{}, err
	}
	periodStart := mStart.Format("2006-01-02")
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return DriftReport{}, err
	}
	if err := MarkDirtyTx(ctx, tx, KindAdminPeriod, "monthly", periodStart); err != nil {
		_ = tx.Rollback()
		return DriftReport{}, err
	}
	if err := tx.Commit(); err != nil {
		return DriftReport{}, err
	}
	w := NewWorker(db, func() time.Time { return time.Now().Add(time.Second) })
	_, err = w.ProcessOnce(ctx, 20)
	return DriftReport{HadDrift: true, Repaired: err == nil}, err
}

// EnqueueRolloverBuckets marks current day/month buckets for all active clinics using keyset
// pagination so rollover updates overdue/date-sensitive read models beyond 200 clinics.
func EnqueueRolloverBuckets(ctx context.Context, db *sql.DB, now time.Time) error {
	if now.IsZero() {
		now = time.Now()
	}
	const batchSize = 200
	var lastID int64
	for {
		rows, err := db.QueryContext(ctx, `SELECT id, timezone FROM clinics WHERE active=true AND id > $1 ORDER BY id ASC LIMIT $2`, lastID, batchSize)
		if err != nil {
			return err
		}
		type cl struct {
			id int64
			tz string
		}
		var list []cl
		for rows.Next() {
			var c cl
			if err := rows.Scan(&c.id, &c.tz); err != nil {
				_ = rows.Close()
				return err
			}
			list = append(list, c)
		}
		rErr := rows.Err()
		_ = rows.Close()
		if rErr != nil {
			return rErr
		}
		if len(list) == 0 {
			break
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		for _, c := range list {
			if err := MarkClinicAppointmentBucketsTx(ctx, tx, c.id, c.tz, now); err != nil {
				_ = tx.Rollback()
				return err
			}
			lastID = c.id
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		if len(list) < batchSize {
			break
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	uNow := now.UTC()
	periodStart := time.Date(uNow.Year(), uNow.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
	if err := MarkDirtyTx(ctx, tx, KindAdminPeriod, "monthly", periodStart); err != nil {
		return err
	}
	return tx.Commit()
}
