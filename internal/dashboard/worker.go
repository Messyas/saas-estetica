package dashboard

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"
)

type Worker struct {
	db            *sql.DB
	now           func() time.Time
	leaseDuration time.Duration
}

func NewWorker(db *sql.DB, now func() time.Time) Worker {
	if now == nil {
		now = time.Now
	}
	return Worker{db: db, now: now, leaseDuration: 30 * time.Second}
}

type dirtyJob struct {
	kind       string
	scopeKey   string
	bucketKey  string
	generation int64
}

func (w Worker) claim(ctx context.Context, limit int) ([]dirtyJob, error) {
	if limit <= 0 {
		limit = 20
	}
	now := w.now().UTC()
	leaseUntil := now.Add(w.leaseDuration)

	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	rows, err := tx.QueryContext(
		ctx,
		`WITH picked AS (
		   SELECT projection_kind, scope_key, bucket_key
		   FROM dashboard_dirty
		   WHERE next_attempt_at <= $1
		     AND (lease_until IS NULL OR lease_until <= $1)
		   ORDER BY requested_at ASC, projection_kind ASC, scope_key ASC, bucket_key ASC
		   LIMIT $2
		   FOR UPDATE SKIP LOCKED
		 )
		 UPDATE dashboard_dirty d
		 SET lease_until = $3, attempts = d.attempts + 1
		 FROM picked p
		 WHERE d.projection_kind = p.projection_kind
		   AND d.scope_key = p.scope_key
		   AND d.bucket_key = p.bucket_key
		 RETURNING d.projection_kind, d.scope_key, d.bucket_key, d.generation`,
		now, limit, leaseUntil,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []dirtyJob
	for rows.Next() {
		var j dirtyJob
		if err := rows.Scan(&j.kind, &j.scopeKey, &j.bucketKey, &j.generation); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return jobs, nil
}

func (w Worker) ProcessOnce(ctx context.Context, limit int) (int, error) {
	jobs, err := w.claim(ctx, limit)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, j := range jobs {
		var jobErr error
		switch j.kind {
		case KindClinicDaily:
			clinicID, parseErr := strconv.ParseInt(j.scopeKey, 10, 64)
			if parseErr != nil {
				jobErr = parseErr
			} else {
				_, jobErr = w.RecomputeClinicDaily(ctx, clinicID, j.bucketKey, j.generation)
			}
		case KindClinicMonthly:
			clinicID, parseErr := strconv.ParseInt(j.scopeKey, 10, 64)
			if parseErr != nil {
				jobErr = parseErr
			} else {
				_, jobErr = w.RecomputeClinicMonthly(ctx, clinicID, j.bucketKey, j.generation)
			}
		case KindAdminPeriod:
			_, jobErr = w.RecomputeAdminPeriod(ctx, j.scopeKey, j.bucketKey, j.generation)
		default:
			_, jobErr = w.acknowledgeIfGen(ctx, j.kind, j.scopeKey, j.bucketKey, j.generation)
		}
		if jobErr != nil {
			if recErr := w.recordFailure(ctx, j, jobErr); recErr != nil {
				return processed, recErr
			}
			continue
		}
		processed++
	}
	return processed, nil
}

func (w Worker) recordFailure(ctx context.Context, j dirtyJob, _ error) error {
	backoff := w.now().UTC().Add(30 * time.Second)
	_, err := w.db.ExecContext(
		ctx,
		`UPDATE dashboard_dirty SET lease_until = NULL, next_attempt_at = $4, error_code = 'RECOMPUTE_FAILED'
		 WHERE projection_kind = $1 AND scope_key = $2 AND bucket_key = $3 AND generation = $5`,
		j.kind, j.scopeKey, j.bucketKey, backoff, j.generation,
	)
	return err
}

func (w Worker) acknowledgeIfGen(ctx context.Context, kind, scope, bucket string, expectedGen int64) (bool, error) {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM dashboard_dirty WHERE projection_kind=$1 AND scope_key=$2 AND bucket_key=$3 AND generation=$4`, kind, scope, bucket, expectedGen)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return n == 1, nil
}

type apptCounts struct {
	scheduled int
	attended  int
	completed int
	noShow    int
	cancelled int
}

func queryApptCounts(ctx context.Context, q *sql.Tx, clinicID int64, startUTC, endUTC time.Time) (apptCounts, error) {
	var c apptCounts
	err := q.QueryRowContext(
		ctx,
		`SELECT count(*) FILTER (WHERE status <> 'rescheduled'),
		        count(*) FILTER (WHERE came_at IS NOT NULL),
		        count(*) FILTER (WHERE status = 'completed'),
		        count(*) FILTER (WHERE status = 'no_show'),
		        count(*) FILTER (WHERE status = 'cancelled')
		 FROM appointments
		 WHERE clinic_id = $1 AND start_at >= $2 AND start_at < $3`,
		clinicID, startUTC, endUTC,
	).Scan(&c.scheduled, &c.attended, &c.completed, &c.noShow, &c.cancelled)
	return c, err
}

type billingCounts struct {
	salesCount     int
	distinctBuyers int
	billedCents    int64
	receivedCents  int64
	refundedCents  int64
}

func queryBillingCounts(ctx context.Context, q *sql.Tx, clinicID int64, startUTC, endUTC time.Time) (billingCounts, error) {
	var b billingCounts
	err := q.QueryRowContext(
		ctx,
		`WITH sale_net AS (
		   SELECT s.id, s.client_id,
		          s.net_cents - COALESCE((SELECT SUM(a.amount_cents) FROM financial_adjustments a WHERE a.clinic_id=s.clinic_id AND a.sale_id=s.id AND a.kind='return'), 0) AS eff_net
		   FROM sales s
		   WHERE s.clinic_id=$1 AND s.status='confirmed' AND s.confirmed_at >= $2 AND s.confirmed_at < $3
		 )
		 SELECT COUNT(*) FILTER (WHERE eff_net > 0),
		        COUNT(DISTINCT client_id) FILTER (WHERE eff_net > 0),
		        COALESCE(SUM(eff_net), 0)
		 FROM sale_net`,
		clinicID, startUTC, endUTC,
	).Scan(&b.salesCount, &b.distinctBuyers, &b.billedCents)
	if err != nil {
		return b, err
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_cents), 0) FROM payments WHERE clinic_id=$1 AND received_at >= $2 AND received_at < $3`, clinicID, startUTC, endUTC).Scan(&b.receivedCents); err != nil {
		return b, err
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_cents), 0) FROM financial_adjustments WHERE clinic_id=$1 AND kind='refund' AND effective_at >= $2 AND effective_at < $3`, clinicID, startUTC, endUTC).Scan(&b.refundedCents); err != nil {
		return b, err
	}
	return b, nil
}

func (w Worker) clinicTimezone(ctx context.Context, tx *sql.Tx, clinicID int64) (string, error) {
	var tz string
	err := tx.QueryRowContext(ctx, `SELECT timezone FROM clinics WHERE id=$1`, clinicID).Scan(&tz)
	if errors.Is(err, sql.ErrNoRows) {
		return "America/Manaus", nil
	}
	return tz, err
}

func (w Worker) RecomputeClinicDaily(ctx context.Context, clinicID int64, localDate string, expectedGen int64) (bool, error) {
	scope := strconv.FormatInt(clinicID, 10)
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var currentGen int64
	err = tx.QueryRowContext(
		ctx,
		`SELECT generation FROM dashboard_dirty WHERE projection_kind=$1 AND scope_key=$2 AND bucket_key=$3 FOR UPDATE`,
		KindClinicDaily, scope, localDate,
	).Scan(&currentGen)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && currentGen != expectedGen) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	tz, err := w.clinicTimezone(ctx, tx, clinicID)
	if err != nil {
		return false, err
	}
	loc := LoadLocation(tz)
	day, err := time.ParseInLocation("2006-01-02", localDate, loc)
	if err != nil {
		return false, err
	}
	startUTC := day.UTC()
	endUTC := day.AddDate(0, 0, 1).UTC()
	c, err := queryApptCounts(ctx, tx, clinicID, startUTC, endUTC)
	if err != nil {
		return false, err
	}
	b, err := queryBillingCounts(ctx, tx, clinicID, startUTC, endUTC)
	if err != nil {
		return false, err
	}
	now := w.now().UTC()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO dashboard_clinic_daily(clinic_id, local_date, appointments_scheduled, appointments_attended, appointments_completed, appointments_no_show, appointments_cancelled, sales_count, billed_cents, received_cents, refunded_cents, updated_at)
VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (clinic_id, local_date) DO UPDATE SET
  appointments_scheduled = excluded.appointments_scheduled,
  appointments_attended = excluded.appointments_attended,
  appointments_completed = excluded.appointments_completed,
  appointments_no_show = excluded.appointments_no_show,
  appointments_cancelled = excluded.appointments_cancelled,
  sales_count = excluded.sales_count,
  billed_cents = excluded.billed_cents,
  received_cents = excluded.received_cents,
  refunded_cents = excluded.refunded_cents,
  updated_at = excluded.updated_at`,
		clinicID, localDate, c.scheduled, c.attended, c.completed, c.noShow, c.cancelled, b.salesCount, b.billedCents, b.receivedCents, b.refundedCents, now,
	); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO dashboard_refresh_state(projection_kind, scope_key, bucket_key, published_generation, source_as_of, refreshed_at, status)
