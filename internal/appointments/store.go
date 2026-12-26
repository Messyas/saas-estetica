package appointments

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/messaging"
	"estetica/internal/platform/fault"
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

func (s Store) hasOverlap(ctx context.Context, tx *sql.Tx, clinicID, professionalID int64, startAt, endAt time.Time, excludeID int64) (bool, error) {
	var exists bool
	err := tx.QueryRowContext(
		ctx,
		`SELECT EXISTS (
		   SELECT 1
		   FROM appointments
		   WHERE clinic_id = $1
		     AND professional_id = $2
		     AND id <> $3
		     AND status IN ('scheduled', 'confirmed', 'waiting', 'in_progress')
		     AND start_at < $5
		     AND end_at > $4
		 )`,
		clinicID, professionalID, excludeID, startAt, endAt,
	).Scan(&exists)
	return exists, err
}

func (s Store) Book(ctx context.Context, clinicID, actorID int64, in BookInput) (int64, error) {
	const op = "appointments.book"
	if in.ClientID <= 0 || in.ProfessionalID <= 0 || in.ServiceID <= 0 {
		return 0, fault.New(fault.CodeInactiveReference, op, 400, nil)
	}
	if !in.EndAt.After(in.StartAt) {
		return 0, fault.New(fault.CodeInvalidSchedule, op, 400, nil)
	}
	notes := strings.TrimSpace(in.Notes)
	if len(notes) > 1000 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	idemKey := strings.TrimSpace(in.IdempotencyKey)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	if idemKey != "" {
		var existing int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM appointments WHERE clinic_id=$1 AND idempotency_key=$2`, clinicID, idemKey).Scan(&existing)
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}

	var tz string
	if err := tx.QueryRowContext(ctx, `SELECT timezone FROM clinics WHERE id=$1 AND active`, clinicID).Scan(&tz); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	// Serialize bookings for the same professional inside the clinic.
	var lockedProf int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM professionals WHERE clinic_id=$1 AND id=$2 AND active FOR UPDATE`, clinicID, in.ProfessionalID).Scan(&lockedProf)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var clientActive bool
	err = tx.QueryRowContext(ctx, `SELECT active FROM clients WHERE clinic_id=$1 AND id=$2`, clinicID, in.ClientID).Scan(&clientActive)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !clientActive) {
		return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var svcKind string
	var svcActive bool
	err = tx.QueryRowContext(ctx, `SELECT kind, active FROM catalog_items WHERE clinic_id=$1 AND id=$2`, clinicID, in.ServiceID).Scan(&svcKind, &svcActive)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (!svcActive || svcKind != "service")) {
		return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	overlap, err := s.hasOverlap(ctx, tx, clinicID, in.ProfessionalID, in.StartAt.UTC(), in.EndAt.UTC(), 0)
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if overlap {
		return 0, fault.New(fault.CodeScheduleConflict, op, 409, nil)
	}

	var campaign sql.NullInt64
	if in.SourceCampaignID > 0 {
		campaign = sql.NullInt64{Int64: in.SourceCampaignID, Valid: true}
	}
	var id int64
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO appointments(clinic_id, client_id, professional_id, service_id, source_campaign_id, start_at, end_at, status, notes, idempotency_key)
VALUES($1, $2, $3, $4, $5, $6, $7, 'scheduled', $8, $9)
RETURNING id`,
		clinicID, in.ClientID, in.ProfessionalID, in.ServiceID, campaign, in.StartAt.UTC(), in.EndAt.UTC(), notes, idemKey,
	).Scan(&id)
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	now := s.now().UTC()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO appointment_events(clinic_id, appointment_id, actor_account_id, from_status, to_status, note, occurred_at)
VALUES($1, $2, $3, '', 'scheduled', $4, $5)`,
		clinicID, id, actor, notes, now,
	); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := dashboard.MarkClinicAppointmentBucketsTx(ctx, tx, clinicID, tz, in.StartAt); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	for _, trigger := range []string{"appointment_confirm", "appointment_reminder"} {
		if err := messaging.EnqueueAppointmentTriggerTx(ctx, tx, messaging.AppointmentNotification{
			ClinicID: clinicID, AppointmentID: id, Version: 1,
			ClientID: in.ClientID, ProfessionalID: in.ProfessionalID,
			StartAt: in.StartAt.UTC(), Timezone: tz, TriggerKind: trigger, Now: now,
		}); err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return id, nil
}

