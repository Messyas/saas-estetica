package web

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"estetica/internal/care"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

func careFailure(w http.ResponseWriter, err error) {
	var fe *fault.Error
	if errors.As(err, &fe) {
		respond(w, fe)
		return
	}
	unavailable(w, fault.CodeDatabaseQueryFailed, "care.workspace", err)
}
func careInvalid() error { return fault.New("CARE_INVALID_INPUT", "care.form", 422, nil) }
func number(s string) int64 {
	if s == "" {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return -1
	}
	return n
}
func parseCare(w http.ResponseWriter, r *http.Request) (care.Command, error) {
	var c care.Command
	media := strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data")
	if media {
		r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
		if err := r.ParseMultipartForm(12 << 20); err != nil {
			return c, fault.New("CARE_MEDIA_TOO_LARGE", "care.upload", 413, err)
		}
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, 65536)
		if err := r.ParseForm(); err != nil {
			return c, careInvalid()
		}
	}
	f := r.PostForm
	g := f.Get
	c = care.Command{Action: g("action"), Case: g("case_id"), Key: g("key"), Appointment: number(g("appointment")), Target: number(g("target")), Role: g("role"), Version: number(g("version")), Plan: g("plan"), Document: g("document"), Parent: number(g("parent"))}
	if c.Action == "open" {
		for i, title := range f["title"] {
			value := func(k string) string {
				if len(f[k]) > i {
					return strings.TrimSpace(f[k][i])
				}
				return ""
			}
			suffix := strconv.Itoa(i + 1)
			names, periods, results := f["treatment_"+suffix], f["period_"+suffix], f["result_"+suffix]
			if len(names) != len(periods) || len(names) != len(results) {
				return c, careInvalid()
			}
			var prior []care.PriorTreatment
			for j, name := range names {
				if name+periods[j]+results[j] == "" {
					continue
				}
				prior = append(prior, care.PriorTreatment{Treatment: strings.TrimSpace(name), Period: periods[j], Result: results[j]})
			}
			if len(prior) == 0 && value("prior_status") == "" && strings.TrimSpace(title) == "" && value("report")+value("category")+value("pain")+value("history")+value("onset") == "" {
				continue
			}
			c.Concerns = append(c.Concerns, care.Intake{PriorStatus: value("prior_status"), Prior: prior, Title: strings.TrimSpace(title), Category: value("category"), Onset: value("onset"), History: value("history"), Report: value("report"), Pain: value("pain")})
		}
	}
	if c.Action == "entry" {
		c.Note = care.Note{Comment: g("comment"), Procedure: g("procedure"), Observation: g("observation"), Materials: g("materials"), Outcome: g("outcome"), Followup: g("followup"), Satisfaction: g("satisfaction"), Pain: g("pain"), Feedback: g("feedback")}
	}
	if c.Action == "media" {
		if !media || g("authorized") != "yes" || len(r.MultipartForm.File["photos"]) > 4 {
			return c, careInvalid()
		}
		c.Phase = g("phase")
		c.Caption = g("caption")
		for _, header := range r.MultipartForm.File["photos"] {
			if header.Size > 5<<20 {
				return c, fault.New("CARE_MEDIA_TOO_LARGE", "care.upload", 413, nil)
			}
			src, err := header.Open()
			if err != nil {
				return c, err
			}
			data, err := io.ReadAll(src)
			if e := errors.Join(err, src.Close()); e != nil {
				return c, e
			}
			photo, err := care.Normalize(data, false)
			if err != nil {
				return c, err
			}
			c.Images = append(c.Images, photo)
		}
	}
	return c, nil
}
func (a *app) carePage(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	actor := care.Actor{Clinic: user.ClinicID, Account: user.AccountID, Client: number(r.PathValue("id")), Session: token(r)}
	if !a.care.Enabled(actor.Clinic, actor.Account) || actor.Client <= 0 {
		reject(w, fault.CodeResourceNotFound, "care.scope", 404)
		return
	}
	ctx := r.Context()
	if r.Method == "POST" {
		cmd, err := parseCare(w, r)
		if err != nil {
			careFailure(w, err)
			return
		}
		secret, err := a.care.Apply(ctx, actor, cmd)
		if err != nil {
			careFailure(w, err)
			return
		}
		if secret != "" {
			a.cookie(w, "", -1)
			a.signCookie(w, secret, 600)
			http.Redirect(w, r, "/signing", 303)
			return
		}
		location := r.URL.Path
		if cmd.Case != "" {
			location += "?case=" + url.QueryEscape(cmd.Case)
		}
		http.Redirect(w, r, location, 303)
		return
	}
	f := r.URL.Query()
	id := f.Get("case")
	if asset := r.PathValue("asset"); asset != "" {
		ink := f.Get("type") == "signature"
		data, err := a.care.Asset(ctx, actor, id, asset, ink)
		if err != nil {
			careFailure(w, err)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		if ink {
			w.Header().Set("Content-Type", "image/png")
		}
		if _, err = w.Write(data); err != nil {
			report(w, fault.New(fault.CodeResponseWriteFailed, "care.media", 503, err))
		}
		return
	}
	scope := pagination.Scope{ClinicID: user.ClinicID, List: "care.cases", Sort: "created", RoleScope: fmt.Sprint(user.AccountID), FilterHash: fmt.Sprint(actor.Client)}
	history := scope
	history.List = "care.entries"
	history.FilterHash += ":" + id
	var cursor, entry pagination.Cursor
	var err error
	if next := f.Get("next"); next != "" {
		cursor, err = a.pager.Decode(scope, next)
		if err != nil {
			careFailure(w, err)
			return
		}
	}
	if older := f.Get("older"); older != "" {
		entry, err = a.pager.Decode(history, older)
		if err != nil {
			careFailure(w, err)
			return
		}
	}
	p, err := a.care.Read(ctx, actor, id, cursor.Time, cursor.Text, entry.ID)
	if err != nil {
		careFailure(w, err)
		return
	}
	if len(p.Cards) > 25 {
		p.Cards = p.Cards[:25]
		last := p.Cards[24]
		p.Next, err = a.pager.Encode(scope, pagination.Cursor{Time: last.Created, Text: last.ID, ID: actor.Client})
		if err != nil {
			careFailure(w, err)
			return
		}
	}
	if len(p.Entries) > 25 {
		p.Entries = p.Entries[:25]
		history.FilterHash = fmt.Sprint(actor.Client) + ":" + p.ID
		p.Older, err = a.pager.Encode(history, pagination.Cursor{ID: p.Entries[24].ID})
		if err != nil {
			careFailure(w, err)
			return
		}
	}
	p.Appointment = number(f.Get("appointment"))
	p.ReadOnly = p.ReadOnly || f.Get("mode") == "read"
	v := a.baseClinicView(user)
	v.Care = &p
	render(w, 200, v)
}
func (a *app) signCookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "care_sign", Path: "/signing", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode, Value: value, MaxAge: age})
}
func (a *app) signing(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie("care_sign")
	if err != nil || token(r) != nil {
		reject(w, fault.CodeResourceNotFound, "care.signing", 404)
		return
	}
	var d care.Decision
	if r.Method == "POST" {
		r.Body = http.MaxBytesReader(w, r.Body, 512<<10)
		if err = r.ParseForm(); err != nil {
			careFailure(w, careInvalid())
			return
		}
		d.Action = r.PostForm.Get("decision")
		if d.Action == "" {
			careFailure(w, careInvalid())
			return
		}
		if d.Action == "accepted" {
			d.Name = r.PostForm.Get("signer")
			raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(r.PostForm.Get("ink"), "data:image/png;base64,"))
			if err != nil {
				careFailure(w, careInvalid())
				return
			}
			d.Ink, err = care.Normalize(raw, true)
			if err != nil {
				careFailure(w, err)
				return
			}
		}
	}
	doc, err := a.care.Sign(r.Context(), cookie.Value, d)
	if err != nil {
		careFailure(w, err)
		return
	}
	if d.Action != "" {
		a.signCookie(w, "", -1)
		doc = care.Document{Status: d.Action}
	}
	renderFragment(w, 200, "signing", view{Signing: doc})
}
