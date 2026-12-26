package care

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"estetica/internal/platform/fault"
	"image"

	"image/png"
	"strings"
)

// NormalizeInk accepts only the fixed-size signature canvas and preserves it losslessly.
func NormalizeInk(data []byte) ([]byte, error) {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 6000 || cfg.Height > 6000 || cfg.Width*cfg.Height > 12000000 {
		return nil, invalid()
	}
	if kind != "png" || cfg.Width != 600 || cfg.Height != 200 {
		return nil, invalid()
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, invalid()
	}
	var out bytes.Buffer
	marks := 0
	for y := 0; y < 200; y++ {
		for x := 0; x < 600; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			if a > 50000 && r+g+b < 100000 {
				marks++
			}
		}
	}
	if marks < 30 || marks > 60000 {
		return nil, invalid()
	}
	err = png.Encode(&out, img)

	if err != nil {
		return nil, err
	}
	if out.Len() > 5<<20 {
		return nil, fault.New("CARE_MEDIA_TOO_LARGE", "care.normalize", 413, nil)
	}
	return out.Bytes(), nil
}
func (s Store) Asset(ctx context.Context, a Actor, id, asset string, ink, thumb bool) ([]byte, string, error) {
	var mime string
	var data []byte
	err := s.scoped(ctx, a, false, func(q scope) error {
		var role string
		if err := q.QueryRowContext(ctx, accessSQL, a.Clinic, a.Client, a.Account, id).Scan(&role); err != nil {
			return err
		}
		if role == "viewer" || ink && role != "owner" {
			return denied()
		}
		query := "SELECT photo,mime FROM care_assets WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND id=$4"
		if thumb {
			query = "SELECT coalesce(thumbnail,photo),CASE WHEN thumbnail IS NULL THEN mime ELSE 'image/webp' END FROM care_assets WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND id=$4"
		}
		if ink {
			query = "SELECT ink,'image/png' FROM care_documents WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND id=$4 AND decision='accepted'"
		}
		if err := q.QueryRowContext(ctx, query, a.Clinic, a.Client, id, asset).Scan(&data, &mime); err != nil {
			return err
		}
		return q.audit("read_asset", id, 0)
	})
	return data, mime, err
}

func (q scope) handoff(c Command) (string, error) {
	if len(c.Document) > 8000 || strings.TrimSpace(c.Document) == "" {
		return "", invalid()
	}
	var plan string
	if err := q.QueryRowContext(q.ctx, `SELECT concat_ws(E'\n',plan,'Sessões previstas · '||planned_sessions,'Frequência · '||nullif(frequency,''),'Próxima data prevista · '||to_char(next_visit,'DD/MM/YYYY')) FROM care_cases WHERE clinic_id=$1 AND client_id=$2 AND id=$3 AND version=$4`, q.Clinic, q.Client, c.Case, c.Version).Scan(&plan); err == sql.ErrNoRows {
		return "", conflict()
	} else if err != nil {
		return "", err
	}
	body := q.Name + "\n\n" + c.Document
	if plan != "" {
		body += "\n\n" + plan
	}
	secret := rand.Text()
	if _, err := q.ExecContext(q.ctx, "UPDATE care_documents SET secret_hash=NULL,decision='superseded',decided_at=now() WHERE case_id=$1 AND decision IS NULL", c.Case); err != nil {
		return "", err
	}
	if _, err := q.ExecContext(q.ctx, `INSERT INTO care_documents(id,clinic_id,client_id,case_id,author_id,body,digest,secret_hash,expires)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,now()+interval '10 minutes')`, rand.Text(), q.Clinic, q.Client, c.Case, q.Account, body, digest([]byte(body)), digest([]byte(secret))); err != nil {
		return "", err
	}
	_, err := q.ExecContext(q.ctx, "DELETE FROM sessions WHERE token=$1 AND account=$2 AND clinic_id=$3", q.Session, q.Account, q.Clinic)
	return secret, err
}

type Decision struct {
	Action, Name string
	Ink          []byte
}

func (s Store) Sign(ctx context.Context, secret string, d Decision) (Document, error) {
	var doc Document
	if secret == "" {
		return doc, missing()
	}
	err := transaction(ctx, s.DB, func(tx *sql.Tx) error {
		var clinic, client, author int64
		var id string
		var checksum []byte
		var authorClinical bool
		err := tx.QueryRowContext(ctx, `SELECT d.id,d.clinic_id,d.client_id,d.case_id,d.author_id,d.body,d.digest,coalesce(m.role_clinical,false) FROM care_documents d
   JOIN memberships m ON m.clinic_id=d.clinic_id AND m.account_id=d.author_id AND m.active
   JOIN clinics k ON k.id=d.clinic_id AND k.active
   JOIN clients c ON c.clinic_id=d.clinic_id AND c.id=d.client_id AND c.active
   WHERE d.secret_hash=$1 AND d.decision IS NULL AND d.expires>clock_timestamp() FOR UPDATE OF d`, digest([]byte(secret))).Scan(&doc.ID, &clinic, &client, &id, &author, &doc.Body, &checksum, &authorClinical)
		if err != nil {
			return err
		}
		if (!authorClinical && !s.Enabled(clinic, author)) || !bytes.Equal(checksum, digest([]byte(doc.Body))) {
			return missing()
		}
		action := "presented"
		if d.Action != "" {
			switch d.Action {
			case "accepted":
				if len(d.Ink) == 0 || len(d.Name) > 200 || strings.TrimSpace(d.Name) == "" {
					return invalid()
				}
			case "cancelled", "declined":
				d.Name = ""
				d.Ink = nil
			default:
				return invalid()
			}
			action = d.Action
			if _, err = tx.ExecContext(ctx, `UPDATE care_documents SET decision=$1,signer=$2,ink=$3,decided_at=now(),secret_hash=NULL WHERE id=$4`, action, d.Name, d.Ink, doc.ID); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO care_audit(clinic_id,client_id,case_id,action) VALUES($1,$2,$3,$4)`, clinic, client, id, action)
		return err
	})
	return doc, err
}
