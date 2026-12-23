package catalog

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"estetica/internal/platform/fault"
)

func (s Store) Professional(ctx context.Context, clinicID, id int64) (Professional, error) {
	const op = "catalog.professional"
	var p Professional
	err := s.db.QueryRowContext(ctx, `SELECT id, clinic_id, COALESCE(member_account_id,0), name, active
		FROM professionals WHERE clinic_id=$1 AND id=$2`, clinicID, id).
		Scan(&p.ID, &p.ClinicID, &p.MemberAccountID, &p.Name, &p.Active)
	return p, catalogReadError(op, err)
}

func (s Store) Item(ctx context.Context, clinicID, id int64) (Item, error) {
	const op = "catalog.item"
	var it Item
	err := s.db.QueryRowContext(ctx, `SELECT id, clinic_id, kind, name, price_cents, duration_minutes, session_count, active
		FROM catalog_items WHERE clinic_id=$1 AND id=$2`, clinicID, id).
		Scan(&it.ID, &it.ClinicID, &it.Kind, &it.Name, &it.PriceCents, &it.DurationMinutes, &it.SessionCount, &it.Active)
	return it, catalogReadError(op, err)
}

func catalogReadError(op string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return nil
}

func (s Store) UpdateProfessional(ctx context.Context, clinicID, actorID, id int64, name string) error {
	const op = "catalog.update_professional"
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 160 {
		return fault.New(fault.CodeNameRequired, op, 400, nil)
	}
	return s.updateCatalog(ctx, op, clinicID, actorID, id, "professional", "professional.updated",
		`WITH changed AS (
		  UPDATE professionals SET name=$3 WHERE clinic_id=$1 AND id=$2 AND name IS DISTINCT FROM $3 RETURNING id
		) SELECT EXISTS (SELECT 1 FROM professionals WHERE clinic_id=$1 AND id=$2), EXISTS (SELECT 1 FROM changed)`, name)
}

func (s Store) UpdateItem(ctx context.Context, clinicID, actorID, id int64, in ItemInput) error {
	const op = "catalog.update_item"
	clean, err := ValidateItem(in)
	if err != nil {
		return err
	}
	// Kind is immutable because existing appointments and sale lines reference the item.
	return s.updateCatalog(ctx, op, clinicID, actorID, id, "catalog_item", "catalog_item.updated",
		`WITH changed AS (
		  UPDATE catalog_items SET name=$4, price_cents=$5, duration_minutes=$6, session_count=$7
		  WHERE clinic_id=$1 AND id=$2 AND kind=$3
		    AND (name, price_cents, duration_minutes, session_count) IS DISTINCT FROM ($4,$5,$6,$7)
		  RETURNING id
		) SELECT EXISTS (SELECT 1 FROM catalog_items WHERE clinic_id=$1 AND id=$2 AND kind=$3), EXISTS (SELECT 1 FROM changed)`,
		clean.Kind, clean.Name, clean.PriceCents, clean.DurationMinutes, clean.SessionCount)
}

// updateCatalog records a single audit event per actual catalog change, in the same transaction.
func (s Store) updateCatalog(ctx context.Context, op string, clinicID, actorID, id int64, resource, action, query string, values ...any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()
	args := append([]any{clinicID, id}, values...)
	var found, changed bool
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&found, &changed); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if !found {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if changed {
		var actor sql.NullInt64
		if actorID > 0 {
			actor = sql.NullInt64{Int64: actorID, Valid: true}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,$3,$4,$5)`, clinicID, actor, action, resource, id); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}
