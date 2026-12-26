package messaging

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/smtp"
	"strings"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/platform/fault"
)

const (
	OutboxQueued    = "queued"
	OutboxAccepted  = "accepted"
	OutboxFailed    = "failed"
	OutboxCancelled = "cancelled"
	OutboxUnknown   = "unknown"

	DefaultStaleCutoff = 24 * time.Hour
)

type SendErrorKind string

const (
	SendErrTransient SendErrorKind = "transient"
	SendErrPermanent SendErrorKind = "permanent"
	SendErrAmbiguous SendErrorKind = "ambiguous"
)

type SendError struct {
	Kind SendErrorKind
	Code string
	Err  error
}

func (e *SendError) Error() string { return string(e.Kind) + ": " + e.Code }
func (e *SendError) Unwrap() error { return e.Err }

type OutgoingEmail struct {
	To      string
	Subject string
	Body    string
}

type Sender interface {
	Send(ctx context.Context, msg OutgoingEmail) error
}

// LocalSMTPSender sends plain-text email strictly to a configured local SMTP host (e.g. Mailpit).
type LocalSMTPSender struct {
	Addr string
	From string
}

func (s LocalSMTPSender) Send(_ context.Context, msg OutgoingEmail) error {
	if s.Addr == "" || s.From == "" {
		return &SendError{Kind: SendErrPermanent, Code: "smtp_not_configured"}
	}
	payload := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		s.From, msg.To, msg.Subject, msg.Body)
	if err := smtp.SendMail(s.Addr, nil, s.From, []string{msg.To}, []byte(payload)); err != nil {
		return &SendError{Kind: SendErrTransient, Code: "smtp_error", Err: err}
	}
	return nil
}

type EnqueueInput struct {
	IdempotencyKey string
	RecipientEmail string
	RecipientKind  string // "client" or "professional"
	Subject        string
	Body           string
	EntityType     string
	EntityID       int64
	EntityVersion  int
	CampaignID     int64
	CampaignTaskID int64
	MaxAttempts    int
	NextAttemptAt  time.Time
}

type OutboxJob struct {
	ID             int64
	ClinicID       int64
	IdempotencyKey string
	RecipientEmail string
	RecipientKind  string
	Subject        string
	Body           string
	EntityType     string
	EntityID       int64
	EntityVersion  int
	CampaignID     int64
	CampaignTaskID int64
	Status         string
	Attempts       int
	MaxAttempts    int
	LastErrorCode  string
	CreatedAt      time.Time
}

type NotificationRule struct {
	ID          int64
	ClinicID    int64
	TriggerKind string
	LeadMinutes int
	TemplateID  int64
	Enabled     bool
	DailyQuota  int
}

