package care

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"estetica/internal/platform/fault"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
)

// Normalize raster data and discard metadata before storage. Originals are never retained.
func Normalize(data []byte, ink bool) ([]byte, error) {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 6000 || cfg.Height > 6000 || cfg.Width*cfg.Height > 12000000 {
		return nil, invalid()
	}
	if ink && (kind != "png" || cfg.Width != 600 || cfg.Height != 200) {
		return nil, invalid()
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, invalid()
	}
	var out bytes.Buffer
	if ink {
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
	} else {
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 88})
	}
	if err != nil {
		return nil, err
	}
	if out.Len() > 5<<20 {
		return nil, fault.New("CARE_MEDIA_TOO_LARGE", "care.normalize", 413, nil)
	}
	return out.Bytes(), nil
}
func (q scope) upload(c Command) error {
	if len(c.Images) == 0 || len(c.Images) > 4 || len(c.Caption) > 300 || c.Caption == "" || (c.Phase != "before" && c.Phase != "after" && c.Phase != "during") {
		return invalid()
	}
	for _, data := range c.Images {
		_, err := q.ExecContext(q.ctx, `INSERT INTO care_assets(id,clinic_id,client_id,case_id,author_id,phase,caption,photo) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, rand.Text(), q.Clinic, q.Client, c.Case, q.Account, c.Phase, c.Caption, data)
		if err != nil {
			return err
		}
	}
	return nil
}
func (s Store) Asset(ctx context.Context, a Actor, id, asset string, ink bool) ([]byte, error) {
	var data []byte
	err := s.scoped(ctx, a, false, func(q scope) error {
		var role string
		if err := q.QueryRowContext(ctx, accessSQL, a.Clinic, a.Client, a.Account, id).Scan(&role); err != nil {
			return err
		}
		if role == "viewer" || ink && role != "owner" {
			return denied()
		}
		query := "SELECT photo FROM care_assets WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND id=$4"
		if ink {
			query = "SELECT ink FROM care_documents WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND id=$4 AND decision='accepted'"
		}
		if err := q.QueryRowContext(ctx, query, a.Clinic, a.Client, id, asset).Scan(&data); err != nil {
			return err
		}
		return q.audit("read_asset", id, 0)
	})
	return data, err
}

func (q scope) handoff(c Command) (string, error) {
	if len(c.Document) > 8000 || strings.TrimSpace(c.Document) == "" {
		return "", invalid()
	}
	var plan string
	if err := q.QueryRowContext(q.ctx, `SELECT plan FROM care_cases WHERE clinic_id=$1 AND client_id=$2 AND id=$3 AND version=$4`, q.Clinic, q.Client, c.Case, c.Version).Scan(&plan); err == sql.ErrNoRows {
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
		err := tx.QueryRowContext(ctx, `SELECT d.id,d.clinic_id,d.client_id,d.case_id,d.author_id,d.body,d.digest FROM care_documents d
   JOIN memberships m ON m.clinic_id=d.clinic_id AND m.account_id=d.author_id AND m.active
   JOIN clinics k ON k.id=d.clinic_id AND k.active
   JOIN clients c ON c.clinic_id=d.clinic_id AND c.id=d.client_id AND c.active
   WHERE d.secret_hash=$1 AND d.decision IS NULL AND d.expires>clock_timestamp() FOR UPDATE OF d`, digest([]byte(secret))).Scan(&doc.ID, &clinic, &client, &id, &author, &doc.Body, &checksum)
		if err != nil {
			return err
		}
		if !s.Enabled(clinic, author) || !bytes.Equal(checksum, digest([]byte(doc.Body))) {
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
