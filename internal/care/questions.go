package care

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"estetica/internal/platform/fault"
)

const (
	SeverityWarning = "warning"
	SeverityBlocker = "blocker"
)

type Choice struct{ Value, Label string }
type Question struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	When        string   `json:"when"`
	Options     []Choice `json:"options"`
	Severity    string   `json:"severity,omitempty"`
	AlertValues []string `json:"alert_values,omitempty"`

	Trigger   string `json:"-"`
	Selection string `json:"-"`
	Detail    string `json:"-"`
	Selected  string `json:"-"`
}

// AlertFlag highlights a reported contraindication or clinical warning inside the care workspace.
type AlertFlag struct {
	Key         string
	Label       string
	Detail      string
	Severity    string // "blocker" or "warning"
	ServiceName string
	When        string
}

// QuestionnaireSummary lists a clinic service and its currently active questionnaire revision.
type QuestionnaireSummary struct {
	ModelID       int64
	ServiceID     int64
	ServiceName   string
	Revision      int
	QuestionCount int
	RedFlagCount  int
	Custom        bool
	Questions     []Question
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
		if q.Severity != "" && q.Severity != SeverityWarning && q.Severity != SeverityBlocker {
			return errors.New("invalid questionnaire severity")
		}
		for _, av := range q.AlertValues {
			if !values[av] {
				return errors.New("invalid questionnaire alert value")
			}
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
				q.Selected = v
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

func extractAlerts(s Survey) []AlertFlag {
	var flags []AlertFlag
	for _, q := range s.Questions {
		if q.Selected == "" {
			continue
		}
		sev := q.Severity
		matched := false
		if len(q.AlertValues) > 0 {
			matched = slices.Contains(q.AlertValues, q.Selected)
		} else if sev == "" {
			// Default red-flag mapping for legacy revision 1 questionnaires.
			if q.Key == "restrictions" && q.Selected == "yes" {
				sev = SeverityBlocker
				matched = true
			} else if q.Key == "allergies" && q.Selected == "yes" {
				sev = SeverityWarning
				matched = true
			}
		}
		if matched && sev != "" {
			flags = append(flags, AlertFlag{
				Key:         q.Key,
				Label:       q.Label,
				Detail:      q.Detail,
				Severity:    sev,
				ServiceName: s.Name,
				When:        s.When,
			})
		}
	}
	return flags
}

func (q scope) loadCaseAlerts(caseID string) ([]AlertFlag, error) {
	rows, err := q.QueryContext(q.ctx, `SELECT r.service_name,to_char(r.created_at AT TIME ZONE $4,'DD/MM/YYYY'),m.definition,r.answers
 FROM care_answers r JOIN care_questionnaires m ON m.id=r.model_id
 WHERE r.clinic_id=$1 AND r.client_id=$2 AND r.case_id=$3
 ORDER BY r.id DESC LIMIT 5`, q.Clinic, q.Client, caseID, q.Zone)
	if err != nil {
		return nil, err
	}
	surveys, err := rowsOf(rows, func(s *Survey) error {
		var raw, answers []byte
		if err := rows.Scan(&s.Name, &s.When, &raw, &answers); err != nil {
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
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var blockers, warnings []AlertFlag
	for _, s := range surveys {
		for _, flag := range extractAlerts(s) {
			if seen[flag.Key] {
				continue
			}
			seen[flag.Key] = true
			if flag.Severity == SeverityBlocker {
				blockers = append(blockers, flag)
			} else {
				warnings = append(warnings, flag)
			}
		}
	}
	return append(blockers, warnings...), nil
}

func countRedFlags(qs []Question) int {
	n := 0
	for _, q := range qs {
		if q.Severity == SeverityBlocker || q.Severity == SeverityWarning {
			n++
		}
	}
	return n
}

// ListClinicQuestionnaires lists active clinic services with their active questionnaire revision.
func (s Store) ListClinicQuestionnaires(ctx context.Context, clinicID, actorID int64) ([]QuestionnaireSummary, error) {
	if err := s.requireClinicalActor(ctx, clinicID, actorID); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT i.id,i.name,m.id,m.revision,(m.clinic_id IS NOT NULL),m.definition
 FROM catalog_items i
 CROSS JOIN LATERAL (SELECT id,clinic_id,revision,definition FROM care_questionnaires
   WHERE (clinic_id=i.clinic_id AND service_id=i.id) OR clinic_id IS NULL
   ORDER BY clinic_id NULLS LAST,revision DESC LIMIT 1) m
 WHERE i.clinic_id=$1 AND i.kind='service' AND i.active
 ORDER BY i.name ASC,i.id ASC`, clinicID)
	if err != nil {
		return nil, err
	}
	return rowsOf(rows, func(sum *QuestionnaireSummary) error {
		var raw []byte
		if err := rows.Scan(&sum.ServiceID, &sum.ServiceName, &sum.ModelID, &sum.Revision, &sum.Custom, &raw); err != nil {
			return err
		}
		var tmp Survey
		if err := tmp.decode(raw); err != nil {
			return err
		}
		sum.Questions = tmp.Questions
		sum.QuestionCount = len(tmp.Questions)
		sum.RedFlagCount = countRedFlags(tmp.Questions)
		return nil
	})
}

// GetServiceQuestionnaire loads the active questionnaire definition for a specific clinic service.
func (s Store) GetServiceQuestionnaire(ctx context.Context, clinicID, actorID, serviceID int64) (QuestionnaireSummary, error) {
	if err := s.requireClinicalActor(ctx, clinicID, actorID); err != nil {
		return QuestionnaireSummary{}, err
	}
	var sum QuestionnaireSummary
	var raw []byte
	err := s.DB.QueryRowContext(ctx, `SELECT i.id,i.name,m.id,m.revision,(m.clinic_id IS NOT NULL),m.definition
 FROM catalog_items i
 CROSS JOIN LATERAL (SELECT id,clinic_id,revision,definition FROM care_questionnaires
   WHERE (clinic_id=i.clinic_id AND service_id=i.id) OR clinic_id IS NULL
   ORDER BY clinic_id NULLS LAST,revision DESC LIMIT 1) m
 WHERE i.clinic_id=$1 AND i.id=$2 AND i.kind='service'`, clinicID, serviceID).Scan(&sum.ServiceID, &sum.ServiceName, &sum.ModelID, &sum.Revision, &sum.Custom, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return QuestionnaireSummary{}, missing()
	}
	if err != nil {
		return QuestionnaireSummary{}, err
	}
	var tmp Survey
	if err := tmp.decode(raw); err != nil {
		return QuestionnaireSummary{}, err
	}
	sum.Questions = tmp.Questions
	sum.QuestionCount = len(tmp.Questions)
	sum.RedFlagCount = countRedFlags(tmp.Questions)
	return sum, nil
}

// PublishQuestionnaire appends a new immutable revision for a clinic service.
func (s Store) PublishQuestionnaire(ctx context.Context, clinicID, actorID, serviceID int64, questions []Question) (int64, int, error) {
	if serviceID <= 0 || len(questions) == 0 || len(questions) > 12 {
		return 0, 0, invalid()
	}
	// Sanitize and validate against the exact runtime schema.
	payload := struct {
		Questions []Question `json:"questions"`
	}{Questions: questions}
	raw, err := json.Marshal(payload)
	if err != nil {
		return 0, 0, invalid()
	}
	var check Survey
	if err := check.decode(raw); err != nil {
		return 0, 0, invalid()
	}
	var modelID int64
	var rev int
	err = transaction(ctx, s.DB, func(tx *sql.Tx) error {
		var hasClinical bool
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(m.role_clinical,false) FROM memberships m
  JOIN clinics k ON k.id=m.clinic_id AND k.active
  WHERE m.clinic_id=$1 AND m.account_id=$2 AND m.active FOR SHARE OF m`, clinicID, actorID).Scan(&hasClinical); err != nil {
			return err
		}
		if !hasClinical && !s.Enabled(clinicID, actorID) {
			return denied()
		}
		var ok int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM catalog_items WHERE clinic_id=$1 AND id=$2 AND kind='service' FOR SHARE`, clinicID, serviceID).Scan(&ok); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(revision),0)+1 FROM care_questionnaires WHERE clinic_id=$1 AND service_id=$2`, clinicID, serviceID).Scan(&rev); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `INSERT INTO care_questionnaires(clinic_id,service_id,revision,definition) VALUES($1,$2,$3,$4) RETURNING id`, clinicID, serviceID, rev, string(raw)).Scan(&modelID)
	})
	return modelID, rev, err
}

func (s Store) requireClinicalActor(ctx context.Context, clinicID, actorID int64) error {
	if clinicID <= 0 || actorID <= 0 {
		return missing()
	}
	var hasClinical bool
	err := s.DB.QueryRowContext(ctx, `SELECT coalesce(m.role_clinical,false) FROM memberships m
 JOIN clinics k ON k.id=m.clinic_id AND k.active
 WHERE m.clinic_id=$1 AND m.account_id=$2 AND m.active`, clinicID, actorID).Scan(&hasClinical)
	if errors.Is(err, sql.ErrNoRows) {
		return missing()
	}
	if err != nil {
		return err
	}
	if !hasClinical && !s.Enabled(clinicID, actorID) {
		return denied()
	}
	return nil
}