VALUES($1, $2, $3, $4, $5, $5, 'ready')
ON CONFLICT (projection_kind, scope_key, bucket_key) DO UPDATE SET
  published_generation = excluded.published_generation,
  source_as_of = excluded.source_as_of,
  refreshed_at = excluded.refreshed_at,
  status = 'ready'`,
		KindClinicDaily, scope, localDate, expectedGen, now,
	); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM dashboard_dirty WHERE projection_kind=$1 AND scope_key=$2 AND bucket_key=$3 AND generation=$4`, KindClinicDaily, scope, localDate, expectedGen); err != nil {
		return false, err
	}
	monthBucket := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, loc).Format("2006-01-02")
	if err := MarkDirtyTx(ctx, tx, KindAdminPeriod, "monthly", monthBucket); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (w Worker) RecomputeClinicMonthly(ctx context.Context, clinicID int64, monthStart string, expectedGen int64) (bool, error) {
	scope := strconv.FormatInt(clinicID, 10)
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var currentGen int64
	err = tx.QueryRowContext(
		ctx,
		`SELECT generation FROM dashboard_dirty WHERE projection_kind=$1 AND scope_key=$2 AND bucket_key=$3 FOR UPDATE`,
		KindClinicMonthly, scope, monthStart,
	).Scan(&currentGen)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && currentGen != expectedGen) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	tz, err := w.clinicTimezone(ctx, tx, clinicID)
	if err != nil {
		return false, err
	}
	loc := LoadLocation(tz)
	startDay, err := time.ParseInLocation("2006-01-02", monthStart, loc)
	if err != nil {
		return false, err
	}
	startUTC := startDay.UTC()
	endUTC := startDay.AddDate(0, 1, 0).UTC()
	c, err := queryApptCounts(ctx, tx, clinicID, startUTC, endUTC)
	if err != nil {
		return false, err
	}
	b, err := queryBillingCounts(ctx, tx, clinicID, startUTC, endUTC)
	if err != nil {
		return false, err
	}
	var receivableCents, overdueCents int64
	asOfLocalDate := w.now().In(loc).Format("2006-01-02")
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUM(amount_cents - paid_cents - cancelled_cents), 0),
		        COALESCE(SUM(amount_cents - paid_cents - cancelled_cents) FILTER (WHERE due_on < $2), 0)
		 FROM installments WHERE clinic_id=$1`,
		clinicID, asOfLocalDate,
	).Scan(&receivableCents, &overdueCents); err != nil {
		return false, err
	}
	now := w.now().UTC()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO dashboard_clinic_monthly(clinic_id, month_start, appointments_scheduled, appointments_attended, appointments_completed, appointments_no_show, appointments_cancelled, sales_count, distinct_buyers, billed_cents, received_cents, refunded_cents, receivable_cents, overdue_cents, updated_at)
VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (clinic_id, month_start) DO UPDATE SET
  appointments_scheduled = excluded.appointments_scheduled,
  appointments_attended = excluded.appointments_attended,
  appointments_completed = excluded.appointments_completed,
  appointments_no_show = excluded.appointments_no_show,
  appointments_cancelled = excluded.appointments_cancelled,
  sales_count = excluded.sales_count,
  distinct_buyers = excluded.distinct_buyers,
  billed_cents = excluded.billed_cents,
  received_cents = excluded.received_cents,
  refunded_cents = excluded.refunded_cents,
  receivable_cents = excluded.receivable_cents,
  overdue_cents = excluded.overdue_cents,
  updated_at = excluded.updated_at`,
		clinicID, monthStart, c.scheduled, c.attended, c.completed, c.noShow, c.cancelled, b.salesCount, b.distinctBuyers, b.billedCents, b.receivedCents, b.refundedCents, receivableCents, overdueCents, now,
	); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO dashboard_refresh_state(projection_kind, scope_key, bucket_key, published_generation, source_as_of, refreshed_at, status)
