package appointments

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"estetica/internal/platform/fault"
)

func (s Store) UpdateDetails(ctx context.Context, clinicID, actorID, id, serviceID int64, notes string) error {
	const op = "appointments.update_details"
	notes = strings.TrimSpace(notes)
	if !utf8.ValidString(notes) || strings.ContainsRune(notes, 0) || utf8.RuneCountInString(notes) > 1000 {
		return fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var status, oldNotes string
	var oldServiceID int64
	err = tx.QueryRowContext(ctx, `SELECT status, service_id, notes FROM appointments WHERE clinic_id=$1 AND id=$2 FOR UPDATE`, clinicID, id).
		Scan(&status, &oldServiceID, &oldNotes)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if !CanEditDetails(status) {
		return fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}
	if serviceID == oldServiceID && notes == oldNotes {
		return nil
	}
	if serviceID != oldServiceID {
		var validID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM catalog_items WHERE clinic_id=$1 AND id=$2 AND kind='service' AND active FOR SHARE`, clinicID, serviceID).Scan(&validID)
		if errors.Is(err, sql.ErrNoRows) {
			return fault.New(fault.CodeInactiveReference, op, 409, nil)
		}
		if err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE appointments SET service_id=$3, notes=$4, updated_at=$5 WHERE clinic_id=$1 AND id=$2`, clinicID, id, serviceID, notes, s.now().UTC()); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		VALUES($1,$2,'appointment.updated','appointment',$3)`, clinicID, actorID, id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}
