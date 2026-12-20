// Package dashboard owns incremental read-model invalidation and recomputation.
package dashboard

import (
	"context"
	"database/sql"
	"strconv"
	"time"
)

const (
	KindClinicDaily   = "clinic_daily"
	KindClinicMonthly = "clinic_monthly"
	KindClinicCurrent = "clinic_current"
	KindAdminPeriod   = "admin_period"
)

func LoadLocation(tz string) *time.Location {
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	if loc, err := time.LoadLocation("America/Manaus"); err == nil {
		return loc
	}
	return time.FixedZone("America/Manaus", -4*3600)
}

func MarkDirtyTx(ctx context.Context, tx *sql.Tx, kind, scopeKey, bucketKey string) error {
	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO dashboard_dirty(projection_kind, scope_key, bucket_key, generation, requested_at, next_attempt_at, lease_until, error_code)
VALUES($1, $2, $3, 1, now(), now(), NULL, '')
ON CONFLICT (projection_kind, scope_key, bucket_key) DO UPDATE SET
  generation = dashboard_dirty.generation + 1,
  requested_at = now(),
  next_attempt_at = now(),
  error_code = ''`,
		kind, scopeKey, bucketKey,
	)
	return err
}

func MarkClinicAppointmentBucketsTx(ctx context.Context, tx *sql.Tx, clinicID int64, timezone string, startAt time.Time) error {
	loc := LoadLocation(timezone)
	local := startAt.In(loc)
	day := local.Format("2006-01-02")
	month := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, loc).Format("2006-01-02")
	scope := strconv.FormatInt(clinicID, 10)
	if err := MarkDirtyTx(ctx, tx, KindClinicDaily, scope, day); err != nil {
		return err
	}
	return MarkDirtyTx(ctx, tx, KindClinicMonthly, scope, month)
}

func MarkClinicBillingBucketsTx(ctx context.Context, tx *sql.Tx, clinicID int64, timezone string, effectiveAt time.Time) error {
	return MarkClinicAppointmentBucketsTx(ctx, tx, clinicID, timezone, effectiveAt)
}
