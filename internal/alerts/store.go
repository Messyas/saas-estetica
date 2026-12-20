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
		_ = s.db.QueryRowContext(ctx, `SELECT id FROM alerts WHERE clinic_id=$1 AND rule_key=$2 AND occurrence_key=$3`, clinicID, in.RuleKey, in.OccurrenceKey).Scan(&id)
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
		 WHERE clinic_id=$1 AND rule_key=$2 AND occurrence_key=$3 AND status <> 'resolved'`,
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
		 WHERE clinic_id=$1 AND id=$2 AND status <> 'resolved'`,
		clinicID, id, until.UTC(), now,
	)
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fault.New(fault.CodeAlertNotFound, op, 404, nil)
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'alert.snoozed','alert',$3)`, clinicID, nullableInt64(actorID), id)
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
		 WHERE clinic_id=$1 AND id=$2`,
		clinicID, id, now, reason,
	)
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fault.New(fault.CodeAlertNotFound, op, 404, nil)
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'alert.resolved','alert',$3)`, clinicID, nullableInt64(actorID), id)
	return nil
}

func (s Store) CountOpen(ctx context.Context, clinicID int64) (int, error) {
	now := s.now().UTC()
	var n int
	err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM alerts
		 WHERE clinic_id=$1 AND (status='open' OR (status='snoozed' AND snoozed_until <= $2))`,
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

	// Reopen expired snoozed alerts.
	_, _ = s.db.ExecContext(ctx, `UPDATE alerts SET status='open', updated_at=$2 WHERE clinic_id=$1 AND status='snoozed' AND snoozed_until <= $2`, clinicID, nowUTC)

	// 1. Overdue installments -> alert + auto-resolve when paid/cancelled.
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT i.id, s.professional_id, i.due_on::text
		 FROM installments i
		 JOIN sales s ON s.clinic_id = i.clinic_id AND s.id = i.sale_id
		 WHERE i.clinic_id=$1 AND s.status='confirmed' AND i.due_on < $2 AND (i.amount_cents - i.paid_cents - i.cancelled_cents) > 0
		 LIMIT 200`,
		clinicID, todayLocal,
	)
	if err == nil {
		var openKeys = map[string]struct{}{}
		for rows.Next() {
			var instID, profID int64
			var dueOn string
			if err := rows.Scan(&instID, &profID, &dueOn); err == nil {
				key := fmt.Sprintf("inst:%d", instID)
				openKeys[key] = struct{}{}
				dueT, _ := time.ParseInLocation("2006-01-02", dueOn, loc)
				_, _ = s.UpsertOpen(ctx, clinicID, UpsertInput{
					RuleKey: RulePaymentOverdue, OccurrenceKey: key, EntityType: "installment",
					EntityID: instID, OwnerProfessionalID: profID, Reason: "Parcela vencida em aberto", DueAt: &dueT,
				})
			}
		}
		rows.Close()
		// Auto-resolve payment_overdue alerts whose installment is no longer open.
		ar, aErr := s.db.QueryContext(ctx, `SELECT id, occurrence_key FROM alerts WHERE clinic_id=$1 AND rule_key=$2 AND status <> 'resolved'`, clinicID, RulePaymentOverdue)
		if aErr == nil {
			for ar.Next() {
				var aid int64
				var key string
				if ar.Scan(&aid, &key) == nil {
					if _, stillOpen := openKeys[key]; !stillOpen {
						_ = s.ResolveByOccurrence(ctx, clinicID, RulePaymentOverdue, key, "payment_settled")
					}
				}
			}
			ar.Close()
		}
	}

	// 2. Return due clients.
	rRows, err := s.db.QueryContext(
		ctx,
		`SELECT id, COALESCE(owner_professional_id, 0), return_due_on::text
		 FROM clients
		 WHERE clinic_id=$1 AND active=true AND return_due_on IS NOT NULL AND return_due_on <= $2
		 LIMIT 200`,
		clinicID, todayLocal,
	)
	if err == nil {
		for rRows.Next() {
			var cid, profID int64
			var dueOn string
			if rRows.Scan(&cid, &profID, &dueOn) == nil {
				dueT, _ := time.ParseInLocation("2006-01-02", dueOn, loc)
				_, _ = s.UpsertOpen(ctx, clinicID, UpsertInput{
					RuleKey: RuleReturnDue, OccurrenceKey: fmt.Sprintf("client:%d:%s", cid, dueOn),
					EntityType: "client", EntityID: cid, OwnerProfessionalID: profID,
					Reason: "Retorno previsto vencido", DueAt: &dueT,
				})
			}
		}
		rRows.Close()
	}

	// 3. Recent no-shows (last 7 days).
	nsRows, err := s.db.QueryContext(
		ctx,
		`SELECT id, professional_id, start_at FROM appointments
		 WHERE clinic_id=$1 AND status='no_show' AND start_at >= $2 AND start_at <= $3
		 LIMIT 100`,
		clinicID, nowUTC.Add(-7*24*time.Hour), nowUTC,
	)
	if err == nil {
		for nsRows.Next() {
			var aid, profID int64
			var st time.Time
			if nsRows.Scan(&aid, &profID, &st) == nil {
				_, _ = s.UpsertOpen(ctx, clinicID, UpsertInput{
					RuleKey: RuleNoShow, OccurrenceKey: fmt.Sprintf("appt:%d", aid),
					EntityType: "appointment", EntityID: aid, OwnerProfessionalID: profID,
					Reason: "Cliente faltou ao atendimento", DueAt: &st,
				})
			}
		}
		nsRows.Close()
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
	).Scan(&noBuyCount); err == nil {
		occKey := "month:" + monthKey
		if noBuyCount > 0 {
			_, _ = s.UpsertOpen(ctx, clinicID, UpsertInput{
				RuleKey: RuleNoBuyMonth, OccurrenceKey: occKey,
				EntityType: "month", EntityID: 0,
				Reason: fmt.Sprintf("%d clientes ativos sem compra em %s", noBuyCount, monthKey),
			})
		} else {
			_ = s.ResolveByOccurrence(ctx, clinicID, RuleNoBuyMonth, occKey, "all_clients_bought")
		}
	}

	// 5. Grouped open campaign tasks alert.
	var openTasks int
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM campaign_tasks WHERE clinic_id=$1 AND status IN ('pending','opened')`,
		clinicID,
	).Scan(&openTasks); err == nil {
		occKey := "open_tasks:" + todayLocal
		if openTasks > 0 {
			_, _ = s.UpsertOpen(ctx, clinicID, UpsertInput{
				RuleKey: RuleCampaignTaskOpen, OccurrenceKey: occKey,
				EntityType: "campaign_tasks", EntityID: 0,
				Reason: fmt.Sprintf("%d tarefas de campanha em aberto", openTasks),
			})
		} else {
			_ = s.ResolveByOccurrence(ctx, clinicID, RuleCampaignTaskOpen, occKey, "tasks_completed")
		}
	}
	return nil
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
	where := []string{"clinic_id = $1"}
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
