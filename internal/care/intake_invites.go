package care

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	InviteStatusPending   = "pending"
	InviteStatusSubmitted = "submitted"
	InviteStatusExpired   = "expired"
	InviteStatusCancelled = "cancelled"

	DefaultInviteTTL = 72 * time.Hour
)

// InviteCreated returns the one-time public token along with the persisted invite ID.
type InviteCreated struct {
	ID          string
	Token       string
	ServiceName string
	ExpiresAt   time.Time
}

// RemoteInvite is the clinic-side summary of a pre-consultation intake link.
type RemoteInvite struct {
	ID             string
	ServiceName    string
	Status         string
	SignerName     string
	CreatedLabel   string
	ExpiresLabel   string
	SubmittedLabel string
	EvidenceShort  string
	RedFlagCount   int
}

// PublicInvite exposes strictly non-PII fields for the client filling out /intake/{token}.
type PublicInvite struct {
	ID           string
	ClinicName   string
	ServiceName  string
	TermBody     string
	ExpiresLabel string
	Survey       Survey
}

// PublicInviteResult confirms submission without returning stored clinical data.
type PublicInviteResult struct {
	ClinicName    string
	ServiceName   string
	EvidenceShort string
	SubmittedAt   time.Time
}

func canonicalEvidenceDigest(inviteID string, modelID int64, termBody string, fields map[string]string, signerName string, ink []byte, submittedAt time.Time) []byte {
	answersJSON, _ := json.Marshal(fields)
	h := sha256.New()
	h.Write([]byte("care_intake_v1\n"))
	h.Write([]byte(inviteID + "\n"))
	h.Write([]byte(submittedAt.UTC().Format(time.RFC3339Nano) + "\n"))
	h.Write([]byte(strings.TrimSpace(signerName) + "\n"))
	h.Write(digest([]byte(termBody)))
	h.Write(digest(answersJSON))
	h.Write(digest(ink))
	sum := h.Sum(nil)
	return sum
}

func shortDigestHex(raw []byte) string {
	if len(raw) < 6 {
		return ""
	}
	return hex.EncodeToString(raw[:6])
}

// CreateRemoteInvite issues a single-use pre-consultation link pinned to the service's current questionnaire revision.
func (s Store) CreateRemoteInvite(ctx context.Context, clinicID, actorID, clientID, appointmentID, serviceID int64, caseID, termBody string, ttl time.Duration) (InviteCreated, error) {
	if ttl <= 0 {
		ttl = DefaultInviteTTL
	}
	termBody = strings.TrimSpace(termBody)
	if !utf8.ValidString(termBody) || utf8.RuneCountInString(termBody) > 4000 {
		return InviteCreated{}, invalid()
	}
	if err := s.requireClinicalActor(ctx, clinicID, actorID); err != nil {
		return InviteCreated{}, err
	}
	if clientID <= 0 || serviceID <= 0 {
		return InviteCreated{}, invalid()
	}

	rawTok := make([]byte, 24)
	if _, err := rand.Read(rawTok); err != nil {
		return InviteCreated{}, err
	}
	token := hex.EncodeToString(rawTok)
	idBytes := make([]byte, 12)
	if _, err := rand.Read(idBytes); err != nil {
		return InviteCreated{}, err
	}
	inviteID := "inv_" + hex.EncodeToString(idBytes)
	expiresAt := time.Now().UTC().Add(ttl)

	var out InviteCreated
	err := transaction(ctx, s.DB, func(tx *sql.Tx) error {
		var active bool
		if err := tx.QueryRowContext(ctx, `SELECT active FROM clients WHERE clinic_id=$1 AND id=$2 FOR SHARE`, clinicID, clientID).Scan(&active); err != nil {
			return err
		}
		if !active {
			return denied()
		}
		var serviceName string
		var modelID int64
		if err := tx.QueryRowContext(ctx, `SELECT i.name,m.id FROM catalog_items i
 CROSS JOIN LATERAL (SELECT id FROM care_questionnaires
   WHERE (clinic_id=i.clinic_id AND service_id=i.id) OR clinic_id IS NULL
   ORDER BY clinic_id NULLS LAST,revision DESC LIMIT 1) m
 WHERE i.clinic_id=$1 AND i.id=$2 AND i.kind='service' AND i.active FOR SHARE OF i`, clinicID, serviceID).Scan(&serviceName, &modelID); err != nil {
			return err
		}
		var appt sql.NullInt64
		if appointmentID > 0 {
			var found int64
			if err := tx.QueryRowContext(ctx, `SELECT id FROM appointments WHERE clinic_id=$1 AND client_id=$2 AND id=$3`, clinicID, clientID, appointmentID).Scan(&found); err != nil {
				return err
			}
			appt = sql.NullInt64{Int64: found, Valid: true}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO care_intake_invites(
 id,clinic_id,client_id,case_id,appointment_id,service_id,service_name,model_id,author_id,term_body,secret_hash,status,expires_at
) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'pending',$12)`,
			inviteID, clinicID, clientID, strings.TrimSpace(caseID), appt, serviceID, serviceName, modelID, actorID, termBody, digest([]byte(token)), expiresAt,
		); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO care_audit(clinic_id,client_id,actor_id,case_id,action)
 VALUES($1,$2,$3,nullif($4,''),'remote_invite.created')`, clinicID, clientID, actorID, strings.TrimSpace(caseID))
		if err != nil {
			return err
		}
		out = InviteCreated{ID: inviteID, Token: token, ServiceName: serviceName, ExpiresAt: expiresAt}
		return nil
	})
	return out, err
}

