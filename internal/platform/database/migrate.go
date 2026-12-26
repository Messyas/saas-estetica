// Package database owns schema changes and never depends on HTTP or UI.
package database

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"

	"estetica/internal/platform/fault"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migration source names are ordered and immutable after release.
var versions = []string{
	"0001_auth.sql",
	"0002_tenancy_and_roles.sql",
	"0003_catalog_and_clients.sql",
	"0004_appointments_and_projections.sql",
	"0005_billing_and_packages.sql",
	"0006_campaigns_and_messaging.sql",
	"0007_outbox_and_alerts.sql",
	"0008_financial_idempotency_and_worker.sql",
	"0009_campaign_materialization.sql",
	"0010_performance_indexes.sql",
	"0011_campaign_resume_cursor.sql",
	"0012_care.sql",
	"0013_media_queue.sql",
	"0014_client_timeline.sql",
	"0015_case_visits.sql",
	"0016_questionnaires.sql",
	"0017_intake_drafts.sql",
	"0018_alert_soft_delete.sql",
	"0019_campaign_soft_delete.sql",
	"0020_payment_card_methods.sql",
	"0021_payments_gateway.sql",
	"0022_clinical_access.sql",
	"0023_remote_intake_invites.sql",
	"0024_care_body_maps.sql",
	"0025_payments_v2_providers.sql",
	"0026_public_booking_and_postcare.sql",
	"0027_commercial_epic4.sql",
}

func Migrate(ctx context.Context, db *sql.DB) (result error) {
	const op = "database.migrate"
	fail := func(err error) error { return fault.New(fault.CodeSchemaMigrationFailed, op, 503, err) }
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fail(err)
	}
	defer func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			result = fail(errors.Join(result, err))
		}
	}()
	// Serialize migrations within each schema; tests use independent schemas.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(817523, hashtext(current_schema()))"); err != nil {
		return fail(err)
	}
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())"); err != nil {
		return fail(err)
	}
	for _, version := range versions {
		var applied bool
		if err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version=$1)", version).Scan(&applied); err != nil {
			return fail(err)
		}
		if applied {
			continue
		}
		source, err := migrations.ReadFile("migrations/" + version)
		if err != nil {
			return fail(err)
		}
		if _, err = tx.ExecContext(ctx, string(source)); err != nil {
			return fail(fmt.Errorf("migration %s: %w", version, err))
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations(version) VALUES ($1)", version); err != nil {
			return fail(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return fail(err)
	}
	return nil
}
