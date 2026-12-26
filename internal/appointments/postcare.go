package appointments

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/platform/fault"
)

const (
	PostCareKindCare   = "post_care"
	PostCareKindReturn = "return_reminder"

	PostCareStatusPending   = "pending"
	PostCareStatusSent      = "sent"
	PostCareStatusDismissed = "dismissed"
)

// PostCareSettings controls automatic post-procedure care and return tasks generated when an appointment completes.
type PostCareSettings struct {
	ClinicID           int64
	Enabled            bool
	PostCareDelayHours int
	ReturnReminderDays int
	PostCareMessage    string
	UpdatedAt          time.Time
}

// PostCareTask represents a scheduled post-procedure message or return reminder.
type PostCareTask struct {
	ID               int64
	ClinicID         int64
	AppointmentID    int64
	ClientID         int64
	ClientName       string
	ClientPhone      string
	ProfessionalName string
	Kind             string
	Status           string
	DueAt            time.Time
	Message          string
}

// DefaultPostCareSettings returns sensible defaults when no row exists for the clinic yet.
func DefaultPostCareSettings(clinicID int64) PostCareSettings {
	return PostCareSettings{
		ClinicID:           clinicID,
		Enabled:            true,
		PostCareDelayHours: 2,
		ReturnReminderDays: 15,
	}
}

