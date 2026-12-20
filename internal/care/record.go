package care

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

func rating(raw string, low, high int) bool {
	if raw == "" {
		return true
	}
	n, e := strconv.Atoi(raw)
	return e == nil && n >= low && n <= high && strconv.Itoa(n) == raw
}
func optionalDate(value string) bool {
	if value == "" {
		return true
	}
	d, err := time.Parse(time.DateOnly, value)
	return err == nil && d.Year() > 0
}

func (q scope) record(c Command) error {
	kind := "note"
	if c.Action == "plan" {
		if !rating(c.Sessions, 1, 999) || len(c.Frequency) > 400 || !optionalDate(c.NextVisit) {
			return invalid()
		}
		if strings.TrimSpace(c.Plan) == "" || len(c.Plan) > 8000 || c.Parent != 0 {
			return invalid()
		}
		res, err := q.ExecContext(q.ctx, "UPDATE care_cases SET plan=$1,planned_sessions=nullif($6,'')::smallint,frequency=$7,next_visit=nullif($8,'')::date,version=version+1 WHERE clinic_id=$2 AND client_id=$3 AND id=$4 AND version=$5", c.Plan, q.Clinic, q.Client, c.Case, c.Version, c.Sessions, c.Frequency, c.NextVisit)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return conflict()
		}
		if _, err = q.ExecContext(q.ctx, `UPDATE care_documents SET decision='superseded',decided_at=now(),secret_hash=NULL WHERE case_id=$1 AND decision IS NULL`, c.Case); err != nil {
			return err
		}
		kind = "plan"
		c.Note = Note{Comment: c.Plan, Sessions: c.Sessions, Frequency: c.Frequency, NextVisit: c.NextVisit}
	} else if c.Parent != 0 {
		if strings.TrimSpace(c.Note.Reason) == "" || len(c.Note.Reason) > 2000 {
			return invalid()
		}
		var exists bool
		if err := q.QueryRowContext(q.ctx, "SELECT EXISTS(SELECT 1 FROM care_entries WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND id=$4)", q.Clinic, q.Client, c.Case, c.Parent).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return missing()
		}
		kind = "addendum"
	}
	if kind == "note" && c.Appointment != 0 {
		if err := q.validateVisit(c.Appointment); err != nil {
			return err
		}
		var linked bool
		err := q.QueryRowContext(q.ctx, `SELECT EXISTS(SELECT 1 FROM care_case_visits v JOIN care_encounters e ON e.id=v.encounter_id
 WHERE v.clinic_id=$1 AND v.client_id=$2 AND v.case_id=$3 AND e.appointment_id=$4)`, q.Clinic, q.Client, c.Case, c.Appointment).Scan(&linked)
		if err != nil {
			return err
		}
		if !linked {
			return conflict()
		}
		c.Note.Visit = c.Appointment
	}
	n := c.Note
	if (kind != "addendum" && n.Reason != "") || !optionalDate(n.Expiry) {
		return invalid()
	}
	for _, field := range []string{n.Technique, n.Equipment, n.Product, n.Batch, n.Incident, n.Comment, n.Observation, n.Procedure, n.Materials, n.Outcome, n.Followup, n.Feedback} {
		if len(field) > 8000 {
			return invalid()
		}
	}
	if !rating(n.Pain, 0, 10) || !rating(n.Satisfaction, 1, 5) || strings.TrimSpace(n.Comment) == "" {
		return invalid()
	}
	raw, err := json.Marshal(n)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(q.ctx, `INSERT INTO care_entries(clinic_id,client_id,case_id,author_id,kind,content,pain,satisfaction,parent_id)
 VALUES($1,$2,$3,$4,$5,$6,nullif($7,'')::smallint,nullif($8,'')::smallint,nullif($9::bigint,0))`, q.Clinic, q.Client, c.Case, q.Account, kind, string(raw), n.Pain, n.Satisfaction, c.Parent)
	return err
}
