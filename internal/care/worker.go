package care

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"image"
	"log/slog"
	"time"

	"github.com/disintegration/imaging"
	"github.com/gen2brain/avif"
	"github.com/gen2brain/webp"
)

type photoJob struct {
	id, lease      string
	clinic, author int64
	attempts       int
	source         []byte
}
type processedPhoto struct {
	photo, thumb  []byte
	width, height int
}

var errRejected = errors.New("unreadable or unsupported source image")
var errCodec = errors.New("image codec failed")

// An encoder failure must not stop the queue or take down the HTTP server.
func processPhoto(src []byte) (result processedPhoto, err error) {
	defer func() {
		if recover() != nil {
			result = processedPhoto{}
			err = errCodec
		}
	}()
	if checkPhoto(src) != nil {
		return result, errRejected
	}
	img, e := imaging.Decode(bytes.NewReader(src), imaging.AutoOrientation(true))
	if e != nil {
		return result, errRejected
	}
	if img.Bounds().Dx() > 2560 || img.Bounds().Dy() > 2560 {
		img = imaging.Fit(img, 2560, 2560, imaging.Lanczos)
	}
	result.width, result.height = img.Bounds().Dx(), img.Bounds().Dy()
	var main, thumb bytes.Buffer
	if err = avif.Encode(&main, img, avif.Options{Quality: 70, QualityAlpha: 90, Speed: 8, ChromaSubsampling: image.YCbCrSubsampleRatio420}); err != nil {
		return result, errCodec
	}
	if img.Bounds().Dx() > 400 || img.Bounds().Dy() > 400 {
		img = imaging.Fit(img, 400, 400, imaging.Linear)
	}
	if err = webp.Encode(&thumb, img, webp.Options{Quality: 84, Method: 4}); err != nil {
		return result, errCodec
	}
	if main.Len() == 0 || main.Len() > 5<<20 || thumb.Len() == 0 || thumb.Len() > 512<<10 {
		return result, errRejected
	}
	result.photo, result.thumb = main.Bytes(), thumb.Bytes()
	return result, nil
}

func (s Store) CleanupMedia(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM care_media_jobs WHERE
 (state='staged' AND created_at<now()-interval '15 minutes')
 OR (state='failed' AND due_at<now()-interval '1 day')`)
	return err
}

// The lease is acquired in one statement and released before CPU-intensive work.
// An expired claim can be replaced. Only the current lease can publish.
func (s Store) ProcessPhoto(ctx context.Context) (bool, error) {
	j := photoJob{lease: rand.Text()}
	err := s.DB.QueryRowContext(ctx, `WITH picked AS (
 SELECT id FROM care_media_jobs WHERE state IN ('queued','processing') AND due_at<=now()
 ORDER BY due_at,id LIMIT 1 FOR UPDATE SKIP LOCKED)
 UPDATE care_media_jobs j SET state='processing',attempts=attempts+1,lease=$1,due_at=now()+interval '5 minutes'
 FROM picked WHERE picked.id=j.id RETURNING j.id,j.source,j.attempts,j.clinic_id,j.author_id`, j.lease).Scan(&j.id, &j.source, &j.attempts, &j.clinic, &j.author)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var result processedPhoto
	cause := errRejected
	var authorClinical bool
	_ = s.DB.QueryRowContext(ctx, `SELECT coalesce(role_clinical,false) FROM memberships WHERE clinic_id=$1 AND account_id=$2 AND active`, j.clinic, j.author).Scan(&authorClinical)
	if j.attempts <= 3 && (authorClinical || s.Enabled(j.clinic, j.author)) {
		result, cause = processPhoto(j.source)
	}
	err = transaction(ctx, s.DB, func(tx *sql.Tx) error {
		var allowed bool
		err := tx.QueryRowContext(ctx, `SELECT m.active AND k.active AND c.active AND cc.owner_id=j.author_id
   FROM care_media_jobs j JOIN memberships m ON m.clinic_id=j.clinic_id AND m.account_id=j.author_id
   JOIN clinics k ON k.id=j.clinic_id JOIN clients c ON c.clinic_id=j.clinic_id AND c.id=j.client_id
   JOIN care_cases cc ON cc.id=j.case_id
   WHERE j.id=$1 AND j.lease=$2 FOR UPDATE OF j FOR SHARE OF m,k,c,cc`, j.id, j.lease).Scan(&allowed)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !allowed {
			cause = errRejected
		}
		if cause == errCodec && j.attempts < 3 {
			_, err = tx.ExecContext(ctx, `UPDATE care_media_jobs SET state='queued',lease=NULL,due_at=now()+interval '10 seconds'*attempts WHERE id=$1`, j.id)
			return err
		}
		action := "media.ready"
		if cause != nil {
			action = "media.failed"
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO care_audit(clinic_id,client_id,actor_id,case_id,action)
   SELECT clinic_id,client_id,author_id,case_id,$2 FROM care_media_jobs WHERE id=$1`, j.id, action); err != nil {
			return err
		}
		if cause != nil {
			_, err = tx.ExecContext(ctx, `UPDATE care_media_jobs SET state='failed',lease=NULL,source=NULL,due_at=now() WHERE id=$1`, j.id)
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO care_assets(id,clinic_id,client_id,case_id,author_id,phase,caption,photo,mime,thumbnail,width,height,created_at)
   SELECT id,clinic_id,client_id,case_id,author_id,phase,caption,$2,'image/avif',$3,$4,$5,created_at FROM care_media_jobs WHERE id=$1`, j.id, result.photo, result.thumb, result.width, result.height)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM care_media_jobs WHERE id=$1", j.id)
		return err
	})
	return true, err
}

// RunMedia is intentionally serial per consumer. The caller bounds concurrency.
func (s Store) RunMedia(ctx context.Context, log *slog.Logger) {
	var cleanup time.Time
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if time.Now().After(cleanup) {
			if err := s.CleanupMedia(ctx); err != nil && ctx.Err() == nil {
				log.Error("media_cleanup_failed")
			}
			cleanup = time.Now().Add(5 * time.Minute)
		}
		worked, err := s.ProcessPhoto(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			log.Error("media_job_failed", "error_code", "DATABASE_QUERY_FAILED")
			timer.Reset(3 * time.Second)
		case worked:
			timer.Reset(0)
		default:
			timer.Reset(750 * time.Millisecond)
		}
	}
}
