package care

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"time"

	"estetica/internal/platform/fault"
)

const (
	MaxFiles     = 32
	MaxFileBytes = 16 << 20
	MaxBodyBytes = 128 << 20
	MaxPixels    = 32_000_000
)

type Upload struct {
	store   Store
	actor   Actor
	command Command
	batch   string
}

func checkPhoto(data []byte) error {
	var cfg image.Config
	var err error
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(data))
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		cfg, err = png.DecodeConfig(bytes.NewReader(data))
	default:
		return invalid()
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return invalid()
	}
	if cfg.Width > 12000 || cfg.Height > 12000 || cfg.Width*cfg.Height > MaxPixels {
		return fault.New("CARE_MEDIA_TOO_LARGE", "care.dimensions", 413, nil)
	}
	return nil
}

func (q scope) canUpload(id string) error {
	var role string
	if err := q.QueryRowContext(q.ctx, accessSQL, q.Clinic, q.Client, q.Account, id).Scan(&role); err != nil {
		return err
	}
	if !q.Active || role != "owner" {
		return denied()
	}
	return nil
}

// Only the random batch ID connects staging rows to a single multipart stream.
// No transaction or client row lock remains open while reading the network.
func (s Store) BeginUpload(ctx context.Context, a Actor, c Command) (*Upload, error) {
	if c.Action != "media" || len(c.Key) < 24 || len(c.Key) > 80 || len(c.Caption) > 400 || strings.TrimSpace(c.Caption) == "" ||
		(c.Phase != "before" && c.Phase != "during" && c.Phase != "after") {
		return nil, invalid()
	}
	if err := s.scoped(ctx, a, false, func(q scope) error { return q.canUpload(c.Case) }); err != nil {
		return nil, err
	}
	return &Upload{s, a, c, rand.Text()}, nil
}
func (u *Upload) Stage(ctx context.Context, raw []byte) error {
	if len(raw) > MaxFileBytes || len(u.command.FileHashes) >= MaxFiles {
		return fault.New("CARE_MEDIA_TOO_LARGE", "care.stage", 413, nil)
	}
	if err := checkPhoto(raw); err != nil {
		return err
	}
	a := u.actor
	// Serialize quota checks only during the insert. No user input in the lock key.
	err := transaction(ctx, u.store.DB, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(871051,hashtext(current_schema()))"); err != nil {
			return err
		}
		var total, local, jobs int64
		if err := tx.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(source_size),0),coalesce(sum(source_size) FILTER(WHERE clinic_id=$1),0) FROM care_media_jobs WHERE state<>'failed'`, a.Clinic).Scan(&jobs, &total, &local); err != nil {
			return err
		}
		if jobs >= 8192 || total+int64(len(raw)) > 2<<30 || local+int64(len(raw)) > 512<<20 {
			return fault.New("CARE_QUEUE_BUSY", "care.capacity", 429, nil)
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO care_media_jobs(id,batch,clinic_id,client_id,case_id,author_id,phase,caption,source,source_size)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, rand.Text(), u.batch, a.Clinic, a.Client, u.command.Case, a.Account, u.command.Phase, u.command.Caption, raw, len(raw))
		return err
	})
	if err == nil {
		u.command.FileHashes = append(u.command.FileHashes, digest(raw))
	}
	return err
}
func (u *Upload) Discard() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := u.store.DB.ExecContext(ctx, "DELETE FROM care_media_jobs WHERE batch=$1 AND state='staged'", u.batch)
	return err
}
func (u *Upload) Commit(ctx context.Context) error {
	if len(u.command.FileHashes) == 0 {
		return invalid()
	}
	return u.store.scoped(ctx, u.actor, true, func(q scope) error {
		if err := q.canUpload(u.command.Case); err != nil {
			return err
		}
		replay, err := q.claim(u.command)
		if err != nil || replay {
			return err
		}
		res, err := q.ExecContext(ctx, `UPDATE care_media_jobs SET state='queued',due_at=clock_timestamp() WHERE batch=$1 AND state='staged'`, u.batch)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if int(n) != len(u.command.FileHashes) {
			return conflict()
		}
		return q.audit("media.queued", u.command.Case, 0)
	})
}
