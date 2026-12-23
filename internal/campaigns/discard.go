package campaigns

import (
	"context"
	"database/sql"
	"errors"

	"estetica/internal/platform/fault"
	"github.com/lib/pq"
)

func (s Store) DiscardDraft(ctx context.Context, clinicID, actorID, id int64) error {
	const op = "campaigns.discard_draft"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()
	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM campaigns WHERE clinic_id=$1 AND id=$2 AND deleted_at IS NULL FOR UPDATE`, clinicID, id).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if status != StatusDraft {
		return fault.New(fault.CodeInvalidCampaignState, op, 409, nil)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM campaign_occurrences WHERE clinic_id=$1 AND campaign_id=$2`, clinicID, id); err != nil {
		return discardCampaignError(op, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM campaigns WHERE clinic_id=$1 AND id=$2`, clinicID, id); err != nil {
		return discardCampaignError(op, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		VALUES($1,$2,'campaign.draft_discarded','campaign',$3)`, clinicID, nullableInt64(actorID), id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func discardCampaignError(op string, err error) error {
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return fault.New(fault.CodeInvalidCampaignState, op, 409, err)
	}
	return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
}

// Delete soft-deletes a campaign in any state, cancels pending tasks and queued emails,
// and keeps historical sales, appointments, and contacts intact for auditing.
func (s Store) Delete(ctx context.Context, clinicID, actorID, id int64) error {
	const op = "campaigns.delete"
	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(
		ctx,
		`UPDATE campaigns SET deleted_at=$3, updated_at=$3
		 WHERE clinic_id=$1 AND id=$2 AND deleted_at IS NULL`,
		clinicID, id, now,
	)
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if n == 0 {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE campaign_tasks SET status='cancelled', skip_reason='campaign_deleted', updated_at=$3
		 WHERE clinic_id=$1 AND campaign_id=$2 AND status IN ('pending','opened')`,
		clinicID, id, now,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE email_outbox SET status='cancelled', last_error_code='campaign_deleted', lease_until=NULL, updated_at=$3
		 WHERE clinic_id=$1 AND campaign_id=$2 AND status='queued'`,
		clinicID, id, now,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1,$2,'campaign.deleted','campaign',$3)`,
		clinicID, nullableInt64(actorID), id,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}
