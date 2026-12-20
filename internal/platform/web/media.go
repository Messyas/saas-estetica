package web

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"estetica/internal/care"
	"estetica/internal/platform/fault"
)

func uploadError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return fault.New("CARE_MEDIA_TOO_LARGE", "care.request", 413, err)
	}
	return careInvalid()
}

// The form sends metadata first so case access can be checked before reading files.
func (a *app) submitMedia(w http.ResponseWriter, r *http.Request, actor care.Actor) (caseID string, result error) {
	control := http.NewResponseController(w)
	for _, err := range []error{control.SetReadDeadline(time.Now().Add(5 * time.Minute)), control.SetWriteDeadline(time.Now().Add(6 * time.Minute))} {
		if err != nil && !errors.Is(err, http.ErrNotSupported) {
			return "", err
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, care.MaxBodyBytes)
	parts, err := r.MultipartReader()
	if err != nil {
		return "", careInvalid()
	}
	fields := url.Values{}
	var batch *care.Upload
	defer func() {
		if batch != nil {
			if err := batch.Discard(); err != nil {
				a.logger.Error("media_staging_cleanup_failed")
			}
		}
	}()
	for {
		part, err := parts.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", uploadError(err)
		}
		if part.FileName() == "" {
			if batch != nil || len(fields) > 10 || fields.Has(part.FormName()) {
				return "", careInvalid()
			}
			b, err := io.ReadAll(io.LimitReader(part, 1025))
			if err != nil {
				return "", uploadError(err)
			}
			if len(b) > 1024 {
				return "", careInvalid()
			}
			fields.Set(part.FormName(), string(b))
			continue
		}
		if part.FormName() != "photos" || fields.Get("authorized") != "yes" {
			return "", careInvalid()
		}
		if batch == nil {
			caseID = fields.Get("case_id")
			batch, err = a.care.BeginUpload(r.Context(), actor, care.Command{Case: caseID, Action: fields.Get("action"), Key: fields.Get("key"), Caption: fields.Get("caption"), Phase: fields.Get("phase")})
			if err != nil {
				return "", err
			}
		}
		if err = a.stagePart(r, batch, part); err != nil {
			return "", err
		}
	}
	if batch == nil {
		return "", careInvalid()
	}
	return caseID, batch.Commit(r.Context())
}

func (a *app) stagePart(r *http.Request, batch *care.Upload, src io.Reader) error {
	select {
	case a.mediaSlots <- struct{}{}:
		defer func() { <-a.mediaSlots }()
	case <-r.Context().Done():
		return r.Context().Err()
	}
	b, err := io.ReadAll(io.LimitReader(src, care.MaxFileBytes+1))
	if err != nil {
		return uploadError(err)
	}
	return batch.Stage(r.Context(), b)
}
