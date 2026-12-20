package care

import (
	"encoding/json"
	"strconv"
	"strings"
)

func rating(raw string, low, high int) bool {
	if raw == "" {
		return true
	}
	n, e := strconv.Atoi(raw)
	return e == nil && n >= low && n <= high && strconv.Itoa(n) == raw
}
func (q scope) record(c Command) error {
	kind := "note"
	if c.Action == "plan" {
		if strings.TrimSpace(c.Plan) == "" || len(c.Plan) > 8000 || c.Parent != 0 {
			return invalid()
		}
		res, err := q.ExecContext(q.ctx, "UPDATE care_cases SET plan=$1,version=version+1 WHERE clinic_id=$2 AND client_id=$3 AND id=$4 AND version=$5", c.Plan, q.Clinic, q.Client, c.Case, c.Version)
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
		c.Note = Note{Comment: c.Plan}
	} else if c.Parent != 0 {
		var exists bool
		if err := q.QueryRowContext(q.ctx, "SELECT EXISTS(SELECT 1 FROM care_entries WHERE clinic_id=$1 AND client_id=$2 AND case_id=$3 AND id=$4)", q.Clinic, q.Client, c.Case, c.Parent).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return missing()
		}
		kind = "addendum"
	}
	n := c.Note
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
