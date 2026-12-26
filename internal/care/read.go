package care

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"time"
)

type Card struct {
	ID, Title, Category, Role string
	Created                   time.Time
}
type Entry struct {
	ID, Parent         int64
	Author, When, Kind string
	Note
}
type Member struct {
	ID          int64
	Email, Role string
}
type Asset struct {
	ID, Phase, Caption, When string
	Created                  time.Time
}
type Document struct{ ID, Body, Status, Signer, When string }
type PlanReview struct{ Plan, Sessions, Frequency, NextVisit string }
type InviteBanner struct {
	ServiceName string
	URL         string
	WhatsAppURL string
}
type Page struct {
	Draft               Draft
	DraftConflict       bool
	DraftInvalid        bool
	Submitted           []Intake
	Survey              *Survey
	Responses           []Survey
	Alerts              []AlertFlag
	RemoteInvites       []RemoteInvite
	Services            []QuestionnaireSummary
	InviteBanner        *InviteBanner
	BodyMaps            []BodyMapRecord
	NeedsRevalidation   bool
	LastAssessmentLabel string
	Review              *PlanReview
	Access
	Progress
	Client, Appointment int64
	Cards               []Card
	Card
	Intake
	Plan             string
	Version          int64
	Entries          []Entry
	Members          []Member
	Assets           []Asset
	Documents        []Document
	Next, Older, Key string
	Pending, Failed  int
	PhotoNext        string
	Section          string
	ReadOnly         bool
}