func (s Store) UpsertNotificationRule(ctx context.Context, clinicID int64, r NotificationRule) error {
	const op = "messaging.upsert_rule"
	if r.DailyQuota < 0 || r.LeadMinutes < 0 || r.LeadMinutes > 259200 {
		return fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	var tpl sql.NullInt64
	if r.TemplateID > 0 {
		tpl = sql.NullInt64{Int64: r.TemplateID, Valid: true}
	}
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO notification_rules(clinic_id, trigger_kind, lead_minutes, template_id, enabled, daily_quota, updated_at)
		 VALUES($1,$2,$3,$4,$5,$6,$7)
		 ON CONFLICT (clinic_id, trigger_kind) DO UPDATE SET
		   lead_minutes=EXCLUDED.lead_minutes, template_id=EXCLUDED.template_id,
		   enabled=EXCLUDED.enabled, daily_quota=EXCLUDED.daily_quota, updated_at=EXCLUDED.updated_at`,
		clinicID, r.TriggerKind, r.LeadMinutes, tpl, r.Enabled, r.DailyQuota, s.now().UTC(),
	)
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return nil
}

func (s Store) ListNotificationRules(ctx context.Context, clinicID int64) ([]NotificationRule, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, clinic_id, trigger_kind, lead_minutes, COALESCE(template_id,0), enabled, daily_quota
		 FROM notification_rules WHERE clinic_id=$1 ORDER BY trigger_kind ASC`,
		clinicID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NotificationRule
	for rows.Next() {
		var r NotificationRule
		if err := rows.Scan(&r.ID, &r.ClinicID, &r.TriggerKind, &r.LeadMinutes, &r.TemplateID, &r.Enabled, &r.DailyQuota); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s Store) UpdateNotificationRule(ctx context.Context, clinicID int64, r NotificationRule) error {
	const op = "messaging.update_rule"
	if r.LeadMinutes < 0 || r.LeadMinutes > 43200 || r.DailyQuota < 0 || r.DailyQuota > 10000 || r.TemplateID < 0 {
		return fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE notification_rules
		SET lead_minutes=$3, daily_quota=$4, template_id=NULLIF($5::bigint,0), updated_at=$6
		WHERE clinic_id=$1 AND id=$2`, clinicID, r.ID, r.LeadMinutes, r.DailyQuota, r.TemplateID, s.now().UTC())
	return notificationRuleWriteResult(op, res, err)
}

func (s Store) SetNotificationRuleEnabled(ctx context.Context, clinicID, id int64, enabled bool) error {
	const op = "messaging.set_rule_enabled"
	res, err := s.db.ExecContext(ctx, `UPDATE notification_rules SET enabled=$3,
		updated_at=CASE WHEN enabled<>$3 THEN $4 ELSE updated_at END
		WHERE clinic_id=$1 AND id=$2`, clinicID, id, enabled, s.now().UTC())
	return notificationRuleWriteResult(op, res, err)
}

func notificationRuleWriteResult(op string, result sql.Result, err error) error {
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
	return nil
}

// Enqueue persists an idempotent email intent. Missing recipient opens an operational alert instead of failing silently.
func (s Store) Enqueue(ctx context.Context, clinicID int64, alStore alerts.Store, in EnqueueInput) (int64, error) {
	const op = "messaging.enqueue"
	in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	in.RecipientEmail = strings.ToLower(strings.TrimSpace(in.RecipientEmail))
	in.Subject = strings.TrimSpace(in.Subject)
	if in.IdempotencyKey == "" || in.Subject == "" {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if in.RecipientKind != "client" && in.RecipientKind != "professional" {
		in.RecipientKind = "client"
	}
	if in.MaxAttempts <= 0 || in.MaxAttempts > 10 {
		in.MaxAttempts = 3
	}
	if in.EntityVersion <= 0 {
		in.EntityVersion = 1
	}
	nextAt := in.NextAttemptAt
	if nextAt.IsZero() {
		nextAt = s.now()
	}
	status := OutboxQueued
	errCode := ""
	if in.RecipientEmail == "" {
		status = OutboxFailed
		errCode = "missing_email"
	}
	var camp, task sql.NullInt64
	if in.CampaignID > 0 {
		camp = sql.NullInt64{Int64: in.CampaignID, Valid: true}
	}
	if in.CampaignTaskID > 0 {
		task = sql.NullInt64{Int64: in.CampaignTaskID, Valid: true}
	}
	var id int64
	err := s.db.QueryRowContext(
		ctx,
		`INSERT INTO email_outbox(
			clinic_id, idempotency_key, recipient_email, recipient_kind, subject, body,
			entity_type, entity_id, entity_version, campaign_id, campaign_task_id,
			status, max_attempts, next_attempt_at, last_error_code, created_at, updated_at
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$16)
		ON CONFLICT (clinic_id, idempotency_key) DO NOTHING
		RETURNING id`,
		clinicID, in.IdempotencyKey, in.RecipientEmail, in.RecipientKind, in.Subject, in.Body,
		in.EntityType, in.EntityID, in.EntityVersion, camp, task,
		status, in.MaxAttempts, nextAt.UTC(), errCode, s.now().UTC(),
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		if err := s.db.QueryRowContext(ctx, `SELECT id FROM email_outbox WHERE clinic_id=$1 AND idempotency_key=$2`, clinicID, in.IdempotencyKey).Scan(&id); err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		return id, nil
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if status == OutboxFailed && errCode == "missing_email" {
		if _, err := alStore.UpsertOpen(ctx, clinicID, alerts.UpsertInput{
			RuleKey: alerts.RuleMissingEmail, OccurrenceKey: "outbox:" + in.IdempotencyKey,
			EntityType: in.EntityType, EntityID: in.EntityID, Reason: "Destinatário sem e-mail cadastrado",
		}); err != nil {
			return id, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	return id, nil
}

// ProcessBatch claims queued jobs with FOR UPDATE SKIP LOCKED and a lease, commits before SMTP send,
// revalidates entity versions/eligibility, and classifies transient, permanent, and ambiguous failures.
func (s Store) ProcessBatch(ctx context.Context, sender Sender, alStore alerts.Store, limit int, leaseDuration time.Duration) (int, error) {
	if limit <= 0 {
		limit = 20
	}
	if leaseDuration <= 0 {
		leaseDuration = 2 * time.Minute
	}
	now := s.now().UTC()
	leaseUntil := now.Add(leaseDuration)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(
		ctx,
		`SELECT id, clinic_id, idempotency_key, recipient_email, recipient_kind, subject, body,
		        entity_type, entity_id, entity_version, COALESCE(campaign_id,0), COALESCE(campaign_task_id,0),
		        attempts, max_attempts, created_at
		 FROM email_outbox
		 WHERE status='queued' AND next_attempt_at <= $1 AND (lease_until IS NULL OR lease_until <= $1)
		 ORDER BY next_attempt_at ASC, id ASC
		 LIMIT $2
		 FOR UPDATE SKIP LOCKED`,
		now, limit,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	var jobs []OutboxJob
	for rows.Next() {
		var j OutboxJob
		if err := rows.Scan(
			&j.ID, &j.ClinicID, &j.IdempotencyKey, &j.RecipientEmail, &j.RecipientKind, &j.Subject, &j.Body,
			&j.EntityType, &j.EntityID, &j.EntityVersion, &j.CampaignID, &j.CampaignTaskID,
			&j.Attempts, &j.MaxAttempts, &j.CreatedAt,
		); err != nil {
			rows.Close()
			_ = tx.Rollback()
			return 0, err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	for _, j := range jobs {
		if _, err := tx.ExecContext(ctx, `UPDATE email_outbox SET lease_until=$2, updated_at=$3 WHERE id=$1`, j.ID, leaseUntil, now); err != nil {
			_ = tx.Rollback()
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}

	execRetry := func(query string, args ...any) error {
		var lastErr error
		for attempt := 0; attempt < 3; attempt++ {
			if _, err := s.db.ExecContext(ctx, query, args...); err == nil {
				return nil
			} else {
				lastErr = err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 25 * time.Millisecond):
			}
		}
		return lastErr
	}

	var batchErrs []error
	processed := 0
	for _, j := range jobs {
		processed++
		// Stale cutoff protection: never blast retroactively after long downtime.
		if now.Sub(j.CreatedAt) > DefaultStaleCutoff {
			if err := execRetry(`UPDATE email_outbox SET status='cancelled', last_error_code='stale_cutoff', lease_until=NULL, updated_at=$2 WHERE id=$1`, j.ID, now); err != nil {
				batchErrs = append(batchErrs, err)
			}
			if _, err := alStore.UpsertOpen(ctx, j.ClinicID, alerts.UpsertInput{
				RuleKey: alerts.RuleEmailFailed, OccurrenceKey: fmt.Sprintf("outbox_stale:%d", j.ID),
				EntityType: "email_outbox", EntityID: j.ID, Reason: "Envio atrasado cancelado para revisão manual",
			}); err != nil {
				batchErrs = append(batchErrs, err)
			}
			continue
		}
		if reason := s.revalidateJob(ctx, j); reason != "" {
			if err := execRetry(`UPDATE email_outbox SET status='cancelled', last_error_code=$2, lease_until=NULL, updated_at=$3 WHERE id=$1`, j.ID, reason, now); err != nil {
				batchErrs = append(batchErrs, err)
			}
			continue
		}
		sendCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := sender.Send(sendCtx, OutgoingEmail{To: j.RecipientEmail, Subject: j.Subject, Body: j.Body})
		cancel()

		if err == nil {
			if dbErr := execRetry(`UPDATE email_outbox SET status='accepted', attempts=attempts+1, last_error_code='', lease_until=NULL, updated_at=$2 WHERE id=$1`, j.ID, now); dbErr != nil {
				batchErrs = append(batchErrs, fmt.Errorf("outbox.mark_accepted id=%d: %w", j.ID, dbErr))
			}
			if j.EntityType == "client" && j.EntityID > 0 {
				var camp, task sql.NullInt64
				if j.CampaignID > 0 {
					camp = sql.NullInt64{Int64: j.CampaignID, Valid: true}
				}
				if j.CampaignTaskID > 0 {
					task = sql.NullInt64{Int64: j.CampaignTaskID, Valid: true}
				}
				if dbErr := execRetry(`INSERT INTO contacts(clinic_id, client_id, campaign_id, campaign_task_id, channel, event_kind, occurred_at) VALUES($1,$2,$3,$4,'email','email_accepted',$5)`, j.ClinicID, j.EntityID, camp, task, now); dbErr != nil {
					batchErrs = append(batchErrs, fmt.Errorf("outbox.record_contact id=%d: %w", j.ID, dbErr))
				}
			}
			continue
		}
		var se *SendError
		if errors.As(err, &se) {
			switch se.Kind {
			case SendErrAmbiguous:
				// NEVER blindly retry ambiguous acceptance.
				if dbErr := execRetry(`UPDATE email_outbox SET status='unknown', attempts=attempts+1, last_error_code=$2, lease_until=NULL, updated_at=$3 WHERE id=$1`, j.ID, se.Code, now); dbErr != nil {
					batchErrs = append(batchErrs, fmt.Errorf("outbox.mark_unknown id=%d: %w", j.ID, dbErr))
				}
				if _, aErr := alStore.UpsertOpen(ctx, j.ClinicID, alerts.UpsertInput{
					RuleKey: alerts.RuleEmailUnknown, OccurrenceKey: fmt.Sprintf("outbox_unknown:%d", j.ID),
					EntityType: "email_outbox", EntityID: j.ID, Reason: "Resultado de e-mail ambíguo; revise antes de reenviar",
				}); aErr != nil {
					batchErrs = append(batchErrs, aErr)
				}
				continue
			case SendErrPermanent:
				if dbErr := execRetry(`UPDATE email_outbox SET status='failed', attempts=attempts+1, last_error_code=$2, lease_until=NULL, updated_at=$3 WHERE id=$1`, j.ID, se.Code, now); dbErr != nil {
					batchErrs = append(batchErrs, fmt.Errorf("outbox.mark_failed id=%d: %w", j.ID, dbErr))
				}
				if _, aErr := alStore.UpsertOpen(ctx, j.ClinicID, alerts.UpsertInput{
					RuleKey: alerts.RuleEmailFailed, OccurrenceKey: fmt.Sprintf("outbox_fail:%d", j.ID),
					EntityType: "email_outbox", EntityID: j.ID, Reason: "Falha permanente no envio de e-mail",
				}); aErr != nil {
					batchErrs = append(batchErrs, aErr)
				}
				continue
			}
		}
		nextAttempts := j.Attempts + 1
		if nextAttempts >= j.MaxAttempts {
			if dbErr := execRetry(`UPDATE email_outbox SET status='failed', attempts=$2, last_error_code='max_attempts', lease_until=NULL, updated_at=$3 WHERE id=$1`, j.ID, nextAttempts, now); dbErr != nil {
				batchErrs = append(batchErrs, fmt.Errorf("outbox.mark_max_attempts id=%d: %w", j.ID, dbErr))
			}
			if _, aErr := alStore.UpsertOpen(ctx, j.ClinicID, alerts.UpsertInput{
				RuleKey: alerts.RuleEmailFailed, OccurrenceKey: fmt.Sprintf("outbox_fail:%d", j.ID),
				EntityType: "email_outbox", EntityID: j.ID, Reason: "Falha no envio de e-mail após tentativas",
			}); aErr != nil {
				batchErrs = append(batchErrs, aErr)
			}
			continue
		}
		backoff := time.Duration(1<<uint(nextAttempts)) * time.Minute
		if dbErr := execRetry(`UPDATE email_outbox SET attempts=$2, next_attempt_at=$3, last_error_code='transient_retry', lease_until=NULL, updated_at=$4 WHERE id=$1`, j.ID, nextAttempts, now.Add(backoff), now); dbErr != nil {
			batchErrs = append(batchErrs, fmt.Errorf("outbox.schedule_retry id=%d: %w", j.ID, dbErr))
		}
	}
	return processed, errors.Join(batchErrs...)
}

func (s Store) revalidateJob(ctx context.Context, j OutboxJob) string {
	if j.EntityType == "appointment" && j.EntityID > 0 {
		var version int
		var status string
		err := s.db.QueryRowContext(ctx, `SELECT version, status FROM appointments WHERE clinic_id=$1 AND id=$2`, j.ClinicID, j.EntityID).Scan(&version, &status)
		if err != nil {
			return "appointment_missing"
		}
		if version != j.EntityVersion {
			return "appointment_version_stale"
		}
		if status == "cancelled" || status == "rescheduled" || status == "no_show" {
			return "appointment_inactive"
		}
	}
	if j.CampaignID > 0 {
		var cStatus string
		if err := s.db.QueryRowContext(ctx, `SELECT status FROM campaigns WHERE clinic_id=$1 AND id=$2`, j.ClinicID, j.CampaignID).Scan(&cStatus); err != nil || cStatus != "active" {
			return "campaign_not_active"
		}
	}
	if j.CampaignTaskID > 0 {
		var optOut, active, consent bool
		err := s.db.QueryRowContext(
			ctx,
			`SELECT cl.active, cl.marketing_consent, cl.marketing_opt_out
			 FROM campaign_tasks ct JOIN clients cl ON cl.clinic_id=ct.clinic_id AND cl.id=ct.client_id
			 WHERE ct.clinic_id=$1 AND ct.id=$2`,
			j.ClinicID, j.CampaignTaskID,
		).Scan(&active, &consent, &optOut)
		if err != nil || !active || !consent || optOut {
			return "client_not_eligible"
		}
	}
	return ""
}

func (s Store) ResolveUnknown(ctx context.Context, clinicID, actorID, id int64, resolution string) error {
	const op = "messaging.resolve_unknown"
	status := OutboxCancelled
	if resolution == "accepted" {
		status = OutboxAccepted
	}
	res, err := s.db.ExecContext(ctx, `UPDATE email_outbox SET status=$3, last_error_code='manual_review', updated_at=$4 WHERE clinic_id=$1 AND id=$2 AND status='unknown'`, clinicID, id, status, s.now().UTC())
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
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'outbox.resolved_unknown','email_outbox',$3)`, clinicID, actor, id)
	return nil
}

func (s Store) ListOutbox(ctx context.Context, clinicID int64, limit int) ([]OutboxJob, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, clinic_id, idempotency_key, recipient_email, recipient_kind, subject,
		        status, attempts, max_attempts, last_error_code, created_at
		 FROM email_outbox WHERE clinic_id=$1 ORDER BY id DESC LIMIT $2`,
		clinicID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OutboxJob
	for rows.Next() {
		var j OutboxJob
		if err := rows.Scan(&j.ID, &j.ClinicID, &j.IdempotencyKey, &j.RecipientEmail, &j.RecipientKind, &j.Subject, &j.Status, &j.Attempts, &j.MaxAttempts, &j.LastErrorCode, &j.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s Store) CountOutboxStates(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT status, COUNT(*) FROM email_outbox GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err == nil {
			out[st] = n
		}
	}
	return out, rows.Err()
}

type AppointmentNotification struct {
	ClinicID       int64
	AppointmentID  int64
	Version        int
	ClientID       int64
	ProfessionalID int64
	StartAt        time.Time
	Timezone       string
	TriggerKind    string
	Now            time.Time
}

func defaultAppointmentMessage(trigger string, vars TemplateVars) (string, string) {
	switch trigger {
	case "appointment_confirm":
		return "Confirmação de agendamento", fmt.Sprintf("Oi, %s! Seu horário com %s está reservado para %s às %s.", vars.Name, vars.Professional, vars.Date, vars.Time)
	case "appointment_reminder":
		return "Lembrete de agendamento", fmt.Sprintf("Oi, %s! Lembramos seu horário com %s em %s às %s.", vars.Name, vars.Professional, vars.Date, vars.Time)
	case "appointment_change":
		return "Alteração de agendamento", fmt.Sprintf("Oi, %s! Seu horário com %s foi reagendado para %s às %s.", vars.Name, vars.Professional, vars.Date, vars.Time)
	case "appointment_cancel":
		return "Cancelamento de agendamento", fmt.Sprintf("Oi, %s! Seu horário com %s em %s às %s foi cancelado.", vars.Name, vars.Professional, vars.Date, vars.Time)
	case "post_procedure_care":
		return "Cuidados pós-procedimento", fmt.Sprintf("Oi, %s! Obrigada pela visita com %s em %s. Lembre-se de seguir as orientações de cuidados pós-procedimento.", vars.Name, vars.Professional, vars.Date)
	case "return_reminder":
		return "Hora do seu retorno", fmt.Sprintf("Oi, %s! Já está chegando o período ideal para o seu retorno com %s. Quer agendar um horário?", vars.Name, vars.Professional)
	default:
		return "Atualização de agendamento", fmt.Sprintf("Oi, %s! Atualização sobre seu horário com %s em %s às %s.", vars.Name, vars.Professional, vars.Date, vars.Time)
	}
}

func loadOutboxLocation(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	if loc, err := time.LoadLocation("America/Manaus"); err == nil {
		return loc
	}
	return time.FixedZone("America/Manaus", -4*3600)
}

// CancelAppointmentOutboxTx cancels queued outbox intents for an appointment inside the caller's transaction.
func CancelAppointmentOutboxTx(ctx context.Context, tx *sql.Tx, clinicID, appointmentID int64, reason string, now time.Time) error {
	if now.IsZero() {
		now = time.Now()
	}
	_, err := tx.ExecContext(
		ctx,
		`UPDATE email_outbox
		 SET status='cancelled', last_error_code=$3, lease_until=NULL, updated_at=$4
		 WHERE clinic_id=$1 AND entity_type='appointment' AND entity_id=$2 AND status='queued'`,
		clinicID, appointmentID, reason, now.UTC(),
	)
	return err
}

// EnqueueAppointmentTriggerTx enqueues an idempotent email intent inside the appointment transaction
// when the corresponding clinic notification_rule is enabled. It is a no-op when disabled/missing.
func EnqueueAppointmentTriggerTx(ctx context.Context, tx *sql.Tx, in AppointmentNotification) error {
	var leadMinutes, dailyQuota int
	var tplID sql.NullInt64
	err := tx.QueryRowContext(
		ctx,
		`SELECT lead_minutes, daily_quota, template_id
		 FROM notification_rules
		 WHERE clinic_id=$1 AND trigger_kind=$2 AND enabled=true`,
		in.ClinicID, in.TriggerKind,
	).Scan(&leadMinutes, &dailyQuota, &tplID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	nowUTC := in.Now.UTC()
	if in.Now.IsZero() {
		nowUTC = time.Now().UTC()
	}
	loc := loadOutboxLocation(in.Timezone)
	localNow := nowUTC.In(loc)
	todayLocal := localNow.Format("2006-01-02")
	localDayStartUTC := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc).UTC()

	if dailyQuota > 0 {
		var sentToday int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM email_outbox WHERE clinic_id=$1 AND created_at >= $2`,
			in.ClinicID, localDayStartUTC,
		).Scan(&sentToday); err != nil {
			return err
		}
		if sentToday >= dailyQuota {
			_, err := tx.ExecContext(
				ctx,
				`INSERT INTO alerts(clinic_id, rule_key, occurrence_key, entity_type, entity_id, owner_professional_id, reason, status)
				 VALUES($1, $2, $3, 'notification_rule', 0, $4, 'Cota diária de e-mails atingida', 'open')
				 ON CONFLICT (clinic_id, rule_key, occurrence_key) DO NOTHING`,
				in.ClinicID, alerts.RuleEmailFailed, "quota:"+todayLocal, in.ProfessionalID,
			)
			return err
		}
	}

	var clientName, clientEmail, profName string
	if err := tx.QueryRowContext(ctx, `SELECT name, email FROM clients WHERE clinic_id=$1 AND id=$2`, in.ClinicID, in.ClientID).Scan(&clientName, &clientEmail); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT name FROM professionals WHERE clinic_id=$1 AND id=$2`, in.ClinicID, in.ProfessionalID).Scan(&profName); err != nil {
		return err
	}

	localStart := in.StartAt.In(loc)
	vars := TemplateVars{
		Name:         clientName,
		Professional: profName,
		Date:         localStart.Format("02/01/2006"),
		Time:         localStart.Format("15:04"),
	}
	subject, body := defaultAppointmentMessage(in.TriggerKind, vars)
	if tplID.Valid && tplID.Int64 > 0 {
		var tplBody string
		if err := tx.QueryRowContext(ctx, `SELECT body FROM message_templates WHERE clinic_id=$1 AND id=$2 AND active=true`, in.ClinicID, tplID.Int64).Scan(&tplBody); err == nil {
			if rendered, rErr := RenderTemplate(tplBody, vars); rErr == nil {
				body = rendered
			}
		}
	}

	version := in.Version
	if version <= 0 {
		version = 1
	}
	idemKey := fmt.Sprintf("appt:%d:v%d:%s", in.AppointmentID, version, in.TriggerKind)
	recipient := strings.ToLower(strings.TrimSpace(clientEmail))

	nextAt := nowUTC
	if in.TriggerKind == "appointment_reminder" && leadMinutes > 0 {
		candidate := in.StartAt.UTC().Add(-time.Duration(leadMinutes) * time.Minute)
		if candidate.After(nowUTC) {
			nextAt = candidate
		}
	} else if (in.TriggerKind == "post_procedure_care" || in.TriggerKind == "return_reminder") && leadMinutes > 0 {
		nextAt = nowUTC.Add(time.Duration(leadMinutes) * time.Minute)
	}

	status := OutboxQueued
	errCode := ""
	if recipient == "" {
		status = OutboxFailed
		errCode = "missing_email"
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO email_outbox(
			clinic_id, idempotency_key, recipient_email, recipient_kind, subject, body,
			entity_type, entity_id, entity_version, status, max_attempts, next_attempt_at,
			last_error_code, created_at, updated_at
		) VALUES($1,$2,$3,'client',$4,$5,'appointment',$6,$7,$8,3,$9,$10,$11,$11)
		ON CONFLICT (clinic_id, idempotency_key) DO NOTHING`,
		in.ClinicID, idemKey, recipient, subject, body,
		in.AppointmentID, version, status, nextAt, errCode, nowUTC,
	); err != nil {
		return err
	}
	if status == OutboxFailed {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO alerts(clinic_id, rule_key, occurrence_key, entity_type, entity_id, owner_professional_id, reason, status)
			 VALUES($1, $2, $3, 'appointment', $4, $5, 'Cliente sem e-mail cadastrado para notificação', 'open')
			 ON CONFLICT (clinic_id, rule_key, occurrence_key) DO NOTHING`,
			in.ClinicID, alerts.RuleMissingEmail, "outbox:"+idemKey, in.AppointmentID, in.ProfessionalID,
		)
		return err
	}
	return nil
}
