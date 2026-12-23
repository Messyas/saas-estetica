package catalog

import (
	"context"
	"database/sql"
	"strings"

	"estetica/internal/platform/fault"
)

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) Store { return Store{db: db} }

func (s Store) CreateProfessional(ctx context.Context, clinicID, actorID int64, name string, memberAccountID int64) (int64, error) {
	const op = "catalog.create_professional"
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 160 {
		return 0, fault.New(fault.CodeNameRequired, op, 400, nil)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var member sql.NullInt64
	if memberAccountID > 0 {
		member = sql.NullInt64{Int64: memberAccountID, Valid: true}
	}
	var id int64
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO professionals(clinic_id, member_account_id, name, active) VALUES($1, $2, $3, true) RETURNING id`,
		clinicID, member, name,
	).Scan(&id)
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'professional.created','professional',$3)`, clinicID, actor, id); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return id, nil
}

func (s Store) ListProfessionals(ctx context.Context, clinicID int64, activeOnly bool) ([]Professional, error) {
	scope := ""
	if activeOnly {
		scope = "active"
	}
	return s.listProfessionals(ctx, clinicID, scope)
}

func (s Store) ListArchivedProfessionals(ctx context.Context, clinicID int64) ([]Professional, error) {
	return s.listProfessionals(ctx, clinicID, "archived")
}

func (s Store) listProfessionals(ctx context.Context, clinicID int64, scope string) ([]Professional, error) {
	query := `SELECT id, clinic_id, COALESCE(member_account_id, 0), name, active FROM professionals WHERE clinic_id = $1`
	if scope == "active" {
		query += ` AND active`
	} else if scope == "archived" {
		query += ` AND NOT active`
	}
	query += ` ORDER BY active DESC, name ASC, id ASC`
	rows, err := s.db.QueryContext(ctx, query, clinicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Professional
	for rows.Next() {
		var p Professional
		if err := rows.Scan(&p.ID, &p.ClinicID, &p.MemberAccountID, &p.Name, &p.Active); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s Store) SetProfessionalActive(ctx context.Context, clinicID, actorID, id int64, active bool) error {
	action := "professional.archived"
	if active {
		action = "professional.restored"
	}
	return s.updateCatalog(ctx, "catalog.set_professional_active", clinicID, actorID, id, "professional", action,
		`WITH changed AS (
		  UPDATE professionals SET active=$3 WHERE clinic_id=$1 AND id=$2 AND active<>$3 RETURNING id
		) SELECT EXISTS (SELECT 1 FROM professionals WHERE clinic_id=$1 AND id=$2), EXISTS (SELECT 1 FROM changed)`, active)
}

func (s Store) CreateItem(ctx context.Context, clinicID, actorID int64, in ItemInput) (int64, error) {
	const op = "catalog.create_item"
	clean, err := ValidateItem(in)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var id int64
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO catalog_items(clinic_id, kind, name, price_cents, duration_minutes, session_count, active)
VALUES($1, $2, $3, $4, $5, $6, true) RETURNING id`,
		clinicID, clean.Kind, clean.Name, clean.PriceCents, clean.DurationMinutes, clean.SessionCount,
	).Scan(&id)
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'catalog_item.created','catalog_item',$3)`, clinicID, actor, id); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return id, nil
}

func (s Store) ListItems(ctx context.Context, clinicID int64, activeOnly bool) ([]Item, error) {
	scope := ""
	if activeOnly {
		scope = "active"
	}
	return s.listItems(ctx, clinicID, scope)
}

func (s Store) ListArchivedItems(ctx context.Context, clinicID int64) ([]Item, error) {
	return s.listItems(ctx, clinicID, "archived")
}

func (s Store) listItems(ctx context.Context, clinicID int64, scope string) ([]Item, error) {
	query := `SELECT id, clinic_id, kind, name, price_cents, duration_minutes, session_count, active FROM catalog_items WHERE clinic_id = $1`
	if scope == "active" {
		query += ` AND active`
	} else if scope == "archived" {
		query += ` AND NOT active`
	}
	query += ` ORDER BY active DESC, kind ASC, name ASC, id ASC`
	rows, err := s.db.QueryContext(ctx, query, clinicID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.ClinicID, &it.Kind, &it.Name, &it.PriceCents, &it.DurationMinutes, &it.SessionCount, &it.Active); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s Store) SetItemActive(ctx context.Context, clinicID, actorID, id int64, active bool) error {
	action := "catalog_item.archived"
	if active {
		action = "catalog_item.restored"
	}
	return s.updateCatalog(ctx, "catalog.set_item_active", clinicID, actorID, id, "catalog_item", action,
		`WITH changed AS (
		  UPDATE catalog_items SET active=$3 WHERE clinic_id=$1 AND id=$2 AND active<>$3 RETURNING id
		) SELECT EXISTS (SELECT 1 FROM catalog_items WHERE clinic_id=$1 AND id=$2), EXISTS (SELECT 1 FROM changed)`, active)
}
