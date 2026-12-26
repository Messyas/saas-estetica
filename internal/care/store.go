// Package care owns the local, synthetic-only case workspace.
package care

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"estetica/internal/platform/fault"
)

type Store struct {
	DB      *sql.DB
	Members string
}
type Actor struct {
	Clinic, Account, Client int64
	Session                 []byte
}
type Access struct {
	Name, Zone string
	Active     bool
}
type scope struct {
	*sql.Tx
	Actor
	Access
	ctx context.Context
}

func (s Store) Enabled(clinic, account int64) bool {
	return clinic > 0 && account > 0 && strings.Contains(","+s.Members+",", fmt.Sprintf(",%d:%d,", clinic, account))
}
func missing() error  { return fault.New(fault.CodeResourceNotFound, "care.scope", 404, nil) }
func invalid() error  { return fault.New("CARE_INVALID_INPUT", "care.validate", 422, nil) }
func denied() error   { return fault.New("CARE_ACTION_DENIED", "care.authorize", 403, nil) }
func conflict() error { return fault.New("CARE_VERSION_CONFLICT", "care.update", 409, nil) }
func transaction(ctx context.Context, db *sql.DB, run func(*sql.Tx) error) (result error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if e := tx.Rollback(); e != nil && !errors.Is(e, sql.ErrTxDone) {
			result = errors.Join(result, e)
		}
	}()
	if err = run(tx); errors.Is(err, sql.ErrNoRows) {
		return missing()
	} else if err != nil {
		return err
	}
	return tx.Commit()
}

// Serialize writes for this client, never for the entire practice.
func (s Store) scoped(ctx context.Context, a Actor, write bool, run func(scope) error) error {
	if a.Clinic <= 0 || a.Account <= 0 || a.Client <= 0 {
		return missing()
	}
	return transaction(ctx, s.DB, func(tx *sql.Tx) error {
		q := scope{Tx: tx, Actor: a, ctx: ctx}
		lock := " FOR SHARE OF c"
		if write {
			lock = " FOR UPDATE OF c"
		}
		var hasClinical bool
		err := tx.QueryRowContext(ctx, `SELECT c.name,k.timezone,c.active,coalesce(m.role_clinical,false) FROM clients c
  JOIN clinics k ON k.id=c.clinic_id AND k.active
  JOIN memberships m ON m.clinic_id=k.id AND m.active AND m.account_id=$2
  JOIN sessions s ON s.account=m.account_id AND s.clinic_id=k.id AND s.token=$4 AND NOT s.pending AND s.expires>now()
  WHERE c.clinic_id=$1 AND c.id=$3`+lock+" FOR SHARE OF m,s", a.Clinic, a.Account, a.Client, a.Session).Scan(&q.Name, &q.Zone, &q.Active, &hasClinical)
		if err != nil {
			return err
		}
		if !hasClinical && !s.Enabled(a.Clinic, a.Account) {
			return missing()
		}
		return run(q)
	})
}
func (q scope) audit(action, id string, target int64) error {
	_, err := q.ExecContext(q.ctx, `INSERT INTO care_audit(clinic_id,client_id,actor_id,case_id,action,target_id)
 VALUES($1,$2,$3,nullif($4,''),$5,nullif($6::bigint,0))`, q.Clinic, q.Client, q.Account, id, action, target)
	return err
}

const accessSQL = `SELECT CASE WHEN c.owner_id=$3 THEN 'owner' ELSE a.access END FROM care_cases c
 LEFT JOIN care_assignments a ON a.clinic_id=c.clinic_id AND a.client_id=c.client_id AND a.case_id=c.id AND a.account_id=$3
 WHERE c.clinic_id=$1 AND c.client_id=$2 AND c.id=$4 AND (c.owner_id=$3 OR a.access IS NOT NULL)`

type PriorTreatment struct{ Treatment, Period, Result string }
type Intake struct {
	OnsetKind                                                  string `json:",omitempty"`
	Title, Category, Onset, History, Report, Pain, PriorStatus string
	Prior                                                      []PriorTreatment
}
type Note struct {
	Comment, Observation, Procedure, Materials, Outcome, Followup, Pain, Satisfaction, Feedback string
	Technique, Equipment, Product, Batch, Expiry, Incident, Reason                              string `json:",omitempty"`
	Sessions, Frequency, NextVisit                                                              string `json:",omitempty"`
	Visit                                                                                       int64  `json:",omitempty"`
}
type Command struct {
	DraftVersion                            int64       `json:",omitempty"`
	Submission                              *Submission `json:",omitempty"`
	Sessions, Frequency, NextVisit          string      `json:",omitempty"`
	Action, Key, Case, Role, Plan, Document string
	Target, Appointment, Version, Parent    int64
	Concerns                                []Intake
	Note                                    Note
	FileHashes                              [][]byte
	Phase, Caption                          string
}

