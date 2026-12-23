package clients

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
	"github.com/lib/pq"
)

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) Store { return Store{db: db} }

func AllowedSorts() []string { return []string{"recent", "name"} }

func (s Store) Create(ctx context.Context, clinicID, actorID int64, in Input) (int64, error) {
	const op = "clients.create"
	clean, err := validateInput(in)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var prof sql.NullInt64
	if clean.OwnerProfessionalID > 0 {
		prof = sql.NullInt64{Int64: clean.OwnerProfessionalID, Valid: true}
	}
	var retDate sql.NullString
	if clean.ReturnDueOn != "" {
		retDate = sql.NullString{String: clean.ReturnDueOn, Valid: true}
	}
	var id int64
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO clients(clinic_id, name, phone_e164, email, preferred_channel, marketing_consent, marketing_opt_out, owner_professional_id, return_due_on, notes, active)
VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, true)
RETURNING id`,
		clinicID, clean.Name, clean.Phone, clean.Email, clean.PreferredChannel, clean.MarketingConsent, clean.MarketingOptOut, prof, retDate, clean.Notes,
	).Scan(&id)
	if err != nil {
		var pg *pq.Error
		if errors.As(err, &pg) && pg.Code == "23503" {
			return 0, fault.New(fault.CodeResourceNotFound, op, 404, err)
		}
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'client.created','client',$3)`, clinicID, actor, id); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return id, nil
}