// GetPostCareSettings loads clinic post-care settings (or defaults if unset).
func (s Store) GetPostCareSettings(ctx context.Context, clinicID int64) (PostCareSettings, error) {
	const op = "appointments.get_postcare_settings"
	var out PostCareSettings
	err := s.db.QueryRowContext(
		ctx,
		`SELECT clinic_id, enabled, post_care_delay_hours, return_reminder_days, post_care_message, updated_at
		 FROM clinic_postcare_settings WHERE clinic_id=$1`,
		clinicID,
	).Scan(&out.ClinicID, &out.Enabled, &out.PostCareDelayHours, &out.ReturnReminderDays, &out.PostCareMessage, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultPostCareSettings(clinicID), nil
	}
	if err != nil {
		return PostCareSettings{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return out, nil
}

// UpsertPostCareSettings persists clinic post-care and return reminder defaults.
func (s Store) UpsertPostCareSettings(ctx context.Context, clinicID, actorID int64, in PostCareSettings) (PostCareSettings, error) {
	const op = "appointments.upsert_postcare_settings"
	if in.PostCareDelayHours < 0 || in.PostCareDelayHours > 168 {
		return PostCareSettings{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if in.ReturnReminderDays < 0 || in.ReturnReminderDays > 365 {
		return PostCareSettings{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	msg := strings.TrimSpace(in.PostCareMessage)
	if len(msg) > 1000 {
		return PostCareSettings{}, fault.New(fault.CodeTemplateTooLong, op, 400, nil)
	}
	now := s.now().UTC()
	var out PostCareSettings
	if err := s.db.QueryRowContext(
		ctx,
		`INSERT INTO clinic_postcare_settings(clinic_id, enabled, post_care_delay_hours, return_reminder_days, post_care_message, updated_at)
		 VALUES($1,$2,$3,$4,$5,$6)
		 ON CONFLICT (clinic_id) DO UPDATE
		 SET enabled = EXCLUDED.enabled,
		     post_care_delay_hours = EXCLUDED.post_care_delay_hours,
		     return_reminder_days = EXCLUDED.return_reminder_days,
		     post_care_message = EXCLUDED.post_care_message,
		     updated_at = EXCLUDED.updated_at
		 RETURNING clinic_id, enabled, post_care_delay_hours, return_reminder_days, post_care_message, updated_at`,
		clinicID, in.Enabled, in.PostCareDelayHours, in.ReturnReminderDays, msg, now,
	).Scan(&out.ClinicID, &out.Enabled, &out.PostCareDelayHours, &out.ReturnReminderDays, &out.PostCareMessage, &out.UpdatedAt); err != nil {
		return PostCareSettings{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'postcare_settings.updated','clinic_postcare_settings',$1)`, clinicID, actor)
	return out, nil
}

func schedulePostCareTx(ctx context.Context, tx *sql.Tx, clinicID, appointmentID, clientID, profID int64, tz string, now time.Time) error {
	var enabled bool
	var delayHours, returnDays int
	var customMsg string
	err := tx.QueryRowContext(
		ctx,
		`SELECT enabled, post_care_delay_hours, return_reminder_days, post_care_message
		 FROM clinic_postcare_settings WHERE clinic_id=$1`,
		clinicID,
	).Scan(&enabled, &delayHours, &returnDays, &customMsg)
	if errors.Is(err, sql.ErrNoRows) {
		def := DefaultPostCareSettings(clinicID)
		enabled, delayHours, returnDays, customMsg = def.Enabled, def.PostCareDelayHours, def.ReturnReminderDays, def.PostCareMessage
	} else if err != nil {
		return err
	}
	if !enabled {
		return nil
	}

	var clientName, profName string
	if err := tx.QueryRowContext(ctx, `SELECT name FROM clients WHERE clinic_id=$1 AND id=$2`, clinicID, clientID).Scan(&clientName); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT name FROM professionals WHERE clinic_id=$1 AND id=$2`, clinicID, profID).Scan(&profName); err != nil {
		return err
	}

	careMsg := strings.TrimSpace(customMsg)
	if careMsg == "" {
		careMsg = fmt.Sprintf("Oi, %s! Obrigada pela visita com %s. Lembre-se de seguir as orientações de cuidados pós-procedimento e nos avisar se tiver qualquer dúvida.", clientName, profName)
	}
	careDue := now.UTC().Add(time.Duration(delayHours) * time.Hour)
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO post_procedure_tasks(clinic_id, appointment_id, client_id, professional_id, kind, status, due_at, message)
		 VALUES($1,$2,$3,$4,$5,'pending',$6,$7)
		 ON CONFLICT (clinic_id, appointment_id, kind) DO NOTHING`,
		clinicID, appointmentID, clientID, profID, PostCareKindCare, careDue, careMsg,
	); err != nil {
		return err
	}

	if returnDays > 0 {
		retDue := now.UTC().AddDate(0, 0, returnDays)
		retMsg := fmt.Sprintf("Oi, %s! Já está chegando a hora do seu retorno com %s. Quer que eu te mande os horários disponíveis?", clientName, profName)
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO post_procedure_tasks(clinic_id, appointment_id, client_id, professional_id, kind, status, due_at, message)
			 VALUES($1,$2,$3,$4,$5,'pending',$6,$7)
			 ON CONFLICT (clinic_id, appointment_id, kind) DO NOTHING`,
			clinicID, appointmentID, clientID, profID, PostCareKindReturn, retDue, retMsg,
		); err != nil {
			return err
		}
		loc := dashboard.LoadLocation(tz)
		retDate := retDue.In(loc).Format("2006-01-02")
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE clients SET return_due_on=$3
			 WHERE clinic_id=$1 AND id=$2 AND (return_due_on IS NULL OR return_due_on < $3::date)`,
			clinicID, clientID, retDate,
		); err != nil {
			return err
		}
	}
	return nil
}

// ListPostCareTasksByAppointment returns tasks linked to a specific appointment.
func (s Store) ListPostCareTasksByAppointment(ctx context.Context, clinicID, appointmentID int64) ([]PostCareTask, error) {
	const op = "appointments.list_postcare_by_appt"
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT t.id, t.clinic_id, t.appointment_id, t.client_id, c.name, c.phone_e164, p.name, t.kind, t.status, t.due_at, t.message
		 FROM post_procedure_tasks t
		 JOIN clients c ON c.clinic_id=t.clinic_id AND c.id=t.client_id
		 JOIN professionals p ON p.clinic_id=t.clinic_id AND p.id=t.professional_id
		 WHERE t.clinic_id=$1 AND t.appointment_id=$2
		 ORDER BY t.due_at ASC, t.id ASC`,
		clinicID, appointmentID,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var out []PostCareTask
	for rows.Next() {
		var tk PostCareTask
		if err := rows.Scan(&tk.ID, &tk.ClinicID, &tk.AppointmentID, &tk.ClientID, &tk.ClientName, &tk.ClientPhone, &tk.ProfessionalName, &tk.Kind, &tk.Status, &tk.DueAt, &tk.Message); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		out = append(out, tk)
	}
	return out, rows.Err()
}

// ListPendingPostCareTasks returns upcoming or due pending post-procedure tasks for a clinic.
func (s Store) ListPendingPostCareTasks(ctx context.Context, clinicID int64, limit int) ([]PostCareTask, error) {
	const op = "appointments.list_pending_postcare"
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT t.id, t.clinic_id, t.appointment_id, t.client_id, c.name, c.phone_e164, p.name, t.kind, t.status, t.due_at, t.message
		 FROM post_procedure_tasks t
		 JOIN clients c ON c.clinic_id=t.clinic_id AND c.id=t.client_id
		 JOIN professionals p ON p.clinic_id=t.clinic_id AND p.id=t.professional_id
		 WHERE t.clinic_id=$1 AND t.status='pending'
		 ORDER BY t.due_at ASC, t.id ASC
		 LIMIT $2`,
		clinicID, limit,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var out []PostCareTask
	for rows.Next() {
		var tk PostCareTask
		if err := rows.Scan(&tk.ID, &tk.ClinicID, &tk.AppointmentID, &tk.ClientID, &tk.ClientName, &tk.ClientPhone, &tk.ProfessionalName, &tk.Kind, &tk.Status, &tk.DueAt, &tk.Message); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		out = append(out, tk)
	}
	return out, rows.Err()
}

// UpdatePostCareTaskStatus marks a post-procedure task as sent or dismissed.
func (s Store) UpdatePostCareTaskStatus(ctx context.Context, clinicID, actorID, taskID int64, status string) (PostCareTask, error) {
	const op = "appointments.update_postcare_task"
	if status != PostCareStatusSent && status != PostCareStatusDismissed {
		return PostCareTask{}, fault.New(fault.CodeInvalidTransition, op, 400, nil)
	}
	now := s.now().UTC()
	var sentAt sql.NullTime
	if status == PostCareStatusSent {
		sentAt = sql.NullTime{Time: now, Valid: true}
	}
	var out PostCareTask
	err := s.db.QueryRowContext(
		ctx,
		`UPDATE post_procedure_tasks
		 SET status=$3, sent_at=COALESCE($4, sent_at), updated_at=$5
		 WHERE clinic_id=$1 AND id=$2 AND status='pending'
		 RETURNING id, clinic_id, appointment_id, client_id, kind, status, due_at, message`,
		clinicID, taskID, status, sentAt, now,
	).Scan(&out.ID, &out.ClinicID, &out.AppointmentID, &out.ClientID, &out.Kind, &out.Status, &out.DueAt, &out.Message)
	if errors.Is(err, sql.ErrNoRows) {
		return PostCareTask{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return PostCareTask{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,$3,'post_procedure_task',$4)`, clinicID, actor, "postcare_task."+status, taskID)
	return out, nil
}

