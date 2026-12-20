package care

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"estetica/internal/platform/fault"
)

type Choice struct{ Value, Label string }
type Question struct {
	Key, Label, When                     string
	Options                              []Choice
	Trigger, Selection, Detail, Selected string `json:"-"`
}
type Survey struct {
	ID, Model, Revision, Service, Visit int64
	Name, Author, When                  string
	Questions                           []Question
	Saved, Retry                        bool
	encounter                           string
}
type Submission struct {
	Service, Model int64
	Fields         map[string]string
}

func (s *Survey) decode(raw []byte) error {
	var definition struct{ Questions []Question }
	if err := json.Unmarshal(raw, &definition); err != nil {
		return err
	}
	if len(definition.Questions) == 0 || len(definition.Questions) > 12 {
		return errors.New("invalid questionnaire length")
	}
	seen := map[string]bool{}
	for i := range definition.Questions {
		q := &definition.Questions[i]
		if q.Key == "" || seen[q.Key] || q.Label == "" || q.When == "" {
			return errors.New("invalid questionnaire field")
		}
		seen[q.Key] = true
		values := map[string]bool{}
		for _, o := range q.Options {
			if o.Value == "" || values[o.Value] || o.Label == "" {
				return errors.New("invalid questionnaire option")
			}
			values[o.Value] = true
			if o.Value == q.When {
				q.Trigger = o.Label
			}
		}
		if q.Trigger == "" {
			return errors.New("invalid questionnaire condition")
		}
	}
	s.Questions = definition.Questions
	return nil
}

// Bind against the pinned definition, never against browser-supplied labels.
func (s *Survey) bind(fields map[string]string) error {
	count := 0
	for i := range s.Questions {
		q := &s.Questions[i]
		v := fields["answer_"+q.Key]
		count++
		for _, o := range q.Options {
			if o.Value == v {
				q.Selection = o.Label
			}
		}
		if q.Selection == "" {
			return invalid()
		}
		detail, ok := fields["detail_"+q.Key]
		if ok {
			count++
		}
		q.Detail = strings.TrimSpace(detail)
		if (v == q.When) != (q.Detail != "") || !utf8.ValidString(detail) || utf8.RuneCountInString(detail) > 500 || strings.ContainsRune(detail, 0) {
			return invalid()
		}
	}
	if count != len(fields) {
		return invalid()
	}
	return nil
}

func (q scope) currentSurvey(id string, visit int64) (Survey, error) {
	var s Survey
	var raw []byte
	err := q.QueryRowContext(q.ctx, `SELECT v.encounter_id,a.service_id,i.name,m.id,m.revision,m.definition,
 EXISTS(SELECT 1 FROM care_answers r WHERE r.clinic_id=v.clinic_id AND r.client_id=v.client_id AND r.case_id=v.case_id AND r.encounter_id=v.encounter_id)
 FROM care_case_visits v JOIN care_encounters e ON e.id=v.encounter_id
 JOIN appointments a ON a.clinic_id=v.clinic_id AND a.client_id=v.client_id AND a.id=e.appointment_id
 JOIN catalog_items i ON i.clinic_id=a.clinic_id AND i.id=a.service_id AND i.kind='service'
 CROSS JOIN LATERAL (SELECT id,revision,definition FROM care_questionnaires
 WHERE (clinic_id=i.clinic_id AND service_id=i.id) OR clinic_id IS NULL
 ORDER BY clinic_id NULLS LAST,revision DESC LIMIT 1) m
 WHERE v.clinic_id=$1 AND v.client_id=$2 AND v.case_id=$3 AND e.appointment_id=$4
 FOR SHARE OF i`, q.Clinic, q.Client, id, visit).Scan(&s.encounter, &s.Service, &s.Name, &s.Model, &s.Revision, &raw, &s.Saved)
	if err != nil {
		return s, err
	}
	err = s.decode(raw)
	return s, err
}

func (q scope) answer(c Command) error {
	if c.Submission == nil || c.Submission.Model <= 0 || c.Submission.Service <= 0 {
		return invalid()
	}
	if err := q.validateVisit(c.Appointment); err != nil {
		return err
	}
	s, err := q.currentSurvey(c.Case, c.Appointment)
	if err != nil {
		return err
	}
	if s.Saved {
		return fault.New("CARE_ALREADY_ANSWERED", "care.answer", 409, nil)
	}
	if s.Model != c.Submission.Model || s.Service != c.Submission.Service {
		return conflict()
	}
	if err := s.bind(c.Submission.Fields); err != nil {
		return err
	}
	raw, err := json.Marshal(c.Submission.Fields)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(q.ctx, `INSERT INTO care_answers(clinic_id,client_id,case_id,encounter_id,service_id,service_name,model_id,author_id,answers)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, q.Clinic, q.Client, c.Case, s.encounter, s.Service, s.Name, s.Model, q.Account, string(raw))
	return err
}

func (q scope) surveys(p *Page, before int64) error {
	if p.Appointment > 0 && p.Linked && !p.ReadOnly && before == 0 {
		s, err := q.currentSurvey(p.ID, p.Appointment)
		if err != nil {
			return err
		}
		p.Survey = &s
	}
	rows, err := q.QueryContext(q.ctx, `SELECT r.id,e.appointment_id,r.service_name,u.email,to_char(r.created_at AT TIME ZONE $4,'DD/MM/YYYY HH24:MI'),m.revision,m.definition,r.answers
 FROM care_answers r JOIN care_questionnaires m ON m.id=r.model_id
 JOIN care_encounters e ON e.id=r.encounter_id JOIN accounts u ON u.id=r.author_id
 WHERE r.clinic_id=$1 AND r.client_id=$2 AND r.case_id=$3 AND ($5::bigint=0 OR r.id<$5)
 ORDER BY r.id DESC LIMIT 6`, q.Clinic, q.Client, p.ID, q.Zone, before)
	if err != nil {
		return err
	}
	p.Responses, err = rowsOf(rows, func(s *Survey) error {
		var raw, answers []byte
		if err := rows.Scan(&s.ID, &s.Visit, &s.Name, &s.Author, &s.When, &s.Revision, &raw, &answers); err != nil {
			return err
		}
		if err := s.decode(raw); err != nil {
			return err
		}
		var fields map[string]string
		if err := json.Unmarshal(answers, &fields); err != nil {
			return err
		}
		return s.bind(fields)
	})
	return err
}
