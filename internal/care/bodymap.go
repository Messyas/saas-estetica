package care

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"
)

const (
	MapFace      = "face"
	MapBodyFront = "body_front"
	MapBodyBack  = "body_back"
)

// BodyMarker stores a normalized percentage coordinate (0..100) and clinical annotation on an anatomical SVG.
type BodyMarker struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Label string  `json:"label"`
	Note  string  `json:"note,omitempty"`
}

// BodyMapRecord represents an immutable saved face/body map attached to a clinical case.
type BodyMapRecord struct {
	ID           int64
	TemplateKind string
	Author       string
	When         string
	Notes        string
	Markers      []BodyMarker
	MarkersJSON  string
}

// ValidMapKind reports whether kind is a supported anatomical template.
func ValidMapKind(kind string) bool {
	return kind == MapFace || kind == MapBodyFront || kind == MapBodyBack
}

// ValidateBodyMarkers checks coordinate bounds and annotation lengths.
func ValidateBodyMarkers(markers []BodyMarker) error {
	if len(markers) == 0 || len(markers) > 30 {
		return invalid()
	}
	for i := range markers {
		m := &markers[i]
		if math.IsNaN(m.X) || math.IsInf(m.X, 0) || m.X < 0 || m.X > 100 {
			return invalid()
		}
		if math.IsNaN(m.Y) || math.IsInf(m.Y, 0) || m.Y < 0 || m.Y > 100 {
			return invalid()
		}
		m.Label = strings.TrimSpace(m.Label)
		m.Note = strings.TrimSpace(m.Note)
		if m.Label == "" || !utf8.ValidString(m.Label) || utf8.RuneCountInString(m.Label) > 80 {
			return invalid()
		}
		if !utf8.ValidString(m.Note) || utf8.RuneCountInString(m.Note) > 200 {
			return invalid()
		}
	}
	return nil
}

// SaveBodyMap appends a new anatomical annotation map to a clinical case.
func (s Store) SaveBodyMap(ctx context.Context, a Actor, caseID, templateKind string, markers []BodyMarker, notes string) (int64, error) {
	caseID = strings.TrimSpace(caseID)
	templateKind = strings.TrimSpace(templateKind)
	notes = strings.TrimSpace(notes)
	if caseID == "" || !ValidMapKind(templateKind) || !utf8.ValidString(notes) || utf8.RuneCountInString(notes) > 1000 {
		return 0, invalid()
	}
	if err := ValidateBodyMarkers(markers); err != nil {
		return 0, err
	}
	raw, err := json.Marshal(markers)
	if err != nil {
		return 0, invalid()
	}
	var id int64
	err = s.scoped(ctx, a, true, func(q scope) error {
		if !q.Active {
			return denied()
		}
		var role string
		if err := q.QueryRowContext(ctx, accessSQL, q.Clinic, q.Client, q.Account, caseID).Scan(&role); err != nil {
			return err
		}
		if role != "owner" && role != "editor" {
			return denied()
		}
		if err := q.QueryRowContext(ctx, `INSERT INTO care_body_maps(clinic_id,client_id,case_id,author_id,template_kind,markers,notes)
 VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
			q.Clinic, q.Client, caseID, q.Account, templateKind, string(raw), notes,
		).Scan(&id); err != nil {
			return err
		}
		return q.audit("bodymap.created", caseID, id)
	})
	return id, err
}

func (q scope) loadBodyMaps(caseID string) ([]BodyMapRecord, error) {
	rows, err := q.QueryContext(q.ctx, `SELECT m.id,m.template_kind,u.email,to_char(m.created_at AT TIME ZONE $4,'DD/MM/YYYY HH24:MI'),m.notes,m.markers
 FROM care_body_maps m JOIN accounts u ON u.id=m.author_id
 WHERE m.clinic_id=$1 AND m.client_id=$2 AND m.case_id=$3
 ORDER BY m.id DESC LIMIT 20`, q.Clinic, q.Client, caseID, q.Zone)
	if err != nil {
		return nil, err
	}
	return rowsOf(rows, func(r *BodyMapRecord) error {
		var raw []byte
		if err := rows.Scan(&r.ID, &r.TemplateKind, &r.Author, &r.When, &r.Notes, &raw); err != nil {
			return err
		}
		r.MarkersJSON = string(raw)
		return json.Unmarshal(raw, &r.Markers)
	})
}

