package campaigns

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"estetica/internal/platform/fault"
	"github.com/lib/pq"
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

func validateInput(in CampaignInput) (CampaignInput, error) {
	const op = "campaigns.validate_input"
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 160 {
		return CampaignInput{}, fault.New(fault.CodeNameRequired, op, 400, nil)
	}
	in.Objective = strings.TrimSpace(in.Objective)
	switch in.Objective {
	case ObjectiveRecoverClients, ObjectiveFillSlots, ObjectiveRepurchase:
	default:
		return CampaignInput{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	in.Channel = strings.TrimSpace(in.Channel)
	if in.Channel == "" {
		in.Channel = "whatsapp"
	}
	if in.Channel != "whatsapp" && in.Channel != "email" {
		return CampaignInput{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	in.Recurrence = strings.TrimSpace(in.Recurrence)
	if in.Recurrence == "" {
		in.Recurrence = RecurrenceOnce
	}
	in.StartsOn = strings.TrimSpace(in.StartsOn)
	in.EndsOn = strings.TrimSpace(in.EndsOn)
	in.SeriesEndsOn = strings.TrimSpace(in.SeriesEndsOn)
	if _, err := GenerateOccurrences(in.StartsOn, in.EndsOn, in.SeriesEndsOn, in.Recurrence, in.RecurrenceDay); err != nil {
		return CampaignInput{}, err
	}
	if in.InactiveDays < 0 || in.InactiveDays > 3650 {
		return CampaignInput{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	return in, nil
}

func nullableInt64(v int64) sql.NullInt64 {
	if v > 0 {
		return sql.NullInt64{Int64: v, Valid: true}
	}
	return sql.NullInt64{}
}

func nullableInt(v int) sql.NullInt64 {
	if v > 0 {
		return sql.NullInt64{Int64: int64(v), Valid: true}
	}
	return sql.NullInt64{}
}

func nullableDate(v string) sql.NullString {
	if strings.TrimSpace(v) != "" {
		return sql.NullString{String: strings.TrimSpace(v), Valid: true}
	}
	return sql.NullString{}
}

func (s Store) Create(ctx context.Context, clinicID, actorID int64, in CampaignInput) (int64, error) {
	const op = "campaigns.create"
	clean, err := validateInput(in)
	if err != nil {
		return 0, err
	}
	occs, err := GenerateOccurrences(clean.StartsOn, clean.EndsOn, clean.SeriesEndsOn, clean.Recurrence, clean.RecurrenceDay)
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
		`INSERT INTO campaigns(
			clinic_id, name, objective, status, starts_on, ends_on,
			recurrence, recurrence_day, series_ends_on, inactive_days, include_never_visited,
			owner_professional_id, channel, template_id, contact_window_start, contact_window_end
		) VALUES($1,$2,$3,'draft',$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		RETURNING id`,
		clinicID, clean.Name, clean.Objective, clean.StartsOn, clean.EndsOn,
		clean.Recurrence, nullableInt(clean.RecurrenceDay), nullableDate(clean.SeriesEndsOn),
		clean.InactiveDays, clean.IncludeNeverVisited,
		nullableInt64(clean.OwnerProfessionalID), clean.Channel, nullableInt64(clean.TemplateID),
		strings.TrimSpace(clean.ContactWindowStart), strings.TrimSpace(clean.ContactWindowEnd),
	).Scan(&id)
	if err != nil {
		var pg *pq.Error
		if errors.As(err, &pg) && pg.Code == "23503" {
			return 0, fault.New(fault.CodeInactiveReference, op, 409, err)
		}
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	for _, occ := range occs {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO campaign_occurrences(clinic_id, campaign_id, occurrence_date, occurrence_key, status)
			 VALUES($1,$2,$3,$4,'scheduled')
			 ON CONFLICT (clinic_id, campaign_id, occurrence_key) DO NOTHING`,
			clinicID, id, occ.Date, occ.Key,
		); err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'campaign.created','campaign',$3)`, clinicID, nullableInt64(actorID), id); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return id, nil
}

func (s Store) Update(ctx context.Context, clinicID, actorID, id int64, in CampaignInput) error {
	const op = "campaigns.update"
	clean, err := validateInput(in)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(
		ctx,
		`UPDATE campaigns
		 SET name=$3, objective=$4, starts_on=$5, ends_on=$6,
		     recurrence=$7, recurrence_day=$8, series_ends_on=$9,
		     inactive_days=$10, include_never_visited=$11,
		     owner_professional_id=$12, channel=$13, template_id=$14,
		     contact_window_start=$15, contact_window_end=$16, updated_at=$17
		 WHERE clinic_id=$1 AND id=$2 AND status <> 'ended'`,
		clinicID, id, clean.Name, clean.Objective, clean.StartsOn, clean.EndsOn,
		clean.Recurrence, nullableInt(clean.RecurrenceDay), nullableDate(clean.SeriesEndsOn),
		clean.InactiveDays, clean.IncludeNeverVisited,
		nullableInt64(clean.OwnerProfessionalID), clean.Channel, nullableInt64(clean.TemplateID),
		strings.TrimSpace(clean.ContactWindowStart), strings.TrimSpace(clean.ContactWindowEnd),
		s.now().UTC(),
	)
	if err != nil {
		var pg *pq.Error
		if errors.As(err, &pg) && pg.Code == "23503" {
			return fault.New(fault.CodeInactiveReference, op, 409, err)
		}
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fault.New(fault.CodeInvalidCampaignState, op, 409, nil)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'campaign.updated','campaign',$3)`, clinicID, nullableInt64(actorID), id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

// Duplicate copies only configuration into a fresh draft campaign; never tasks, contacts, or results.
func (s Store) Duplicate(ctx context.Context, clinicID, actorID, sourceID int64) (int64, error) {
	src, err := s.Get(ctx, clinicID, sourceID)
	if err != nil {
		return 0, err
	}
	return s.Create(ctx, clinicID, actorID, CampaignInput{
		Name:                src.Name + " (cópia)",
		Objective:           src.Objective,
		StartsOn:            src.StartsOn,
		EndsOn:              src.EndsOn,
		Recurrence:          src.Recurrence,
		RecurrenceDay:       src.RecurrenceDay,
		SeriesEndsOn:        src.SeriesEndsOn,
		InactiveDays:        src.InactiveDays,
		IncludeNeverVisited: src.IncludeNeverVisited,
		OwnerProfessionalID: src.OwnerProfessionalID,
		Channel:             src.Channel,
		TemplateID:          src.TemplateID,
		ContactWindowStart:  src.ContactWindowStart,
		ContactWindowEnd:    src.ContactWindowEnd,
	})
}

func (s Store) Transition(ctx context.Context, clinicID, actorID, id int64, toStatus string) error {
	const op = "campaigns.transition"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var cur string
	err = tx.QueryRowContext(ctx, `SELECT status FROM campaigns WHERE clinic_id=$1 AND id=$2 FOR UPDATE`, clinicID, id).Scan(&cur)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if !CanTransition(cur, toStatus) {
		return fault.New(fault.CodeInvalidCampaignState, op, 409, nil)
	}
	now := s.now().UTC()
	if _, err := tx.ExecContext(ctx, `UPDATE campaigns SET status=$3, updated_at=$4 WHERE clinic_id=$1 AND id=$2`, clinicID, id, toStatus, now); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE campaign_occurrences SET status=$3 WHERE clinic_id=$1 AND campaign_id=$2 AND status <> 'ended'`, clinicID, id, toStatus); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if toStatus == StatusEnded {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE campaign_tasks SET status='cancelled', skip_reason='campaign_ended', updated_at=$3
			 WHERE clinic_id=$1 AND campaign_id=$2 AND status IN ('pending','opened')`,
			clinicID, id, now,
		); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'campaign.transition','campaign',$3)`, clinicID, nullableInt64(actorID), id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) Get(ctx context.Context, clinicID, id int64) (Campaign, error) {
	var c Campaign
	var recDay sql.NullInt64
	var seriesEnd sql.NullString
	err := s.db.QueryRowContext(
		ctx,
		`SELECT c.id, c.clinic_id, c.name, c.objective, c.status,
		        c.starts_on::text, c.ends_on::text, c.recurrence, c.recurrence_day, c.series_ends_on::text,
		        c.inactive_days, c.include_never_visited,
		        COALESCE(c.owner_professional_id, 0), COALESCE(p.name, ''),
		        c.channel, COALESCE(c.template_id, 0), COALESCE(mt.title, ''),
		        c.contact_window_start, c.contact_window_end, c.created_at, c.updated_at
		 FROM campaigns c
		 LEFT JOIN professionals p ON p.clinic_id = c.clinic_id AND p.id = c.owner_professional_id
		 LEFT JOIN message_templates mt ON mt.clinic_id = c.clinic_id AND mt.id = c.template_id
		 WHERE c.clinic_id=$1 AND c.id=$2`,
		clinicID, id,
	).Scan(
		&c.ID, &c.ClinicID, &c.Name, &c.Objective, &c.Status,
		&c.StartsOn, &c.EndsOn, &c.Recurrence, &recDay, &seriesEnd,
		&c.InactiveDays, &c.IncludeNeverVisited,
		&c.OwnerProfessionalID, &c.OwnerName,
		&c.Channel, &c.TemplateID, &c.TemplateTitle,
		&c.ContactWindowStart, &c.ContactWindowEnd, &c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Campaign{}, fault.New(fault.CodeResourceNotFound, "campaigns.get", 404, nil)
	}
	if err != nil {
		return Campaign{}, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.get", 503, err)
	}
	if recDay.Valid {
		c.RecurrenceDay = int(recDay.Int64)
	}
	if seriesEnd.Valid {
		c.SeriesEndsOn = seriesEnd.String
	}
	return c, nil
}

func (s Store) ListByYear(ctx context.Context, clinicID int64, year int) ([]Campaign, error) {
	if year < 2000 || year > 2100 {
		year = s.now().Year()
	}
	yStart := fmt.Sprintf("%04d-01-01", year)
	yEnd := fmt.Sprintf("%04d-12-31", year)
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT c.id, c.clinic_id, c.name, c.objective, c.status,
		        c.starts_on::text, c.ends_on::text, c.recurrence, c.recurrence_day, c.series_ends_on::text,
		        c.inactive_days, c.include_never_visited,
		        COALESCE(c.owner_professional_id, 0), COALESCE(p.name, ''),
		        c.channel, COALESCE(c.template_id, 0), COALESCE(mt.title, ''),
		        c.contact_window_start, c.contact_window_end, c.created_at, c.updated_at
		 FROM campaigns c
		 LEFT JOIN professionals p ON p.clinic_id = c.clinic_id AND p.id = c.owner_professional_id
		 LEFT JOIN message_templates mt ON mt.clinic_id = c.clinic_id AND mt.id = c.template_id
		 WHERE c.clinic_id=$1 AND c.starts_on <= $3 AND COALESCE(c.series_ends_on, c.ends_on) >= $2
		 ORDER BY c.starts_on ASC, c.id ASC
		 LIMIT 200`,
		clinicID, yStart, yEnd,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.list_by_year", 503, err)
	}
	defer rows.Close()
	var out []Campaign
	for rows.Next() {
		var c Campaign
		var recDay sql.NullInt64
		var seriesEnd sql.NullString
		if err := rows.Scan(
			&c.ID, &c.ClinicID, &c.Name, &c.Objective, &c.Status,
			&c.StartsOn, &c.EndsOn, &c.Recurrence, &recDay, &seriesEnd,
			&c.InactiveDays, &c.IncludeNeverVisited,
			&c.OwnerProfessionalID, &c.OwnerName,
			&c.Channel, &c.TemplateID, &c.TemplateTitle,
			&c.ContactWindowStart, &c.ContactWindowEnd, &c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.list_by_year", 503, err)
		}
		if recDay.Valid {
			c.RecurrenceDay = int(recDay.Int64)
		}
		if seriesEnd.Valid {
			c.SeriesEndsOn = seriesEnd.String
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s Store) ListOccurrences(ctx context.Context, clinicID, campaignID int64) ([]Occurrence, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, campaign_id, occurrence_date::text, occurrence_key, status, eligible_snapshot
		 FROM campaign_occurrences
		 WHERE clinic_id=$1 AND campaign_id=$2
		 ORDER BY occurrence_date ASC, id ASC`,
		clinicID, campaignID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Occurrence
	for rows.Next() {
		var o Occurrence
		if err := rows.Scan(&o.ID, &o.CampaignID, &o.OccurrenceDate, &o.OccurrenceKey, &o.Status, &o.EligibleSnapshot); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

type eligibleQuery struct {
	query string
	args  []any
}

func buildEligibleQuery(clinicID int64, c Campaign, tz string, now time.Time) eligibleQuery {
	loc := loadLocation(tz)
	localNow := now.In(loc)
	mStart := time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, loc)
	mEnd := mStart.AddDate(0, 1, 0)
	cutoffVisit := now.UTC().Add(-time.Duration(c.InactiveDays) * 24 * time.Hour)

	contactCond := "c.phone_e164 <> ''"
	if c.Channel == "email" {
		contactCond = "c.email <> ''"
	}
	switch c.Objective {
	case ObjectiveRecoverClients:
		neverCond := "false"
		if c.IncludeNeverVisited {
			neverCond = "true"
		}
		return eligibleQuery{
			query: fmt.Sprintf(`SELECT c.id, c.name, c.phone_e164, c.email
				FROM clients c
				WHERE c.clinic_id=$1 AND c.active=true AND c.marketing_consent=true AND c.marketing_opt_out=false
				  AND %s
				  AND NOT EXISTS (
				    SELECT 1 FROM appointments a
				    WHERE a.clinic_id=c.clinic_id AND a.client_id=c.id
				      AND a.start_at >= $2 AND a.status IN ('scheduled','confirmed','waiting','in_progress')
				  )
				  AND (
				    (SELECT MAX(a.came_at) FROM appointments a WHERE a.clinic_id=c.clinic_id AND a.client_id=c.id AND a.came_at IS NOT NULL) < $3
				    OR (%s AND NOT EXISTS (SELECT 1 FROM appointments a WHERE a.clinic_id=c.clinic_id AND a.client_id=c.id AND a.came_at IS NOT NULL))
				  )
				ORDER BY c.id ASC
				LIMIT 500`, contactCond, neverCond),
			args: []any{clinicID, now.UTC(), cutoffVisit},
		}
	case ObjectiveRepurchase:
		return eligibleQuery{
			query: fmt.Sprintf(`SELECT c.id, c.name, c.phone_e164, c.email
				FROM clients c
				WHERE c.clinic_id=$1 AND c.active=true AND c.marketing_consent=true AND c.marketing_opt_out=false
				  AND %s
				  AND COALESCE((
				    SELECT SUM(s.net_cents - COALESCE((
				      SELECT SUM(ad.amount_cents) FROM financial_adjustments ad
				      WHERE ad.clinic_id=s.clinic_id AND ad.sale_id=s.id AND ad.kind='return' AND ad.effective_at <= $4
				    ), 0))
				    FROM sales s
				    WHERE s.clinic_id=c.clinic_id AND s.client_id=c.id
				      AND s.status='confirmed' AND s.confirmed_at >= $2 AND s.confirmed_at < $3 AND s.confirmed_at <= $4
				  ), 0) <= 0
				ORDER BY c.id ASC
				LIMIT 500`, contactCond),
			args: []any{clinicID, mStart.UTC(), mEnd.UTC(), now.UTC()},
		}
	default: // fill_slots
		return eligibleQuery{
			query: fmt.Sprintf(`SELECT c.id, c.name, c.phone_e164, c.email
				FROM clients c
				WHERE c.clinic_id=$1 AND c.active=true AND c.marketing_consent=true AND c.marketing_opt_out=false
				  AND %s
				ORDER BY c.id ASC
				LIMIT 500`, contactCond),
			args: []any{clinicID},
		}
	}
}

func (s Store) PreviewEligible(ctx context.Context, clinicID int64, tz string, now time.Time, campaignID int64) ([]EligibleClient, error) {
	c, err := s.Get(ctx, clinicID, campaignID)
	if err != nil {
		return nil, err
	}
	if now.IsZero() {
		now = s.now()
	}
	eq := buildEligibleQuery(clinicID, c, tz, now)
	rows, err := s.db.QueryContext(ctx, eq.query, eq.args...)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.preview_eligible", 503, err)
	}
	defer rows.Close()
	var out []EligibleClient
	for rows.Next() {
		var ec EligibleClient
		if err := rows.Scan(&ec.ID, &ec.Name, &ec.PhoneE164, &ec.Email); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.preview_eligible", 503, err)
		}
		out = append(out, ec)
	}
	return out, rows.Err()
}

// MaterializeTasks idempotently creates unique campaign tasks per (clinic, occurrence, client, channel).
func (s Store) MaterializeTasks(ctx context.Context, clinicID int64, tz string, now time.Time, campaignID, occurrenceID int64) (int, error) {
	const op = "campaigns.materialize_tasks"
	if now.IsZero() {
		now = s.now()
	}
	c, err := s.Get(ctx, clinicID, campaignID)
	if err != nil {
		return 0, err
	}
	if c.Status != StatusActive {
		return 0, fault.New(fault.CodeInvalidCampaignState, op, 409, nil)
	}
	eligible, err := s.PreviewEligible(ctx, clinicID, tz, now, campaignID)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `UPDATE campaign_occurrences SET eligible_snapshot=$3 WHERE clinic_id=$1 AND id=$2 AND campaign_id=$4`, clinicID, occurrenceID, len(eligible), campaignID); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	inserted := 0
	for _, ec := range eligible {
		res, err := tx.ExecContext(
			ctx,
			`INSERT INTO campaign_tasks(clinic_id, campaign_id, occurrence_id, client_id, channel, status)
			 VALUES($1,$2,$3,$4,$5,'pending')
			 ON CONFLICT (clinic_id, occurrence_id, client_id, channel) DO NOTHING`,
			clinicID, campaignID, occurrenceID, ec.ID, c.Channel,
		)
		if err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		n, _ := res.RowsAffected()
		inserted += int(n)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return inserted, nil
}

// ReevaluateTask rechecks eligibility immediately before manual contact or automated send.
// If ineligible, the task is marked skipped and CodeClientNotEligible (409) is returned.
func (s Store) ReevaluateTask(ctx context.Context, clinicID int64, tz string, now time.Time, taskID int64) (Task, error) {
	const op = "campaigns.reevaluate_task"
	if now.IsZero() {
		now = s.now()
	}
	var t Task
	var cStatus string
	var active, consent, optOut bool
	err := s.db.QueryRowContext(
		ctx,
		`SELECT ct.id, ct.campaign_id, ct.occurrence_id, ct.client_id, cl.name, cl.phone_e164, cl.email,
		        ct.channel, ct.status, ct.skip_reason, ct.template_version, ct.opened_at, ct.sent_at,
		        cp.status, cl.active, cl.marketing_consent, cl.marketing_opt_out
		 FROM campaign_tasks ct
		 JOIN campaigns cp ON cp.clinic_id = ct.clinic_id AND cp.id = ct.campaign_id
		 JOIN clients cl ON cl.clinic_id = ct.clinic_id AND cl.id = ct.client_id
		 WHERE ct.clinic_id=$1 AND ct.id=$2`,
		clinicID, taskID,
	).Scan(
		&t.ID, &t.CampaignID, &t.OccurrenceID, &t.ClientID, &t.ClientName, &t.ClientPhone, &t.ClientEmail,
		&t.Channel, &t.Status, &t.SkipReason, &t.TemplateVersion, &t.OpenedAt, &t.SentAt,
		&cStatus, &active, &consent, &optOut,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return Task{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if cStatus != StatusActive {
		return Task{}, fault.New(fault.CodeInvalidCampaignState, op, 409, nil)
	}
	if t.Status == TaskCancelled || t.Status == TaskSkipped {
		return Task{}, fault.New(fault.CodeClientNotEligible, op, 409, nil)
	}

	skip := ""
	switch {
	case !active:
		skip = "client_archived"
	case optOut:
		skip = "marketing_opt_out"
	case !consent:
		skip = "no_consent"
	default:
		eligible, err := s.PreviewEligible(ctx, clinicID, tz, now, t.CampaignID)
		if err != nil {
			return Task{}, err
		}
		found := false
		for _, ec := range eligible {
			if ec.ID == t.ClientID {
				found = true
				break
			}
		}
		if !found {
			skip = "exit_condition_met"
		}
	}
	if skip != "" {
		_, _ = s.db.ExecContext(ctx, `UPDATE campaign_tasks SET status='skipped', skip_reason=$3, updated_at=$4 WHERE clinic_id=$1 AND id=$2 AND status IN ('pending','opened')`, clinicID, taskID, skip, now.UTC())
		return Task{}, fault.New(fault.CodeClientNotEligible, op, 409, nil)
	}
	return t, nil
}

func (s Store) ListTasks(ctx context.Context, clinicID, campaignID int64) ([]Task, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT ct.id, ct.campaign_id, ct.occurrence_id, ct.client_id, cl.name, cl.phone_e164, cl.email,
		        ct.channel, ct.status, ct.skip_reason, ct.template_version, ct.opened_at, ct.sent_at
		 FROM campaign_tasks ct
		 JOIN clients cl ON cl.clinic_id = ct.clinic_id AND cl.id = ct.client_id
		 WHERE ct.clinic_id=$1 AND ct.campaign_id=$2
		 ORDER BY ct.id ASC
		 LIMIT 200`,
		clinicID, campaignID,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.list_tasks", 503, err)
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		var t Task
		var opened, sent sql.NullTime
		if err := rows.Scan(
			&t.ID, &t.CampaignID, &t.OccurrenceID, &t.ClientID, &t.ClientName, &t.ClientPhone, &t.ClientEmail,
			&t.Channel, &t.Status, &t.SkipReason, &t.TemplateVersion, &opened, &sent,
		); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.list_tasks", 503, err)
		}
		if opened.Valid {
			v := opened.Time
			t.OpenedAt = &v
		}
		if sent.Valid {
			v := sent.Time
			t.SentAt = &v
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Results computes CA-03 attribution metrics for a single campaign.
// Monetary revenue is strictly zeroed when includeFinance is false.
func (s Store) Results(ctx context.Context, clinicID, campaignID int64, includeFinance bool) (Results, error) {
	res := Results{CampaignID: campaignID}
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(eligible_snapshot), 0) FROM campaign_occurrences WHERE clinic_id=$1 AND campaign_id=$2`, clinicID, campaignID).Scan(&res.EligibleSnapshot)
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FILTER (WHERE status IN ('pending','opened')) FROM campaign_tasks WHERE clinic_id=$1 AND campaign_id=$2`,
		clinicID, campaignID,
	).Scan(&res.PendingTasks); err != nil {
		return Results{}, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.results", 503, err)
	}
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FILTER (WHERE event_kind='whatsapp_opened'),
		        COUNT(*) FILTER (WHERE event_kind='whatsapp_sent'),
		        COUNT(*) FILTER (WHERE event_kind='email_accepted')
		 FROM contacts WHERE clinic_id=$1 AND campaign_id=$2`,
		clinicID, campaignID,
	).Scan(&res.WhatsAppOpens, &res.DeclaredSends, &res.AcceptedEmails); err != nil {
		return Results{}, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.results", 503, err)
	}
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*), COUNT(*) FILTER (WHERE came_at IS NOT NULL)
		 FROM appointments
		 WHERE clinic_id=$1 AND source_campaign_id=$2`,
		clinicID, campaignID,
	).Scan(&res.AttributedAppointments, &res.AttributedPresences); err != nil {
		return Results{}, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.results", 503, err)
	}
	if err := s.db.QueryRowContext(
		ctx,
		`WITH sale_net AS (
		   SELECT s.client_id,
		          s.net_cents - COALESCE((SELECT SUM(ad.amount_cents) FROM financial_adjustments ad WHERE ad.clinic_id=s.clinic_id AND ad.sale_id=s.id AND ad.kind='return'), 0) AS eff
		   FROM sales s
		   WHERE s.clinic_id=$1 AND s.source_campaign_id=$2 AND s.status='confirmed'
		 )
		 SELECT COUNT(DISTINCT client_id) FILTER (WHERE eff > 0), COALESCE(SUM(eff), 0)
		 FROM sale_net`,
		clinicID, campaignID,
	).Scan(&res.DistinctBuyers, &res.AttributedRevenueCents); err != nil {
		return Results{}, fault.New(fault.CodeDatabaseQueryFailed, "campaigns.results", 503, err)
	}
	if !includeFinance {
		res.AttributedRevenueCents = 0
	}
	return res, nil
}