// ListClientInvites returns recent remote intake links for a client (clinical access required).
func (s Store) ListClientInvites(ctx context.Context, clinicID, actorID, clientID int64) ([]RemoteInvite, error) {
	if err := s.requireClinicalActor(ctx, clinicID, actorID); err != nil {
		return nil, err
	}
	var tz string
	if err := s.DB.QueryRowContext(ctx, `SELECT timezone FROM clinics WHERE id=$1 AND active`, clinicID).Scan(&tz); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, missing()
		}
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT r.id,r.service_name,
 CASE WHEN r.status='pending' AND r.expires_at<=now() THEN 'expired' ELSE r.status END,
 r.signer_name,
 to_char(r.created_at AT TIME ZONE $3,'DD/MM/YYYY HH24:MI'),
 to_char(r.expires_at AT TIME ZONE $3,'DD/MM/YYYY HH24:MI'),
 coalesce(to_char(r.submitted_at AT TIME ZONE $3,'DD/MM/YYYY HH24:MI'),''),
 r.evidence_digest,
 m.definition,
 r.answers
 FROM care_intake_invites r
 JOIN care_questionnaires m ON m.id=r.model_id
 WHERE r.clinic_id=$1 AND r.client_id=$2
 ORDER BY r.created_at DESC LIMIT 15`, clinicID, clientID, tz)
	if err != nil {
		return nil, err
	}
	return rowsOf(rows, func(inv *RemoteInvite) error {
		var ev, rawDef, rawAns []byte
		if err := rows.Scan(&inv.ID, &inv.ServiceName, &inv.Status, &inv.SignerName, &inv.CreatedLabel, &inv.ExpiresLabel, &inv.SubmittedLabel, &ev, &rawDef, &rawAns); err != nil {
			return err
		}
		inv.EvidenceShort = shortDigestHex(ev)
		if inv.Status == InviteStatusSubmitted && len(rawAns) > 0 {
			var sv Survey
			if err := sv.decode(rawDef); err == nil {
				var fields map[string]string
				if err := json.Unmarshal(rawAns, &fields); err == nil && sv.bind(fields) == nil {
					inv.RedFlagCount = len(extractAlerts(sv))
				}
			}
		}
		return nil
	})
}

// CancelRemoteInvite invalidates a pending intake link.
func (s Store) CancelRemoteInvite(ctx context.Context, clinicID, actorID, clientID int64, inviteID string) error {
	if err := s.requireClinicalActor(ctx, clinicID, actorID); err != nil {
		return err
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE care_intake_invites SET status='cancelled',secret_hash=NULL
 WHERE clinic_id=$1 AND client_id=$2 AND id=$3 AND status='pending'`, clinicID, clientID, strings.TrimSpace(inviteID))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return missing()
	}
	return nil
}

// LoadPublicInvite resolves a pending, non-expired remote intake link WITHOUT exposing client PII.
func (s Store) LoadPublicInvite(ctx context.Context, rawToken string) (PublicInvite, error) {
	rawToken = strings.TrimSpace(rawToken)
	if len(rawTokValid(rawToken)) == 0 {
		return PublicInvite{}, missing()
	}
	var out PublicInvite
	var rawDef []byte
	err := s.DB.QueryRowContext(ctx, `SELECT r.id,k.name,r.service_name,r.term_body,
 to_char(r.expires_at AT TIME ZONE k.timezone,'DD/MM/YYYY HH24:MI'),
 m.id,m.revision,m.definition
 FROM care_intake_invites r
 JOIN clinics k ON k.id=r.clinic_id AND k.active
 JOIN clients c ON c.clinic_id=r.clinic_id AND c.id=r.client_id AND c.active
 JOIN care_questionnaires m ON m.id=r.model_id
 WHERE r.secret_hash=$1 AND r.status='pending' AND r.expires_at>clock_timestamp()`, digest([]byte(rawToken))).Scan(
		&out.ID, &out.ClinicName, &out.ServiceName, &out.TermBody, &out.ExpiresLabel,
		&out.Survey.Model, &out.Survey.Revision, &rawDef,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return PublicInvite{}, missing()
	}
	if err != nil {
		return PublicInvite{}, err
	}
	if err := out.Survey.decode(rawDef); err != nil {
		return PublicInvite{}, err
	}
	out.Survey.Name = out.ServiceName
	return out, nil
}

