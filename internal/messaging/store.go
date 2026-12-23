package messaging

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"estetica/internal/platform/fault"
)

const (
	ChannelWhatsApp = "whatsapp"
	ChannelEmail    = "email"
)

type Template struct {
	ID        int64
	ClinicID  int64
	Title     string
	Channel   string
	Purpose   string
	Body      string
	Version   int
	Active    bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

type TemplateInput struct {
	Title   string
	Channel string
	Purpose string
	Body    string
	Active  bool
}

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

func validateTemplateInput(in TemplateInput) (TemplateInput, error) {
	const op = "messaging.validate_template_input"
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len(in.Title) > 120 {
		return TemplateInput{}, fault.New(fault.CodeNameRequired, op, 400, nil)
	}
	in.Channel = strings.TrimSpace(in.Channel)
	if in.Channel != ChannelWhatsApp && in.Channel != ChannelEmail {
		return TemplateInput{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	in.Purpose = strings.TrimSpace(in.Purpose)
	if len(in.Purpose) > 120 {
		return TemplateInput{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if err := ValidateTemplate(in.Body); err != nil {
		return TemplateInput{}, err
	}
	return in, nil
}

func (s Store) CreateTemplate(ctx context.Context, clinicID, actorID int64, in TemplateInput) (int64, error) {
	const op = "messaging.create_template"
	clean, err := validateTemplateInput(in)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	if err := tx.QueryRowContext(
		ctx,
		`INSERT INTO message_templates(clinic_id, title, channel, purpose, body, version, active)
		 VALUES($1,$2,$3,$4,$5,1,true)
		 RETURNING id`,
		clinicID, clean.Title, clean.Channel, clean.Purpose, clean.Body,
	).Scan(&id); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'template.created','message_template',$3)`, clinicID, actor, id); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return id, nil
}

func (s Store) UpdateTemplate(ctx context.Context, clinicID, actorID, id int64, in TemplateInput) error {
	const op = "messaging.update_template"
	clean, err := validateTemplateInput(in)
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
		`UPDATE message_templates
		 SET title=$3, channel=$4, purpose=$5, body=$6, active=$7, version=version+1, updated_at=$8
		 WHERE clinic_id=$1 AND id=$2 AND active=true`,
		clinicID, id, clean.Title, clean.Channel, clean.Purpose, clean.Body, clean.Active, s.now().UTC(),
	)
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'template.updated','message_template',$3)`, clinicID, actor, id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) GetTemplate(ctx context.Context, clinicID, id int64) (Template, error) {
	var t Template
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, clinic_id, title, channel, purpose, body, version, active, created_at, updated_at
		 FROM message_templates
		 WHERE clinic_id=$1 AND id=$2 AND active=true`,
		clinicID, id,
	).Scan(&t.ID, &t.ClinicID, &t.Title, &t.Channel, &t.Purpose, &t.Body, &t.Version, &t.Active, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Template{}, fault.New(fault.CodeResourceNotFound, "messaging.get_template", 404, nil)
	}
	if err != nil {
		return Template{}, fault.New(fault.CodeDatabaseQueryFailed, "messaging.get_template", 503, err)
	}
	return t, nil
}

func (s Store) ListTemplates(ctx context.Context, clinicID int64, channel string) ([]Template, error) {
	query := `SELECT id, clinic_id, title, channel, purpose, body, version, active, created_at, updated_at
	          FROM message_templates
	          WHERE clinic_id=$1 AND active=true`
	args := []any{clinicID}
	if channel == ChannelWhatsApp || channel == ChannelEmail {
		query += ` AND channel=$2`
		args = append(args, channel)
	}
	query += ` ORDER BY active DESC, id DESC LIMIT 100`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, "messaging.list_templates", 503, err)
	}
	defer rows.Close()
	var out []Template
	for rows.Next() {
		var t Template
		if err := rows.Scan(&t.ID, &t.ClinicID, &t.Title, &t.Channel, &t.Purpose, &t.Body, &t.Version, &t.Active, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, "messaging.list_templates", 503, err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// RecordWhatsAppOpen logs a conscious manual WhatsApp link open (idempotent on already-opened tasks).
// The task remains non-sent until explicitly marked sent.
func (s Store) RecordWhatsAppOpen(ctx context.Context, clinicID, actorID, taskID int64, templateID int64, templateVersion int) error {
	const op = "messaging.record_whatsapp_open"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var clientID, campaignID int64
	var status string
	var openedAt sql.NullTime
	err = tx.QueryRowContext(
		ctx,
		`SELECT client_id, campaign_id, status, opened_at
		 FROM campaign_tasks
		 WHERE clinic_id=$1 AND id=$2 AND channel='whatsapp'
		 FOR UPDATE`,
		clinicID, taskID,
	).Scan(&clientID, &campaignID, &status, &openedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if status == "cancelled" || status == "skipped" {
		return fault.New(fault.CodeClientNotEligible, op, 409, nil)
	}
	if status == "sent" || openedAt.Valid {
		// Idempotent: do not overwrite original open timestamp or create duplicate event.
		return nil
	}
	now := s.now().UTC()
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE campaign_tasks SET status='opened', opened_at=$3, opened_by=$4, template_version=$5, updated_at=$3 WHERE clinic_id=$1 AND id=$2`,
		clinicID, taskID, now, actor, templateVersion,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var tpl sql.NullInt64
	if templateID > 0 {
		tpl = sql.NullInt64{Int64: templateID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO contacts(clinic_id, client_id, campaign_id, campaign_task_id, channel, event_kind, actor_account_id, template_id, template_version, occurred_at)
		 VALUES($1,$2,$3,$4,'whatsapp','whatsapp_opened',$5,$6,$7,$8)`,
		clinicID, clientID, campaignID, taskID, actor, tpl, templateVersion, now,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

// RecordWhatsAppSent records a professional's explicit manual declaration that a WhatsApp message was sent.
// Repeated calls are idempotent and never imply delivery or read receipt.
func (s Store) RecordWhatsAppSent(ctx context.Context, clinicID, actorID, taskID int64, templateID int64, templateVersion int) error {
	const op = "messaging.record_whatsapp_sent"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var clientID, campaignID int64
	var status string
	var sentAt sql.NullTime
	err = tx.QueryRowContext(
		ctx,
		`SELECT client_id, campaign_id, status, sent_at
		 FROM campaign_tasks
		 WHERE clinic_id=$1 AND id=$2 AND channel='whatsapp'
		 FOR UPDATE`,
		clinicID, taskID,
	).Scan(&clientID, &campaignID, &status, &sentAt)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if status == "cancelled" || status == "skipped" {
		return fault.New(fault.CodeClientNotEligible, op, 409, nil)
	}
	if status == "sent" || sentAt.Valid {
		return nil
	}
	now := s.now().UTC()
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE campaign_tasks SET status='sent', sent_at=$3, sent_by=$4, template_version=$5, updated_at=$3 WHERE clinic_id=$1 AND id=$2`,
		clinicID, taskID, now, actor, templateVersion,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var tpl sql.NullInt64
	if templateID > 0 {
		tpl = sql.NullInt64{Int64: templateID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO contacts(clinic_id, client_id, campaign_id, campaign_task_id, channel, event_kind, actor_account_id, template_id, template_version, occurred_at)
		 VALUES($1,$2,$3,$4,'whatsapp','whatsapp_sent',$5,$6,$7,$8)`,
		clinicID, clientID, campaignID, taskID, actor, tpl, templateVersion, now,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

// ArchiveTemplate removes a template from selection while preserving references.
func (s Store) ArchiveTemplate(ctx context.Context, clinicID, actorID, id int64) error {
	const op = "messaging.archive_template"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()
	result, err := tx.ExecContext(ctx, `UPDATE message_templates SET active=false, version=version+1, updated_at=$3
 WHERE clinic_id=$1 AND id=$2 AND active=true`, clinicID, id, s.now().UTC())
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if count == 0 {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
 VALUES($1,$2,'template.archived','message_template',$3)`, clinicID, actor, id); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}