func (s Store) Transition(ctx context.Context, clinicID, actorID, id int64, toStatus, note string) error {
	const op = "appointments.transition"
	note = strings.TrimSpace(note)
	if len(note) > 500 {
		return fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var tz string
	if err := tx.QueryRowContext(ctx, `SELECT timezone FROM clinics WHERE id=$1`, clinicID).Scan(&tz); err != nil {
		return fault.New(fault.CodeResourceNotFound, op, 404, err)
	}

	var current string
	var clientID, profID int64
	var startAt time.Time
	var cameAt sql.NullTime
	err = tx.QueryRowContext(
		ctx,
		`SELECT client_id, professional_id, status, start_at, came_at FROM appointments WHERE clinic_id=$1 AND id=$2 FOR UPDATE`,
		clinicID, id,
	).Scan(&clientID, &profID, &current, &startAt, &cameAt)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if !CanTransition(current, toStatus) {
		return fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}
	now := s.now().UTC()
	if toStatus == StatusNoShow && now.Before(startAt) {
		return fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}

	newCame := cameAt
	if toStatus == StatusWaiting && !newCame.Valid {
		newCame = sql.NullTime{Time: now, Valid: true}
	}
	var newVersion int
	if err := tx.QueryRowContext(
		ctx,
		`UPDATE appointments SET status=$3, came_at=$4, version=version+1, updated_at=$5 WHERE clinic_id=$1 AND id=$2 RETURNING version`,
		clinicID, id, toStatus, newCame, now,
	).Scan(&newVersion); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO appointment_events(clinic_id, appointment_id, actor_account_id, from_status, to_status, note, occurred_at)
VALUES($1, $2, $3, $4, $5, $6, $7)`,
		clinicID, id, actor, current, toStatus, note, now,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := dashboard.MarkClinicAppointmentBucketsTx(ctx, tx, clinicID, tz, startAt); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if toStatus == StatusCancelled {
		if err := messaging.CancelAppointmentOutboxTx(ctx, tx, clinicID, id, "appointment_cancelled", now); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if err := messaging.EnqueueAppointmentTriggerTx(ctx, tx, messaging.AppointmentNotification{
			ClinicID: clinicID, AppointmentID: id, Version: newVersion,
			ClientID: clientID, ProfessionalID: profID,
			StartAt: startAt, Timezone: tz, TriggerKind: "appointment_cancel", Now: now,
		}); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if toStatus == StatusCompleted {
		for _, trig := range []string{"post_procedure_care", "return_reminder"} {
			if err := messaging.EnqueueAppointmentTriggerTx(ctx, tx, messaging.AppointmentNotification{
				ClinicID: clinicID, AppointmentID: id, Version: newVersion,
				ClientID: clientID, ProfessionalID: profID,
				StartAt: startAt, Timezone: tz, TriggerKind: trig, Now: now,
			}); err != nil {
				return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
			}
		}
		if err := schedulePostCareTx(ctx, tx, clinicID, id, clientID, profID, tz, now); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) Reschedule(ctx context.Context, clinicID, actorID, origID, newProfID int64, newStart, newEnd time.Time, note string) (int64, error) {
	const op = "appointments.reschedule"
	if !newEnd.After(newStart) {
		return 0, fault.New(fault.CodeInvalidSchedule, op, 400, nil)
	}
	note = strings.TrimSpace(note)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var tz string
	if err := tx.QueryRowContext(ctx, `SELECT timezone FROM clinics WHERE id=$1 AND active`, clinicID).Scan(&tz); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var clientID, oldProfID, serviceID int64
	var campaign sql.NullInt64
	var origStatus string
	var origStart time.Time
	err = tx.QueryRowContext(
		ctx,
		`SELECT client_id, professional_id, service_id, source_campaign_id, status, start_at
		 FROM appointments
		 WHERE clinic_id=$1 AND id=$2
		 FOR UPDATE`,
		clinicID, origID,
	).Scan(&clientID, &oldProfID, &serviceID, &campaign, &origStatus, &origStart)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if origStatus != StatusScheduled && origStatus != StatusConfirmed {
		return 0, fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}
	if newProfID <= 0 {
		newProfID = oldProfID
	}

	// Lock professional row(s) in deterministic ascending ID order to avoid deadlocks.
	lockIDs := []int64{oldProfID}
	if newProfID != oldProfID {
		if newProfID < oldProfID {
			lockIDs = []int64{newProfID, oldProfID}
		} else {
			lockIDs = []int64{oldProfID, newProfID}
		}
	}
	for _, pid := range lockIDs {
		var active bool
		err := tx.QueryRowContext(ctx, `SELECT active FROM professionals WHERE clinic_id=$1 AND id=$2 FOR UPDATE`, clinicID, pid).Scan(&active)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && pid == newProfID && !active) {
			return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
		}
		if err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}

	overlap, err := s.hasOverlap(ctx, tx, clinicID, newProfID, newStart.UTC(), newEnd.UTC(), origID)
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if overlap {
		return 0, fault.New(fault.CodeScheduleConflict, op, 409, nil)
	}

	now := s.now().UTC()
	if _, err := tx.ExecContext(ctx, `UPDATE appointments SET status='rescheduled', version=version+1, updated_at=$3 WHERE clinic_id=$1 AND id=$2`, clinicID, origID, now); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var newID int64
	if err := tx.QueryRowContext(
		ctx,
		`INSERT INTO appointments(clinic_id, client_id, professional_id, service_id, previous_id, source_campaign_id, start_at, end_at, status, notes)
VALUES($1, $2, $3, $4, $5, $6, $7, $8, 'scheduled', $9)
RETURNING id`,
		clinicID, clientID, newProfID, serviceID, origID, campaign, newStart.UTC(), newEnd.UTC(), note,
	).Scan(&newID); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO appointment_events(clinic_id, appointment_id, actor_account_id, from_status, to_status, note, occurred_at)
VALUES($1, $2, $3, $4, 'rescheduled', $5, $6),
      ($1, $7, $3, '', 'scheduled', $5, $6)`,
		clinicID, origID, actor, origStatus, note, now, newID,
	); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := dashboard.MarkClinicAppointmentBucketsTx(ctx, tx, clinicID, tz, origStart); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := dashboard.MarkClinicAppointmentBucketsTx(ctx, tx, clinicID, tz, newStart); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := messaging.CancelAppointmentOutboxTx(ctx, tx, clinicID, origID, "appointment_rescheduled", now); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	for _, trigger := range []string{"appointment_change", "appointment_reminder"} {
		if err := messaging.EnqueueAppointmentTriggerTx(ctx, tx, messaging.AppointmentNotification{
			ClinicID: clinicID, AppointmentID: newID, Version: 1,
			ClientID: clientID, ProfessionalID: newProfID,
			StartAt: newStart.UTC(), Timezone: tz, TriggerKind: trigger, Now: now,
		}); err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return newID, nil
}

func (s Store) ListRange(ctx context.Context, clinicID, professionalID int64, startUTC, endUTC time.Time) ([]Appointment, error) {
	query := `SELECT a.id, a.clinic_id, a.client_id, c.name, NOT c.active, a.professional_id, p.name, a.service_id, i.name,
	                 COALESCE(a.previous_id, 0), a.start_at, a.end_at, a.status, a.came_at, a.notes
	          FROM appointments a
	          JOIN clients c ON c.clinic_id = a.clinic_id AND c.id = a.client_id
	          JOIN professionals p ON p.clinic_id = a.clinic_id AND p.id = a.professional_id
	          JOIN catalog_items i ON i.clinic_id = a.clinic_id AND i.id = a.service_id
	          WHERE a.clinic_id = $1 AND a.start_at >= $2 AND a.start_at < $3`
	args := []any{clinicID, startUTC.UTC(), endUTC.UTC()}
	if professionalID > 0 {
		args = append(args, professionalID)
		query += ` AND a.professional_id = $4`
	}
	query += ` ORDER BY a.start_at ASC, a.id ASC LIMIT 200`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Appointment
	for rows.Next() {
		var ap Appointment
		var came sql.NullTime
		if err := rows.Scan(
			&ap.ID, &ap.ClinicID, &ap.ClientID, &ap.ClientName, &ap.ClientArchived, &ap.ProfessionalID, &ap.ProfessionalName,
			&ap.ServiceID, &ap.ServiceName, &ap.PreviousID, &ap.StartAt, &ap.EndAt, &ap.Status, &came, &ap.Notes,
		); err != nil {
			return nil, err
		}
		if came.Valid {
			t := came.Time
			ap.CameAt = &t
		}
		out = append(out, ap)
	}
	return out, rows.Err()
}

func (s Store) Get(ctx context.Context, clinicID, id int64) (Appointment, error) {
	var ap Appointment
	var came sql.NullTime
	err := s.db.QueryRowContext(
		ctx,
		`SELECT a.id, a.clinic_id, a.client_id, c.name, NOT c.active, a.professional_id, p.name, a.service_id, i.name,
		        COALESCE(a.previous_id, 0), a.start_at, a.end_at, a.status, a.came_at, a.notes
		 FROM appointments a
		 JOIN clients c ON c.clinic_id = a.clinic_id AND c.id = a.client_id
		 JOIN professionals p ON p.clinic_id = a.clinic_id AND p.id = a.professional_id
		 JOIN catalog_items i ON i.clinic_id = a.clinic_id AND i.id = a.service_id
		 WHERE a.clinic_id = $1 AND a.id = $2`,
		clinicID, id,
	).Scan(
		&ap.ID, &ap.ClinicID, &ap.ClientID, &ap.ClientName, &ap.ClientArchived, &ap.ProfessionalID, &ap.ProfessionalName,
		&ap.ServiceID, &ap.ServiceName, &ap.PreviousID, &ap.StartAt, &ap.EndAt, &ap.Status, &came, &ap.Notes,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Appointment{}, fault.New(fault.CodeResourceNotFound, "appointments.get", 404, nil)
	}
	if err != nil {
		return Appointment{}, fault.New(fault.CodeDatabaseQueryFailed, "appointments.get", 503, err)
	}
	if came.Valid {
		t := came.Time
		ap.CameAt = &t
	}
	return ap, nil
}

func (s Store) GetDetail(ctx context.Context, clinicID, id int64) (Appointment, []Event, error) {
	ap, err := s.Get(ctx, clinicID, id)
	if err != nil {
		return Appointment{}, nil, err
	}

	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, from_status, to_status, note, occurred_at
		 FROM appointment_events
		 WHERE clinic_id = $1 AND appointment_id = $2
		 ORDER BY occurred_at ASC, id ASC`,
		clinicID, id,
	)
	if err != nil {
		return Appointment{}, nil, fault.New(fault.CodeDatabaseQueryFailed, "appointments.list_events", 503, err)
	}
	defer rows.Close()

	var events []Event
	for rows.Next() {
		var ev Event
		if err := rows.Scan(&ev.ID, &ev.FromStatus, &ev.ToStatus, &ev.Note, &ev.OccurredAt); err != nil {
			return Appointment{}, nil, fault.New(fault.CodeDatabaseQueryFailed, "appointments.list_events", 503, err)
		}
		events = append(events, ev)
	}
	return ap, events, rows.Err()
}

func (s Store) ListByClient(ctx context.Context, clinicID, clientID int64, limit int) ([]Appointment, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT a.id, a.clinic_id, a.client_id, c.name, a.professional_id, p.name, a.service_id, i.name,
		        COALESCE(a.previous_id, 0), a.start_at, a.end_at, a.status, a.came_at, a.notes
		 FROM appointments a
		 JOIN clients c ON c.clinic_id = a.clinic_id AND c.id = a.client_id
		 JOIN professionals p ON p.clinic_id = a.clinic_id AND p.id = a.professional_id
		 JOIN catalog_items i ON i.clinic_id = a.clinic_id AND i.id = a.service_id
		 WHERE a.clinic_id = $1 AND a.client_id = $2
		 ORDER BY a.start_at DESC, a.id DESC
		 LIMIT $3`,
		clinicID, clientID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Appointment
	for rows.Next() {
		var ap Appointment
		var came sql.NullTime
		if err := rows.Scan(
			&ap.ID, &ap.ClinicID, &ap.ClientID, &ap.ClientName, &ap.ProfessionalID, &ap.ProfessionalName,
			&ap.ServiceID, &ap.ServiceName, &ap.PreviousID, &ap.StartAt, &ap.EndAt, &ap.Status, &came, &ap.Notes,
		); err != nil {
			return nil, err
		}
		if came.Valid {
			t := came.Time
			ap.CameAt = &t
		}
		out = append(out, ap)
	}
	return out, rows.Err()
}

// NextByClient is independent of the descending, bounded history page.
func (s Store) NextByClient(ctx context.Context, clinicID, clientID int64, at time.Time) (Appointment, error) {
	var ap Appointment
	err := s.db.QueryRowContext(ctx, `SELECT a.id,a.start_at,i.name,p.name
 FROM appointments a
 JOIN catalog_items i ON i.clinic_id=a.clinic_id AND i.id=a.service_id
 JOIN professionals p ON p.clinic_id=a.clinic_id AND p.id=a.professional_id
 WHERE a.clinic_id=$1 AND a.client_id=$2 AND a.start_at >= $3
 AND a.status IN ('scheduled','confirmed','waiting','in_progress')
 ORDER BY a.start_at,a.id LIMIT 1`, clinicID, clientID, at).Scan(&ap.ID, &ap.StartAt, &ap.ServiceName, &ap.ProfessionalName)
	if errors.Is(err, sql.ErrNoRows) {
		return Appointment{}, nil
	}
	if err != nil {
		return Appointment{}, fault.New(fault.CodeDatabaseQueryFailed, "appointments.next_by_client", 503, err)
	}
	return ap, nil
}