func digest(data []byte) []byte { d := sha256.Sum256(data); return d[:] }
func (q scope) claim(c Command) (bool, error) {
	if len(c.Key) < 24 || len(c.Key) > 80 {
		return false, invalid()
	}
	body, err := json.Marshal(struct {
		Client int64
		Input  Command
	}{q.Client, c})
	if err != nil {
		return false, err
	}
	hash := digest(body)
	res, err := q.ExecContext(q.ctx, `INSERT INTO care_requests(clinic_id,actor_id,request_key,digest)
 VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, q.Clinic, q.Account, c.Key, hash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n > 0 {
		return false, err
	}
	var match bool
	if err = q.QueryRowContext(q.ctx, "SELECT digest=$4 FROM care_requests WHERE clinic_id=$1 AND actor_id=$2 AND request_key=$3", q.Clinic, q.Account, c.Key, hash).Scan(&match); err != nil {
		return false, err
	}
	if !match {
		return false, fault.New("IDEMPOTENCY_CONFLICT", "care.replay", 409, nil)
	}
	return true, nil
}
func (s Store) Apply(ctx context.Context, a Actor, c Command) (string, error) {
	var secret string
	err := s.scoped(ctx, a, true, func(q scope) error {
		if !q.Active && !(c.Action == "share" && c.Role == "revoke") {
			return denied()
		}
		if c.Action != "open" && c.Action != "draft" && c.Action != "discard" {
			var role string
			if err := q.QueryRowContext(ctx, accessSQL, q.Clinic, q.Client, q.Account, c.Case).Scan(&role); err != nil {
				return err
			}
			if role == "viewer" || (role != "owner" && c.Action != "entry" && c.Action != "answer") {
				return denied()
			}
		} else if c.Case != "" {
			return invalid()
		}
		if c.Action != "share" && c.Action != "handoff" {
			replay, err := q.claim(c)
			if err != nil || replay {
				return err
			}
		}
		var err error
		switch c.Action {
		case "open", "draft", "discard":
			err = q.intake(c)
		case "answer":
			err = q.answer(c)
		case "link":
			if c.Appointment <= 0 {
				return invalid()
			}
			enc, e := q.encounter(c.Appointment)
			if e != nil {
				return e
			}
			err = q.attach(c.Case, enc)
			c.Target = c.Appointment
		case "entry", "plan":
			err = q.record(c)
		case "share":
			if c.Target == a.Account || c.Target <= 0 {
				return invalid()
			}
			if c.Role == "revoke" {
				_, err = q.ExecContext(ctx, "DELETE FROM care_assignments WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND account_id=$4", a.Clinic, a.Client, c.Case, c.Target)
			} else {
				if c.Role != "viewer" && c.Role != "editor" {
					return invalid()
				}
				var targetClinical bool
				if err := q.QueryRowContext(ctx, `SELECT coalesce(role_clinical,false) FROM memberships WHERE clinic_id=$1 AND account_id=$2 AND active`, a.Clinic, c.Target).Scan(&targetClinical); err != nil {
					if errors.Is(err, sql.ErrNoRows) {
						return invalid()
					}
					return err
				}
				if !targetClinical && !s.Enabled(a.Clinic, c.Target) {
					return invalid()
				}
				var id int64
				err = q.QueryRowContext(ctx, `INSERT INTO care_assignments(clinic_id,client_id,case_id,account_id,access)
     SELECT $1::bigint,$2,$3,account_id,$5 FROM memberships WHERE clinic_id=$1 AND account_id=$4 AND active
     ON CONFLICT(clinic_id,client_id,case_id,account_id) DO UPDATE SET access=excluded.access RETURNING account_id`, a.Clinic, a.Client, c.Case, c.Target, c.Role).Scan(&id)
			}

		case "handoff":
			secret, err = q.handoff(c)
		default:
			return invalid()
		}
		if err != nil {
			return err
		}
		action := c.Action
		if action == "share" {
			action += "." + c.Role
		}
		return q.audit(action, c.Case, c.Target)
	})
	return secret, err
}
func (q scope) open(c Command) error {
	actual, err := q.encounter(c.Appointment)
	if err != nil {
		return err
	}
	for _, i := range c.Concerns {
		if i.PriorStatus == "" {
			i.PriorStatus = "unknown"
		}
		caseID := rand.Text()
		_, err = q.ExecContext(q.ctx, `INSERT INTO care_cases(id,clinic_id,client_id,encounter_id,owner_id,title,category,onset,history,report,pain,prior_status,onset_kind)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,'')::smallint,$12,$13)`, caseID, q.Clinic, q.Client, actual, q.Account, i.Title, i.Category, i.Onset, i.History, i.Report, i.Pain, i.PriorStatus, i.OnsetKind)
		if err != nil {
			return err
		}
		if c.Appointment > 0 {
			if err := q.attach(caseID, actual); err != nil {
				return err
			}
		}
		for pos, t := range i.Prior {
			if _, err = q.ExecContext(q.ctx, `INSERT INTO care_prior_treatments(clinic_id,client_id,case_id,position,treatment,period,result) VALUES($1,$2,$3,$4,$5,$6,$7)`, q.Clinic, q.Client, caseID, pos+1, t.Treatment, t.Period, t.Result); err != nil {
				return err
			}
		}
	}
	return nil
}