func rowsOf[T any](rows *sql.Rows, scan func(*T) error) ([]T, error) {
	defer rows.Close()
	var items []T
	for rows.Next() {
		var item T
		if err := scan(&item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
func (s Store) Read(ctx context.Context, a Actor, id, section string, after time.Time, last string, before, visit int64, readOnly bool) (Page, error) {
	switch section {
	case "questions", "intake", "entries", "documents", "gallery", "team", "bodymap":
	default:
		return Page{}, invalid()
	}
	p := Page{Client: a.Client, Key: rand.Text(), Section: section, ReadOnly: readOnly}
	err := s.scoped(ctx, a, false, func(q scope) error {
		p.Access = q.Access
		if visit != 0 {
			if err := q.validateVisit(visit); err != nil {
				return err
			}
			p.Appointment = visit
			if id == "" && after.IsZero() {
				resumed, e := q.resume(visit)
				if e != nil {
					return e
				}
				id = resumed
			}
		}
		if after.IsZero() {
			after = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		rows, err := q.QueryContext(ctx, `SELECT c.id,c.title,c.category,CASE WHEN c.owner_id=$3 THEN 'owner' ELSE a.access END,c.created_at
   FROM care_cases c LEFT JOIN care_assignments a ON a.clinic_id=c.clinic_id AND a.client_id=c.client_id AND a.case_id=c.id AND a.account_id=$3
   WHERE c.clinic_id=$1 AND c.client_id=$2 AND (c.owner_id=$3 OR a.access IS NOT NULL) AND (c.created_at,c.id)<($4,$5)
   ORDER BY c.created_at DESC,c.id DESC LIMIT 26`, a.Clinic, a.Client, a.Account, after, last)
		if err != nil {
			return err
		}
		p.Cards, err = rowsOf(rows, func(c *Card) error { return rows.Scan(&c.ID, &c.Title, &c.Category, &c.Role, &c.Created) })
		if err != nil {
			return err
		}
		if id == "" && len(p.Cards) > 0 {
			id = p.Cards[0].ID
		}
		if id != "" {
			if err = q.QueryRowContext(ctx, accessSQL, a.Clinic, a.Client, a.Account, id).Scan(&p.Role); err != nil {
				return err
			}
			p.ID = id
			if section == "questions" || section == "intake" || section == "entries" {
				if err = q.progress(&p); err != nil {
					return err
				}
			}
			if section == "intake" || section == "entries" {
				caseAlerts, err := q.loadCaseAlerts(p.ID)
				if err != nil {
					return err
				}
				invAlerts, err := q.loadRemoteInviteAlerts()
				if err != nil {
					return err
				}
				seen := map[string]bool{}
				var blockers, warnings []AlertFlag
				for _, fl := range append(caseAlerts, invAlerts...) {
					if seen[fl.Key] {
						continue
					}
					seen[fl.Key] = true
					if fl.Severity == SeverityBlocker {
						blockers = append(blockers, fl)
					} else {
						warnings = append(warnings, fl)
					}
				}
				p.Alerts = append(blockers, warnings...)
				if err := q.checkRevalidation(&p); err != nil {
					return err
				}
			}
			p.ReadOnly = readOnly || p.Role == "viewer" || !p.Active
			if (section == "documents" || section == "team") && p.Role != "owner" || section == "gallery" && p.Role == "viewer" {
				return denied()
			}
			if section != "intake" {
				if err = q.QueryRowContext(ctx, `SELECT title,category,version FROM care_cases WHERE clinic_id=$1 AND client_id=$2 AND id=$3`, a.Clinic, a.Client, id).Scan(&p.Card.Title, &p.Card.Category, &p.Version); err != nil {
					return err
				}
			}
			switch section {
			case "intake":
				if err = q.QueryRowContext(ctx, `SELECT prior_status,title,category,onset,onset_kind,history,report,coalesce(pain::text,''),plan,version FROM care_cases WHERE clinic_id=$1 AND client_id=$2 AND id=$3`, a.Clinic, a.Client, id).Scan(&p.PriorStatus, &p.Card.Title, &p.Card.Category, &p.Onset, &p.OnsetKind, &p.History, &p.Report, &p.Pain, &p.Plan, &p.Version); err != nil {
					return err
				}
				if p.PriorStatus == "yes" {
					rows, err = q.QueryContext(ctx, "SELECT treatment,period,result FROM care_prior_treatments WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 ORDER BY position", a.Clinic, a.Client, id)
					if err != nil {
						return err
					}
					p.Prior, err = rowsOf(rows, func(t *PriorTreatment) error { return rows.Scan(&t.Treatment, &t.Period, &t.Result) })
					if err != nil {
						return err
					}
				}
			case "questions":
				err = q.surveys(&p, before)
			case "entries":
				err = q.entries(&p, before)
			case "documents":
				err = q.documents(&p)
			case "gallery":
				err = q.gallery(&p, time.Time{}, "")
			case "bodymap":
				p.BodyMaps, err = q.loadBodyMaps(id)
			case "team":
				rows, err = q.QueryContext(ctx, `SELECT m.account_id,u.email,coalesce(a.access,'') FROM memberships m JOIN accounts u ON u.id=m.account_id
     LEFT JOIN care_assignments a ON a.clinic_id=m.clinic_id AND a.client_id=$2 AND a.case_id=$3 AND a.account_id=m.account_id
     WHERE m.clinic_id=$1 AND m.account_id<>$4 AND m.active AND (m.role_clinical OR concat(m.clinic_id,':',m.account_id)=ANY(string_to_array($5,','))) ORDER BY u.email LIMIT 100`, a.Clinic, a.Client, id, a.Account, s.Members)
				if err != nil {
					return err
				}
				p.Members, err = rowsOf(rows, func(m *Member) error { return rows.Scan(&m.ID, &m.Email, &m.Role) })
				if err != nil {
					return err
				}
			}

			if err != nil {
				return err
			}
		} else if section != "intake" {
			return missing()
		}
		if section == "intake" && p.Active && !p.ReadOnly {
			if err := q.loadDraft(&p); err != nil {
				return err
			}
		}
		return q.audit("read", id, 0)
	})
	return p, err
}
func (q scope) checkRevalidation(p *Page) error {
	var latest sql.NullTime
	if err := q.QueryRowContext(q.ctx, `SELECT GREATEST(
 (SELECT max(created_at) FROM care_answers WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3),
 (SELECT max(submitted_at) FROM care_intake_invites WHERE clinic_id=$1 AND client_id=$2 AND status='submitted')
)`, q.Clinic, q.Client, p.ID).Scan(&latest); err != nil {
		return err
	}
	if !latest.Valid {
		return nil
	}
	if time.Since(latest.Time) > 180*24*time.Hour {
		p.NeedsRevalidation = true
		loc, err := time.LoadLocation(q.Zone)
		if err != nil {
			loc = time.UTC
		}
		p.LastAssessmentLabel = latest.Time.In(loc).Format("02/01/2006")
	}
	return nil
}

func (q scope) entries(p *Page, before int64) error {
	rows, err := q.QueryContext(q.ctx, `SELECT e.id,coalesce(e.parent_id,0),u.email,to_char(e.created_at AT TIME ZONE $4,'DD/MM/YYYY HH24:MI'),e.kind,e.content FROM care_entries e JOIN accounts u ON u.id=e.author_id WHERE e.clinic_id=$1 AND e.client_id=$2 AND e.case_id=$3 AND ($5::bigint=0 OR e.id<$5) ORDER BY e.id DESC LIMIT 26`, q.Clinic, q.Client, p.ID, q.Zone, before)
	if err != nil {
		return err
	}
	p.Entries, err = rowsOf(rows, func(e *Entry) error {
		var raw []byte
		if err := rows.Scan(&e.ID, &e.Parent, &e.Author, &e.When, &e.Kind, &raw); err != nil {
			return err
		}
		return json.Unmarshal(raw, &e.Note)
	})
	return err
}

func (q scope) documents(p *Page) error {
	rows, err := q.QueryContext(q.ctx, `SELECT id,body,coalesce(decision,CASE WHEN expires<=now() THEN 'expired' ELSE 'pending' END),coalesce(signer,''),to_char(coalesce(decided_at,created_at) AT TIME ZONE $4,'DD/MM/YYYY HH24:MI') FROM care_documents WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 ORDER BY created_at DESC LIMIT 10`, q.Clinic, q.Client, p.ID, q.Zone)
	if err != nil {
		return err
	}
	p.Documents, err = rowsOf(rows, func(i *Document) error { return rows.Scan(&i.ID, &i.Body, &i.Status, &i.Signer, &i.When) })
	return err
}

func (q scope) gallery(p *Page, stamp time.Time, last string) error {
	if stamp.IsZero() {
		stamp = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	if err := q.QueryRowContext(q.ctx, `SELECT count(*) FILTER(WHERE state IN ('queued','processing')), count(*) FILTER(WHERE state='failed') FROM care_media_jobs WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND state<>'staged'`, q.Clinic, q.Client, p.ID).Scan(&p.Pending, &p.Failed); err != nil {
		return err
	}
	rows, err := q.QueryContext(q.ctx, `SELECT id,phase,caption,created_at,to_char(created_at AT TIME ZONE $4,'DD/MM/YYYY') FROM care_assets WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND (created_at,id)<($5,$6) ORDER BY created_at DESC,id DESC LIMIT 13`, q.Clinic, q.Client, p.ID, q.Zone, stamp, last)
	if err != nil {
		return err
	}
	p.Assets, err = rowsOf(rows, func(i *Asset) error { return rows.Scan(&i.ID, &i.Phase, &i.Caption, &i.Created, &i.When) })

	return err
}

func (s Store) Gallery(ctx context.Context, a Actor, id string, stamp time.Time, last string) (Page, error) {
	p := Page{Client: a.Client}
	p.ID = id
	err := s.scoped(ctx, a, false, func(q scope) error {
		if err := q.QueryRowContext(ctx, accessSQL, a.Clinic, a.Client, a.Account, id).Scan(&p.Role); err != nil {
			return err
		}
		if p.Role == "viewer" {
			return denied()
		}
		if err := q.gallery(&p, stamp, last); err != nil {
			return err
		}
		return q.audit("gallery", id, 0)
	})
	return p, err
}
