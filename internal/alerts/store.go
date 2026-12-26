package alerts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

type Store struct {
	db  *sql.DB
	now func() time.Time
}

func NewStore(db *sql.DB, now func() time.Time) Store {
	if now == nil {
		now = time.Now
	}
	return Store{db: db, now: now}
}

func nullableInt64(v int64) sql.NullInt64 {
	if v > 0 {
		return sql.NullInt64{Int64: v, Valid: true}
	}
	return sql.NullInt64{}
}

func loadLocation(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

// UpsertOpen inserts a new alert deduplicated by (clinic_id, rule_key, occurrence_key).
// Existing snoozed or resolved occurrences are preserved and not reopened blindly.
func (s Store) UpsertOpen(ctx context.Context, clinicID int64, in UpsertInput) (int64, error) {
	const op = "alerts.upsert_open"
	if strings.TrimSpace(in.RuleKey) == "" || strings.TrimSpace(in.OccurrenceKey) == "" || strings.TrimSpace(in.EntityType) == "" || strings.TrimSpace(in.Reason) == "" {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	var due sql.NullTime
	if in.DueAt != nil {
		due = sql.NullTime{Time: in.DueAt.UTC(), Valid: true}
	}
	var id int64
	err := s.db.QueryRowContext(
		ctx,
		`INSERT INTO alerts(clinic_id, rule_key, occurrence_key, entity_type, entity_id, owner_professional_id, reason, due_at, status)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,'open')
		 ON CONFLICT (clinic_id, rule_key, occurrence_key) DO NOTHING
		 RETURNING id`,
		clinicID, in.RuleKey, in.OccurrenceKey, in.EntityType, in.EntityID, nullableInt64(in.OwnerProfessionalID), in.Reason, due,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if err := s.db.QueryRowContext(ctx, `SELECT id FROM alerts WHERE clinic_id=$1 AND rule_key=$2 AND occurrence_key=$3`, clinicID, in.RuleKey, in.OccurrenceKey).Scan(&id); err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		return id, nil
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return id, nil
}

func (s Store) ResolveByOccurrence(ctx context.Context, clinicID int64, ruleKey, occurrenceKey, reason string) error {
	now := s.now().UTC()
	_, err := s.db.ExecContext(
		ctx,
		`UPDATE alerts SET status='resolved', resolved_at=$4, resolved_reason=$5, updated_at=$4
		 WHERE clinic_id=$1 AND rule_key=$2 AND occurrence_key=$3 AND status <> 'resolved' AND deleted_at IS NULL`,
		clinicID, ruleKey, occurrenceKey, now, reason,
	)
	return err
}

func (s Store) Snooze(ctx context.Context, clinicID, actorID, id int64, until time.Time) error {
	const op = "alerts.snooze"
	now := s.now().UTC()
	if !until.After(now) {
		until = now.Add(24 * time.Hour)
	}
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE alerts SET status='snoozed', snoozed_until=$3, read_at=COALESCE(read_at,$4), updated_at=$4
		 WHERE clinic_id=$1 AND id=$2 AND status <> 'resolved' AND deleted_at IS NULL`,
		clinicID, id, until.UTC(), now,
	)
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if n == 0 {
		return fault.New(fault.CodeAlertNotFound, op, 404, nil)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'alert.snoozed','alert',$3)`, clinicID, nullableInt64(actorID), id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return nil
}

func (s Store) Resolve(ctx context.Context, clinicID, actorID, id int64, reason string) error {
	const op = "alerts.resolve"
	now := s.now().UTC()
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "manual"
	}
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE alerts SET status='resolved', resolved_at=$3, resolved_reason=$4, read_at=COALESCE(read_at,$3), updated_at=$3
		 WHERE clinic_id=$1 AND id=$2 AND deleted_at IS NULL`,
		clinicID, id, now, reason,
	)
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if n == 0 {
		return fault.New(fault.CodeAlertNotFound, op, 404, nil)
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'alert.resolved','alert',$3)`, clinicID, nullableInt64(actorID), id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return nil
}

// Delete soft-deletes an alert so it disappears from clinic listings and counts
// without letting subsequent EvaluateClinic ticks recreate the same occurrence.
func (s Store) Delete(ctx context.Context, clinicID, actorID, id int64) error {
	const op = "alerts.delete"
	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(
		ctx,
		`UPDATE alerts SET deleted_at=$3, read_at=COALESCE(read_at,$3), updated_at=$3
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
		return fault.New(fault.CodeAlertNotFound, op, 404, nil)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'alert.deleted','alert',$3)`, clinicID, nullableInt64(actorID), id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) CountOpen(ctx context.Context, clinicID int64) (int, error) {
	now := s.now().UTC()
	var n int
	err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM alerts
		 WHERE clinic_id=$1 AND deleted_at IS NULL AND (status='open' OR (status='snoozed' AND snoozed_until <= $2))`,
		clinicID, now,
	).Scan(&n)
	return n, err
}

func (s Store) EvaluateClinic(ctx context.Context, clinicID int64, tz string, now time.Time) error {
	if now.IsZero() {
		now = s.now()
	}
	loc := loadLocation(tz)
	todayLocal := now.In(loc).Format("2006-01-02")
	monthKey := now.In(loc).Format("2006-01")
	mStart := time.Date(now.In(loc).Year(), now.In(loc).Month(), 1, 0, 0, 0, 0, loc)
	mEnd := mStart.AddDate(0, 1, 0)
	nowUTC := now.UTC()

	var errs []error

	// Reopen expired snoozed alerts.
	if _, err := s.db.ExecContext(ctx, `UPDATE alerts SET status='open', updated_at=$2 WHERE clinic_id=$1 AND deleted_at IS NULL AND status='snoozed' AND snoozed_until <= $2`, clinicID, nowUTC); err != nil {
		errs = append(errs, err)
	}

	// 1. Overdue installments -> set-based insert + set-based auto-resolve (no LIMIT 200 truncation).
	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO alerts(clinic_id, rule_key, occurrence_key, entity_type, entity_id, owner_professional_id, reason, due_at, status)
		 SELECT i.clinic_id, $3, 'inst:' || i.id::text, 'installment', i.id, NULLIF(s.professional_id, 0),
		        'Parcela vencida em aberto', (i.due_on::timestamp AT TIME ZONE $4), 'open'
		 FROM installments i
		 JOIN sales s ON s.clinic_id = i.clinic_id AND s.id = i.sale_id
		 WHERE i.clinic_id = $1
		   AND s.status = 'confirmed'
		   AND i.due_on < $2
		   AND (i.amount_cents - i.paid_cents - i.cancelled_cents) > 0
		 ON CONFLICT (clinic_id, rule_key, occurrence_key) DO NOTHING`,
		clinicID, todayLocal, RulePaymentOverdue, loc.String(),
	); err != nil {
		errs = append(errs, err)
	}
	if _, err := s.db.ExecContext(
		ctx,
		`UPDATE alerts a
		 SET status = 'resolved', resolved_at = $4, resolved_reason = 'payment_settled', updated_at = $4
		 WHERE a.clinic_id = $1
		   AND a.rule_key = $2
		   AND a.status <> 'resolved'
		   AND a.deleted_at IS NULL
		   AND NOT EXISTS (
		     SELECT 1
		     FROM installments i
		     JOIN sales s ON s.clinic_id = i.clinic_id AND s.id = i.sale_id
		     WHERE i.clinic_id = a.clinic_id
		       AND 'inst:' || i.id::text = a.occurrence_key
		       AND s.status = 'confirmed'
		       AND i.due_on < $3
		       AND (i.amount_cents - i.paid_cents - i.cancelled_cents) > 0
		   )`,
		clinicID, RulePaymentOverdue, todayLocal, nowUTC,
	); err != nil {
		errs = append(errs, err)
	}

	// 2. Return due clients (set-based, no silent LIMIT 200).
	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO alerts(clinic_id, rule_key, occurrence_key, entity_type, entity_id, owner_professional_id, reason, due_at, status)
		 SELECT c.clinic_id, $3, 'client:' || c.id::text || ':' || c.return_due_on::text, 'client', c.id,
		        c.owner_professional_id, 'Retorno previsto vencido', (c.return_due_on::timestamp AT TIME ZONE $4), 'open'
		 FROM clients c
		 WHERE c.clinic_id = $1 AND c.active = true AND c.return_due_on IS NOT NULL AND c.return_due_on <= $2
		 ON CONFLICT (clinic_id, rule_key, occurrence_key) DO NOTHING`,
		clinicID, todayLocal, RuleReturnDue, loc.String(),
	); err != nil {
		errs = append(errs, err)
	}

	// 3. Recent no-shows (last 7 days, set-based, no silent LIMIT 100).
	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO alerts(clinic_id, rule_key, occurrence_key, entity_type, entity_id, owner_professional_id, reason, due_at, status)
		 SELECT a.clinic_id, $4, 'appt:' || a.id::text, 'appointment', a.id, NULLIF(a.professional_id, 0),
		        'Cliente faltou ao atendimento', a.start_at, 'open'
		 FROM appointments a
		 WHERE a.clinic_id = $1 AND a.status = 'no_show' AND a.start_at >= $2 AND a.start_at <= $3
		 ON CONFLICT (clinic_id, rule_key, occurrence_key) DO NOTHING`,
		clinicID, nowUTC.Add(-7*24*time.Hour), nowUTC, RuleNoShow,
	); err != nil {
		errs = append(errs, err)
	}

	// 4. Grouped no_buy_month alert (avoid spamming thousands of individual alerts).
	var noBuyCount int
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM clients c
		 WHERE c.clinic_id=$1 AND c.active=true
		   AND NOT EXISTS (
		     SELECT 1 FROM sales s
		     WHERE s.clinic_id=c.clinic_id AND s.client_id=c.id AND s.status='confirmed'
		       AND s.confirmed_at >= $2 AND s.confirmed_at < $3 AND s.net_cents > 0
		   )`,
		clinicID, mStart.UTC(), mEnd.UTC(),
	).Scan(&noBuyCount); err != nil {
		errs = append(errs, err)
	} else {
		occKey := "month:" + monthKey
		if noBuyCount > 0 {
			if _, err := s.UpsertOpen(ctx, clinicID, UpsertInput{
				RuleKey: RuleNoBuyMonth, OccurrenceKey: occKey,
				EntityType: "month", EntityID: 0,
				Reason: fmt.Sprintf("%d clientes ativos sem compra em %s", noBuyCount, monthKey),
			}); err != nil {
				errs = append(errs, err)
			}
		} else if err := s.ResolveByOccurrence(ctx, clinicID, RuleNoBuyMonth, occKey, "all_clients_bought"); err != nil {
			errs = append(errs, err)
		}
	}

	// 5. Grouped open campaign tasks alert.
	var openTasks int
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM campaign_tasks WHERE clinic_id=$1 AND status IN ('pending','opened')`,
		clinicID,
	).Scan(&openTasks); err != nil {
		errs = append(errs, err)
	} else {
		occKey := "open_tasks:" + todayLocal
		if openTasks > 0 {
			if _, err := s.UpsertOpen(ctx, clinicID, UpsertInput{
				RuleKey: RuleCampaignTaskOpen, OccurrenceKey: occKey,
				EntityType: "campaign_tasks", EntityID: 0,
				Reason: fmt.Sprintf("%d tarefas de campanha em aberto", openTasks),
			}); err != nil {
				errs = append(errs, err)
			}
		} else if err := s.ResolveByOccurrence(ctx, clinicID, RuleCampaignTaskOpen, occKey, "tasks_completed"); err != nil {
			errs = append(errs, err)
		}
	}

	// 6. Low stock supplies (set-based insert + auto-resolve when restocked or inactive).
	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO alerts(clinic_id, rule_key, occurrence_key, entity_type, entity_id, reason, status)
		 SELECT si.clinic_id, $3, 'supply:' || si.id::text, 'supply_item', si.id,
		        'Insumo com estoque abaixo do mínimo: ' || si.name, 'open'
		 FROM supply_items si
		 WHERE si.clinic_id = $1 AND si.active = true AND si.min_quantity > 0
		   AND COALESCE((
		     SELECT SUM(l.remaining_quantity)
		     FROM supply_lots l
		     WHERE l.clinic_id = si.clinic_id AND l.supply_id = si.id
		       AND l.remaining_quantity > 0
		       AND (l.expires_on IS NULL OR l.expires_on >= $2)
		   ), 0) <= si.min_quantity
		 ON CONFLICT (clinic_id, rule_key, occurrence_key) DO NOTHING`,
		clinicID, todayLocal, RuleSupplyLowStock,
	); err != nil {
		errs = append(errs, err)
	}
	if _, err := s.db.ExecContext(
		ctx,
		`UPDATE alerts a
		 SET status = 'resolved', resolved_at = $4, resolved_reason = 'supply_restocked', updated_at = $4
		 WHERE a.clinic_id = $1 AND a.rule_key = $3 AND a.status <> 'resolved' AND a.deleted_at IS NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM supply_items si
		     WHERE si.clinic_id = a.clinic_id AND si.id = a.entity_id
		       AND si.active = true AND si.min_quantity > 0
		       AND COALESCE((
		         SELECT SUM(l.remaining_quantity)
		         FROM supply_lots l
		         WHERE l.clinic_id = si.clinic_id AND l.supply_id = si.id
		           AND l.remaining_quantity > 0
		           AND (l.expires_on IS NULL OR l.expires_on >= $2)
		       ), 0) <= si.min_quantity
		   )`,
		clinicID, todayLocal, RuleSupplyLowStock, nowUTC,
	); err != nil {
		errs = append(errs, err)
	}

	// 7. Expiring or expired supply lots within 30 days (set-based insert + auto-resolve when depleted).
	soonLocal := now.In(loc).AddDate(0, 0, 30).Format("2006-01-02")
	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO alerts(clinic_id, rule_key, occurrence_key, entity_type, entity_id, reason, due_at, status)
		 SELECT l.clinic_id, $3, 'lot:' || l.id::text, 'supply_lot', l.id,
		        'Lote ' || l.lot_code || ' (' || si.name || ') próximo do vencimento ou vencido',
		        (l.expires_on::timestamp AT TIME ZONE $4), 'open'
		 FROM supply_lots l
		 JOIN supply_items si ON si.clinic_id = l.clinic_id AND si.id = l.supply_id
		 WHERE l.clinic_id = $1 AND si.active = true AND l.remaining_quantity > 0
		   AND l.expires_on IS NOT NULL AND l.expires_on <= $2
		 ON CONFLICT (clinic_id, rule_key, occurrence_key) DO NOTHING`,
		clinicID, soonLocal, RuleSupplyExpiring, loc.String(),
	); err != nil {
		errs = append(errs, err)
	}
	if _, err := s.db.ExecContext(
		ctx,
		`UPDATE alerts a
		 SET status = 'resolved', resolved_at = $4, resolved_reason = 'lot_depleted', updated_at = $4
		 WHERE a.clinic_id = $1 AND a.rule_key = $3 AND a.status <> 'resolved' AND a.deleted_at IS NULL
		   AND NOT EXISTS (
		     SELECT 1 FROM supply_lots l
		     JOIN supply_items si ON si.clinic_id = l.clinic_id AND si.id = l.supply_id
		     WHERE l.clinic_id = a.clinic_id AND l.id = a.entity_id
		       AND si.active = true AND l.remaining_quantity > 0
		       AND l.expires_on IS NOT NULL AND l.expires_on <= $2
		   )`,
		clinicID, soonLocal, RuleSupplyExpiring, nowUTC,
	); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s Store) ListPage(ctx context.Context, codec pagination.Codec, clinicID int64, roleScope string, f Filter) (Page, error) {
	const op = "alerts.list_page"
	if f.Limit <= 0 {
		f.Limit = pagination.DefaultLimit
	}
	status := strings.TrimSpace(f.Status)
	if status == "" {
		status = "open"
	}
	if status != "open" && status != "snoozed" && status != "resolved" && status != "all" {
		return Page{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	scope := pagination.Scope{
		List:      "alerts",
		ClinicID:  clinicID,
		RoleScope: roleScope,
		Sort:      "recent",
		FilterHash: pagination.FilterHash(map[string]string{
			"status":          status,
			"rule_key":        f.RuleKey,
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
	where := []string{"clinic_id = $1", "deleted_at IS NULL"}
	if status != "all" {
		args = append(args, status)
		where = append(where, fmt.Sprintf("status = $%d", len(args)))
	}
	if strings.TrimSpace(f.RuleKey) != "" {
		args = append(args, strings.TrimSpace(f.RuleKey))
		where = append(where, fmt.Sprintf("rule_key = $%d", len(args)))
	}
	if f.ProfessionalID > 0 {
		args = append(args, f.ProfessionalID)
		where = append(where, fmt.Sprintf("owner_professional_id = $%d", len(args)))
	}
	backward := f.Dir == "before"
	orderBy := "created_at DESC, id DESC"
	if f.Cursor != "" {
		args = append(args, cur.Time, cur.ID)
		opSym := "<"
		if backward {
			opSym = ">"
			orderBy = "created_at ASC, id ASC"
		}
		where = append(where, fmt.Sprintf("(created_at, id) %s ($%d, $%d)", opSym, len(args)-1, len(args)))
	} else if backward {
		orderBy = "created_at ASC, id ASC"
	}
	args = append(args, f.Limit+1)
	query := fmt.Sprintf(
		`SELECT id, clinic_id, rule_key, occurrence_key, entity_type, entity_id,
		        COALESCE(owner_professional_id, 0), reason, due_at, status,
		        snoozed_until, resolved_at, resolved_reason, read_at, created_at
		 FROM alerts WHERE %s ORDER BY %s LIMIT $%d`,
		strings.Join(where, " AND "), orderBy, len(args),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return Page{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var items []Alert
	for rows.Next() {
		var al Alert
		var due, snoozed, resolved, read sql.NullTime
		if err := rows.Scan(
			&al.ID, &al.ClinicID, &al.RuleKey, &al.OccurrenceKey, &al.EntityType, &al.EntityID,
			&al.OwnerProfessionalID, &al.Reason, &due, &al.Status,
			&snoozed, &resolved, &al.ResolvedReason, &read, &al.CreatedAt,
		); err != nil {
			return Page{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if due.Valid {
			t := due.Time
			al.DueAt = &t
		}
		if snoozed.Valid {
			t := snoozed.Time
			al.SnoozedUntil = &t
		}
		if resolved.Valid {
			t := resolved.Time
			al.ResolvedAt = &t
		}
		if read.Valid {
			t := read.Time
			al.ReadAt = &t
		}
		items = append(items, al)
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
	page := Page{Items: items, Limit: f.Limit}
	switch f.Dir {
	case "after":
		page.HasPrev = len(items) > 0
		page.HasNext = hasExtra
	case "before":
		page.HasPrev = hasExtra
		page.HasNext = len(items) > 0
	default:
		page.HasNext = hasExtra
	}
	if page.HasPrev && len(items) > 0 {
		tok, err := codec.Encode(scope, pagination.Cursor{Time: items[0].CreatedAt, ID: items[0].ID})
		if err != nil {
			return Page{}, err
		}
		page.PrevCursor = tok
	}
	if page.HasNext && len(items) > 0 {
		last := items[len(items)-1]
		tok, err := codec.Encode(scope, pagination.Cursor{Time: last.CreatedAt, ID: last.ID})
		if err != nil {
			return Page{}, err
		}
		page.NextCursor = tok
	}
	return page, nil
}