func rawTokValid(tok string) []byte {
	if len(tok) < 32 || len(tok) > 128 {
		return nil
	}
	return digest([]byte(tok))
}

// SubmitPublicInvite validates answers against the pinned model, records signature + SHA-256 evidence,
// and consumes the single-use token atomically.
func (s Store) SubmitPublicInvite(ctx context.Context, rawToken string, fields map[string]string, signerName string, ink []byte, clientIP, clientUA string) (PublicInviteResult, error) {
	hash := rawTokValid(strings.TrimSpace(rawToken))
	if len(hash) == 0 {
		return PublicInviteResult{}, missing()
	}
	signerName = strings.TrimSpace(signerName)
	if signerName == "" || !utf8.ValidString(signerName) || utf8.RuneCountInString(signerName) > 120 {
		return PublicInviteResult{}, invalid()
	}
	if len(ink) == 0 {
		return PublicInviteResult{}, invalid()
	}
	if len(clientIP) > 64 {
		clientIP = clientIP[:64]
	}
	if len(clientUA) > 256 {
		clientUA = clientUA[:256]
	}

	var out PublicInviteResult
	err := transaction(ctx, s.DB, func(tx *sql.Tx) error {
		var invID, caseID, clinicName, serviceName, termBody string
		var clinicID, clientID, modelID int64
		var rawDef []byte
		err := tx.QueryRowContext(ctx, `SELECT r.id,r.clinic_id,r.client_id,r.case_id,k.name,r.service_name,r.model_id,r.term_body,m.definition
 FROM care_intake_invites r
 JOIN clinics k ON k.id=r.clinic_id AND k.active
 JOIN clients c ON c.clinic_id=r.clinic_id AND c.id=r.client_id AND c.active
 JOIN care_questionnaires m ON m.id=r.model_id
 WHERE r.secret_hash=$1 AND r.status='pending' AND r.expires_at>clock_timestamp()
 FOR UPDATE OF r`, hash).Scan(&invID, &clinicID, &clientID, &caseID, &clinicName, &serviceName, &modelID, &termBody, &rawDef)
		if err != nil {
			return err
		}
		var sv Survey
		if err := sv.decode(rawDef); err != nil {
			return err
		}
		if err := sv.bind(fields); err != nil {
			return err
		}
		ansBytes, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		ev := canonicalEvidenceDigest(invID, modelID, termBody, fields, signerName, ink, now)
		if _, err := tx.ExecContext(ctx, `UPDATE care_intake_invites
 SET status='submitted',secret_hash=NULL,submitted_at=$2,signer_name=$3,ink=$4,answers=$5,evidence_digest=$6,client_ip=$7,client_ua=$8
 WHERE id=$1 AND status='pending'`,
			invID, now, signerName, ink, string(ansBytes), ev, clientIP, clientUA,
		); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO care_audit(clinic_id,client_id,actor_id,case_id,action)
 VALUES($1,$2,NULL,nullif($3,''),'remote_invite.submitted')`, clinicID, clientID, caseID)
		if err != nil {
			return err
		}
		out = PublicInviteResult{
			ClinicName:    clinicName,
			ServiceName:   serviceName,
			EvidenceShort: shortDigestHex(ev),
			SubmittedAt:   now,
		}
		return nil
	})
	return out, err
}

func (q scope) loadRemoteInviteAlerts() ([]AlertFlag, error) {
	rows, err := q.QueryContext(q.ctx, `SELECT r.service_name,to_char(r.submitted_at AT TIME ZONE $3,'DD/MM/YYYY'),m.definition,r.answers
 FROM care_intake_invites r JOIN care_questionnaires m ON m.id=r.model_id
 WHERE r.clinic_id=$1 AND r.client_id=$2 AND r.status='submitted'
 ORDER BY r.submitted_at DESC LIMIT 3`, q.Clinic, q.Client, q.Zone)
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
	var out []AlertFlag
	for _, s := range surveys {
		out = append(out, extractAlerts(s)...)
	}
	return out, nil
}

