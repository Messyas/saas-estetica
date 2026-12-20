package care

import (
	"crypto/rand"
	"database/sql"
	"errors"
)

type Score struct {
	When  string
	Value int
}

type Progress struct {
	Ratings                         []Score
	Planned, Completed, Remaining   int
	Frequency, NextVisit, NextLabel string
	Linked                          bool
}

func (q scope) validateVisit(id int64) error {
	if id <= 0 {
		return invalid()
	}
	var allowed bool
	err := q.QueryRowContext(q.ctx, `SELECT status IN ('waiting','in_progress','completed')
 FROM appointments WHERE clinic_id=$1 AND client_id=$2 AND id=$3 FOR SHARE`, q.Clinic, q.Client, id).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return conflict()
	}
	return nil
}

func (q scope) encounter(visit int64) (string, error) {
	if visit != 0 {
		if err := q.validateVisit(visit); err != nil {
			return "", err
		}
	}
	var id string
	err := q.QueryRowContext(q.ctx, `INSERT INTO care_encounters(id,clinic_id,client_id,opened_by,appointment_id)
 VALUES($1,$2,$3,$4,nullif($5::bigint,0))
 ON CONFLICT(clinic_id,appointment_id) DO UPDATE SET appointment_id=excluded.appointment_id
 WHERE care_encounters.client_id=excluded.client_id RETURNING id`, rand.Text(), q.Clinic, q.Client, q.Account, visit).Scan(&id)
	return id, err
}

func (q scope) attach(id, encounter string) error {
	_, err := q.ExecContext(q.ctx, `INSERT INTO care_case_visits(clinic_id,client_id,case_id,encounter_id,linked_by)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, q.Clinic, q.Client, id, encounter, q.Account)
	return err
}

// Resume only an accessible case, even when the visit is older than the first page.
func (q scope) resume(visit int64) (string, error) {
	var id string
	err := q.QueryRowContext(q.ctx, `SELECT v.case_id FROM care_encounters e
 JOIN care_case_visits v ON v.clinic_id=e.clinic_id AND v.client_id=e.client_id AND v.encounter_id=e.id
 JOIN care_cases c ON c.id=v.case_id
 WHERE e.clinic_id=$1 AND e.client_id=$2 AND e.appointment_id=$3 AND
 (c.owner_id=$4 OR EXISTS(SELECT 1 FROM care_assignments a WHERE a.case_id=c.id AND a.account_id=$4))
 ORDER BY v.linked_at DESC,v.case_id DESC LIMIT 1`, q.Clinic, q.Client, visit, q.Account).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (q scope) progress(p *Page) error {
	err := q.QueryRowContext(q.ctx, `SELECT coalesce(c.planned_sessions,0),c.frequency,
 coalesce(to_char(c.next_visit,'YYYY-MM-DD'),''),coalesce(to_char(c.next_visit,'DD/MM/YYYY'),''),
 count(*) FILTER(WHERE a.status='completed'),coalesce(bool_or(a.id=$4),false)
 FROM care_cases c LEFT JOIN care_case_visits v ON v.clinic_id=c.clinic_id AND v.client_id=c.client_id AND v.case_id=c.id
 LEFT JOIN care_encounters e ON e.id=v.encounter_id
 LEFT JOIN appointments a ON a.clinic_id=c.clinic_id AND a.client_id=c.client_id AND a.id=e.appointment_id
 WHERE c.clinic_id=$1 AND c.client_id=$2 AND c.id=$3 GROUP BY c.id`, q.Clinic, q.Client, p.ID, p.Appointment).Scan(&p.Planned, &p.Frequency, &p.NextVisit, &p.NextLabel, &p.Completed, &p.Linked)
	if err != nil {
		return err
	}
	p.Remaining = max(0, p.Planned-p.Completed)
	if p.Section != "intake" {
		return nil
	}
	rows, err := q.QueryContext(q.ctx, `SELECT to_char(created_at AT TIME ZONE $4,'DD/MM/YYYY HH24:MI'),satisfaction
 FROM care_entries WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND kind='note' AND satisfaction IS NOT NULL
 ORDER BY id DESC LIMIT 5`, q.Clinic, q.Client, p.ID, q.Zone)
	if err != nil {
		return err
	}
	p.Ratings, err = rowsOf(rows, func(r *Score) error { return rows.Scan(&r.When, &r.Value) })
	return err
}
