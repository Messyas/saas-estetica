package care

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"estetica/internal/platform/fault"
)

type Draft struct {
	Revision int64
	Updated  string
	Concerns []Intake
}

const draftScope = `clinic_id=$1 AND client_id=$2 AND author_id=$3 AND appointment_id IS NOT DISTINCT FROM nullif($4::bigint,0)`

func (q scope) loadDraft(p *Page) error {
	var data []byte
	err := q.QueryRowContext(q.ctx, `SELECT revision,concerns,to_char(updated_at AT TIME ZONE $5,'DD/MM/YYYY HH24:MI') FROM care_drafts WHERE `+draftScope, q.Clinic, q.Client, q.Account, p.Appointment, q.Zone).Scan(&p.Draft.Revision, &data, &p.Draft.Updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, &p.Draft.Concerns)
}

func validText(value string, limit int) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, 0) && utf8.RuneCountInString(value) <= limit
}
func validIntake(i Intake, final bool) bool {
	if !validText(i.Title, 80) || !validText(i.Category, 80) || !validText(i.Onset, 120) || !validText(i.Report, 2000) || !validText(i.History, 2000) || !rating(i.Pain, 0, 10) || len(i.Prior) > 12 {
		return false
	}
	switch i.OnsetKind {
	case "exact":
		if !optionalDate(i.Onset) || final && i.Onset == "" {
			return false
		}
	case "approximate":
		if final && strings.TrimSpace(i.Onset) == "" {
			return false
		}
	case "unknown":
		if i.Onset != "" {
			return false
		}
	case "":
	default:
		return false
	}
	switch i.PriorStatus {
	case "yes":
	case "", "no", "unknown", "declined":
		if len(i.Prior) > 0 {
			return false
		}
	default:
		return false
	}
	for _, t := range i.Prior {
		if !validText(t.Treatment, 100) || !validText(t.Period, 100) || !validText(t.Result, 300) || final && strings.TrimSpace(t.Treatment) == "" {
			return false
		}
	}
	return !final || strings.TrimSpace(i.Title) != "" && strings.TrimSpace(i.Category) != ""
}

func staleDraft() error { return fault.New("CARE_DRAFT_CONFLICT", "care.draft", 409, nil) }

// scoped holds the client lock, including while checking for an absent draft.
func (q scope) intake(c Command) error {
	if c.Appointment < 0 || c.DraftVersion < 0 {
		return invalid()
	}
	if c.Appointment > 0 && c.Action == "draft" {
		if err := q.validateVisit(c.Appointment); err != nil {
			return err
		}
	}
	args := []any{q.Clinic, q.Client, q.Account, c.Appointment}
	var current int64
	err := q.QueryRowContext(q.ctx, "SELECT revision FROM care_drafts WHERE "+draftScope+" FOR UPDATE", args...).Scan(&current)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if current != c.DraftVersion {
		return staleDraft()
	}
	if c.Action != "discard" {
		if len(c.Concerns) == 0 || len(c.Concerns) > 12 {
			return invalid()
		}
		for _, i := range c.Concerns {
			if !validIntake(i, c.Action == "open") {
				return invalid()
			}
		}
	}
	if c.Action == "draft" {
		data, err := json.Marshal(c.Concerns)
		if err != nil {
			return err
		}
		if current == 0 {
			_, err = q.ExecContext(q.ctx, `INSERT INTO care_drafts(clinic_id,client_id,author_id,appointment_id,concerns) VALUES($1,$2,$3,nullif($4::bigint,0),$5)`, append(args, string(data))...)
			return err
		}
		res, err := q.ExecContext(q.ctx, `UPDATE care_drafts SET concerns=$6,revision=nextval('care_draft_revision'),updated_at=clock_timestamp() WHERE `+draftScope+" AND revision=$5", append(args, current, string(data))...)
		return changedDraft(res, err)
	}
	if c.Action == "open" {
		if err := q.open(c); err != nil {
			return err
		}
		if current == 0 {
			return nil
		}
	} else if current == 0 {
		return invalid()
	}
	res, err := q.ExecContext(q.ctx, "DELETE FROM care_drafts WHERE "+draftScope+" AND revision=$5", append(args, current)...)
	return changedDraft(res, err)
}

func changedDraft(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return staleDraft()
	}
	return nil
}