func (s Store) Update(ctx context.Context, clinicID, actorID, id int64, in Input) error {
	const op = "clients.update"
	clean, err := validateInput(in)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var prof sql.NullInt64
	if clean.OwnerProfessionalID > 0 {
		prof = sql.NullInt64{Int64: clean.OwnerProfessionalID, Valid: true}
	}
	var retDate sql.NullString
	if clean.ReturnDueOn != "" {
		retDate = sql.NullString{String: clean.ReturnDueOn, Valid: true}
	}
	res, err := tx.ExecContext(
		ctx,
		`UPDATE clients
SET name=$3, phone_e164=$4, email=$5, preferred_channel=$6, marketing_consent=$7, marketing_opt_out=$8,
    owner_professional_id=$9, return_due_on=$10, notes=$11, updated_at=now()
WHERE clinic_id=$1 AND id=$2`,
		clinicID, id, clean.Name, clean.Phone, clean.Email, clean.PreferredChannel, clean.MarketingConsent, clean.MarketingOptOut, prof, retDate, clean.Notes,
	)
	if err != nil {
		var pg *pq.Error
		if errors.As(err, &pg) && pg.Code == "23503" {
			return fault.New(fault.CodeResourceNotFound, op, 404, err)
		}
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if n == 0 {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'client.updated','client',$3)`, clinicID, actor, id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) SetActive(ctx context.Context, clinicID, actorID, id int64, active bool) error {
	const op = "clients.set_active"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `UPDATE clients SET active=$3, updated_at=now() WHERE clinic_id=$1 AND id=$2 AND active <> $3`, clinicID, id, active)
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if n == 0 {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM clients WHERE clinic_id=$1 AND id=$2)`, clinicID, id).Scan(&exists); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if !exists {
			return fault.New(fault.CodeResourceNotFound, op, 404, nil)
		}
		return nil
	}
	action := "client.archived"
	if active {
		action = "client.restored"
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,$3,'client',$4)`, clinicID, actor, action, id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

// Header excludes phone, email and notes. Only the existing channel flags are included.
func (s Store) Header(ctx context.Context, clinicID, id int64) (Detail, error) {
	var d Detail
	err := s.db.QueryRowContext(ctx, `SELECT id,name,active,coalesce(to_char(return_due_on,'YYYY-MM-DD'),''),preferred_channel,marketing_consent,marketing_opt_out
 FROM clients WHERE clinic_id=$1 AND id=$2`, clinicID, id).Scan(&d.ID, &d.Name, &d.Active, &d.ReturnDueOn, &d.PreferredChannel, &d.MarketingConsent, &d.MarketingOptOut)
	if errors.Is(err, sql.ErrNoRows) {
		return Detail{}, fault.New(fault.CodeResourceNotFound, "clients.header", 404, nil)
	}
	if err != nil {
		return Detail{}, fault.New(fault.CodeDatabaseQueryFailed, "clients.header", 503, err)
	}
	return d, nil
}

func (s Store) GetDetail(ctx context.Context, clinicID, id int64) (Detail, error) {
	var d Detail
	var retDate sql.NullString
	err := s.db.QueryRowContext(
		ctx,
		`SELECT c.id, c.clinic_id, c.name, c.phone_e164, c.email, c.preferred_channel,
		        c.marketing_consent, c.marketing_opt_out,
		        COALESCE(c.owner_professional_id, 0), COALESCE(p.name, ''),
		        c.return_due_on::text, c.notes, c.active, c.created_at, c.updated_at
		 FROM clients c
		 LEFT JOIN professionals p ON p.clinic_id = c.clinic_id AND p.id = c.owner_professional_id
		 WHERE c.clinic_id = $1 AND c.id = $2`,
		clinicID, id,
	).Scan(
		&d.ID, &d.ClinicID, &d.Name, &d.PhoneE164, &d.Email, &d.PreferredChannel,
		&d.MarketingConsent, &d.MarketingOptOut,
		&d.OwnerProfessionalID, &d.OwnerProfessionalName,
		&retDate, &d.Notes, &d.Active, &d.CreatedAt, &d.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Detail{}, fault.New(fault.CodeResourceNotFound, "clients.get_detail", 404, nil)
	}
	if err != nil {
		return Detail{}, fault.New(fault.CodeDatabaseQueryFailed, "clients.get_detail", 503, err)
	}
	if retDate.Valid {
		d.ReturnDueOn = retDate.String
	}
	return d, nil
}

func (s Store) FindPotentialDuplicates(ctx context.Context, clinicID int64, phoneE164, email string, excludeID int64) ([]Summary, error) {
	phoneE164 = strings.TrimSpace(phoneE164)
	email = strings.ToLower(strings.TrimSpace(email))
	if phoneE164 == "" && email == "" {
		return nil, nil
	}
	var conds []string
	args := []any{clinicID, excludeID}
	if phoneE164 != "" {
		args = append(args, phoneE164)
		conds = append(conds, fmt.Sprintf("phone_e164 = $%d", len(args)))
	}
	if email != "" {
		args = append(args, email)
		conds = append(conds, fmt.Sprintf("email = $%d", len(args)))
	}
	query := fmt.Sprintf(
		`SELECT id, name, phone_e164, email, preferred_channel, active, created_at
		 FROM clients
		 WHERE clinic_id = $1 AND id <> $2 AND (%s)
		 ORDER BY id ASC
		 LIMIT 5`,
		strings.Join(conds, " OR "),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Summary
	for rows.Next() {
		var sm Summary
		if err := rows.Scan(&sm.ID, &sm.Name, &sm.PhoneE164, &sm.Email, &sm.PreferredChannel, &sm.Active, &sm.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sm)
	}
	return out, rows.Err()
}

func (s Store) ListPage(ctx context.Context, codec pagination.Codec, clinicID int64, roleScope string, f Filter) (Page, error) {
	const op = "clients.list_page"
	if f.Limit <= 0 {
		f.Limit = pagination.DefaultLimit
	}
	if f.Sort == "" {
		f.Sort = "recent"
	}
	if !slices.Contains(AllowedSorts(), f.Sort) {
		return Page{}, fault.New(fault.CodeInvalidSort, op, 400, nil)
	}
	status := strings.TrimSpace(f.Status)
	if status == "" {
		status = "active"
	}
	if status != "active" && status != "archived" && status != "all" {
		return Page{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	qStr := strings.TrimSpace(f.Query)
	scope := pagination.Scope{
		List:      "clients",
		ClinicID:  clinicID,
		RoleScope: roleScope,
		Sort:      f.Sort,
		FilterHash: pagination.FilterHash(map[string]string{
			"status":          status,
			"q":               strings.ToLower(qStr),
			"professional_id": strconv.FormatInt(f.ProfessionalID, 10),
		}),
	}

	var cur pagination.Cursor
	if f.Cursor != "" {
		var err error
		cur, err = codec.Decode(scope, f.Cursor)
		if err != nil {
			return Page{}, err
		}
	}

	args := []any{clinicID}
	where := []string{"clinic_id = $1"}
	switch status {
	case "active":
		where = append(where, "active = true")
	case "archived":
		where = append(where, "active = false")
	}
	if f.ProfessionalID > 0 {
		args = append(args, f.ProfessionalID)
		where = append(where, fmt.Sprintf("owner_professional_id = $%d", len(args)))
	}
	if qStr != "" {
		args = append(args, "%"+qStr+"%")
		idx := len(args)
		where = append(where, fmt.Sprintf("(name ILIKE $%d OR phone_e164 ILIKE $%d OR email ILIKE $%d)", idx, idx, idx))
	}

	backward := f.Dir == "before"
	var orderBy string
	switch f.Sort {
	case "name":
		if f.Cursor != "" {
			args = append(args, cur.Text, cur.ID)
			opSym := ">"
			if backward {
				opSym = "<"
			}
			where = append(where, fmt.Sprintf("(name, id) %s ($%d, $%d)", opSym, len(args)-1, len(args)))
		}
		if backward {
			orderBy = "name DESC, id DESC"
		} else {
			orderBy = "name ASC, id ASC"
		}
	default: // "recent"
		if f.Cursor != "" {
			args = append(args, cur.Time, cur.ID)
			opSym := "<"
			if backward {
				opSym = ">"
			}
			where = append(where, fmt.Sprintf("(created_at, id) %s ($%d, $%d)", opSym, len(args)-1, len(args)))
		}
		if backward {
			orderBy = "created_at ASC, id ASC"
		} else {
			orderBy = "created_at DESC, id DESC"
		}
	}

	args = append(args, f.Limit+1)
	query := fmt.Sprintf(
		`SELECT id, name, phone_e164, email, preferred_channel, active, created_at
		 FROM clients
		 WHERE %s
		 ORDER BY %s
		 LIMIT $%d`,
		strings.Join(where, " AND "),
		orderBy,
		len(args),
	)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return Page{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()

	var items []Summary
	for rows.Next() {
		var sm Summary
		if err := rows.Scan(&sm.ID, &sm.Name, &sm.PhoneE164, &sm.Email, &sm.PreferredChannel, &sm.Active, &sm.CreatedAt); err != nil {
			return Page{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		items = append(items, sm)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	hasExtra := len(items) > f.Limit
	if hasExtra {
		items = items[:f.Limit]
	}
	if backward {
		slices.Reverse(items)
	}

	page := Page{Items: items, Limit: f.Limit, Sort: f.Sort}
	switch f.Dir {
	case "after":
		page.HasPrev = len(items) > 0
		page.HasNext = hasExtra
	case "before":
		page.HasPrev = hasExtra
		page.HasNext = len(items) > 0
	default:
		page.HasPrev = false
		page.HasNext = hasExtra
	}
	if page.HasPrev && len(items) > 0 {
		first := items[0]
		tok, err := codec.Encode(scope, pagination.Cursor{Time: first.CreatedAt, Text: first.Name, ID: first.ID})
		if err != nil {
			return Page{}, err
		}
		page.PrevCursor = tok
	}
	if page.HasNext && len(items) > 0 {
		last := items[len(items)-1]
		tok, err := codec.Encode(scope, pagination.Cursor{Time: last.CreatedAt, Text: last.Name, ID: last.ID})
		if err != nil {
			return Page{}, err
		}
		page.NextCursor = tok
	}
	return page, nil
}