VALUES($1, $2, $3, $4, $5, $5, 'ready')
ON CONFLICT (projection_kind, scope_key, bucket_key) DO UPDATE SET
  published_generation = excluded.published_generation,
  source_as_of = excluded.source_as_of,
  refreshed_at = excluded.refreshed_at,
  status = 'ready'`,
		KindClinicMonthly, scope, monthStart, expectedGen, now,
	); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM dashboard_dirty WHERE projection_kind=$1 AND scope_key=$2 AND bucket_key=$3 AND generation=$4`, KindClinicMonthly, scope, monthStart, expectedGen); err != nil {
		return false, err
	}
	if err := MarkDirtyTx(ctx, tx, KindAdminPeriod, "monthly", monthStart); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (w Worker) RecomputeAdminPeriod(ctx context.Context, periodKind, periodStart string, expectedGen int64) (bool, error) {
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	var currentGen int64
	err = tx.QueryRowContext(
		ctx,
		`SELECT generation FROM dashboard_dirty WHERE projection_kind=$1 AND scope_key=$2 AND bucket_key=$3 FOR UPDATE`,
		KindAdminPeriod, periodKind, periodStart,
	).Scan(&currentGen)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && currentGen != expectedGen) {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var activeClinics, inactiveClinics, activeMembers int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE active), count(*) FILTER (WHERE NOT active) FROM clinics`).Scan(&activeClinics, &inactiveClinics); err != nil {
		return false, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT count(DISTINCT account_id) FROM memberships WHERE active`).Scan(&activeMembers); err != nil {
		return false, err
	}
	var apptTotal, attendedTotal, completedTotal int
	var billed, received, receivable int64
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUM(appointments_scheduled), 0),
		        COALESCE(SUM(appointments_attended), 0),
		        COALESCE(SUM(appointments_completed), 0),
		        COALESCE(SUM(billed_cents), 0),
		        COALESCE(SUM(received_cents - refunded_cents), 0),
		        COALESCE(SUM(receivable_cents), 0)
		 FROM dashboard_clinic_monthly
		 WHERE month_start = $1`,
		periodStart,
	).Scan(&apptTotal, &attendedTotal, &completedTotal, &billed, &received, &receivable); err != nil {
		return false, err
	}

	now := w.now().UTC()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO dashboard_admin_period(period_kind, period_start, dimension_key, active_clinics, inactive_clinics, active_members, appointments_total, attended_total, completed_total, billed_cents, received_cents, receivable_cents, updated_at)
VALUES($1, $2, 'all', $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
ON CONFLICT (period_kind, period_start, dimension_key) DO UPDATE SET
  active_clinics = excluded.active_clinics,
  inactive_clinics = excluded.inactive_clinics,
  active_members = excluded.active_members,
  appointments_total = excluded.appointments_total,
  attended_total = excluded.attended_total,
  completed_total = excluded.completed_total,
  billed_cents = excluded.billed_cents,
  received_cents = excluded.received_cents,
  receivable_cents = excluded.receivable_cents,
  updated_at = excluded.updated_at`,
		periodKind, periodStart, activeClinics, inactiveClinics, activeMembers, apptTotal, attendedTotal, completedTotal, billed, received, receivable, now,
	); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO dashboard_refresh_state(projection_kind, scope_key, bucket_key, published_generation, source_as_of, refreshed_at, status)
VALUES($1, $2, $3, $4, $5, $5, 'ready')
ON CONFLICT (projection_kind, scope_key, bucket_key) DO UPDATE SET
  published_generation = excluded.published_generation,
  source_as_of = excluded.source_as_of,
  refreshed_at = excluded.refreshed_at,
  status = 'ready'`,
		KindAdminPeriod, periodKind, periodStart, expectedGen, now,
	); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM dashboard_dirty WHERE projection_kind=$1 AND scope_key=$2 AND bucket_key=$3 AND generation=$4`, KindAdminPeriod, periodKind, periodStart, expectedGen); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
