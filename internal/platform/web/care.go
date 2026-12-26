package web

import (
	"encoding/base64"
	"errors"
	"fmt"

	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"estetica/internal/care"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

func careFailure(w http.ResponseWriter, err error) {
	var fe *fault.Error
	if errors.As(err, &fe) {
		if fe.Status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "15")
		}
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
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := r.ParseForm(); err != nil {
		return c, careInvalid()
	}
	f := r.PostForm
	g := f.Get
	c = care.Command{Action: g("action"), Case: g("case_id"), Key: g("key"), Appointment: number(g("appointment")), Target: number(g("target")), Role: g("role"), Version: number(g("version")), Plan: g("plan"), Sessions: g("sessions"), Frequency: g("frequency"), NextVisit: g("next_visit"), Document: g("document"), Parent: number(g("parent"))}
	if c.Action != "open" && c.Action != "draft" && len(f.Encode()) > 65536 {
		return c, careInvalid()
	}
	if c.Action == "answer" {
		fields := make(map[string]string)
		for name, values := range f {
			if len(values) != 1 {
				return c, careInvalid()
			}
			if strings.HasPrefix(name, "answer_") || strings.HasPrefix(name, "detail_") {
				fields[name] = values[0]
			}
		}
		c.Submission = &care.Submission{Service: number(g("service")), Model: number(g("model")), Fields: fields}
	}
	if c.Action == "open" || c.Action == "draft" || c.Action == "discard" {
		c.DraftVersion = number(g("draft_version"))
		if len(f["action"]) != 1 || len(f["draft_version"]) > 1 || len(f["title"]) > 12 {
			return c, careInvalid()
		}
	}
	if c.Action == "open" || c.Action == "draft" {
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
			if len(prior) == 0 && value("prior_status") == "" && strings.TrimSpace(title) == "" && value("report")+value("category")+value("pain")+value("history")+value("onset")+value("onset_kind") == "" {
				continue
			}
			c.Concerns = append(c.Concerns, care.Intake{OnsetKind: value("onset_kind"), PriorStatus: value("prior_status"), Prior: prior, Title: strings.TrimSpace(title), Category: value("category"), Onset: value("onset"), History: value("history"), Report: value("report"), Pain: value("pain")})
		}
	}
	if c.Action == "entry" {
		c.Note = care.Note{Reason: g("reason"), Technique: g("technique"), Equipment: g("equipment"), Product: g("product"), Batch: g("batch"), Expiry: g("expiry"), Incident: g("incident"), Comment: g("comment"), Procedure: g("procedure"), Observation: g("observation"), Materials: g("materials"), Outcome: g("outcome"), Followup: g("followup"), Satisfaction: g("satisfaction"), Pain: g("pain"), Feedback: g("feedback")}
	}
	return c, nil
}
func (a *app) carePage(w http.ResponseWriter, r *http.Request) {
	user, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	actor := care.Actor{Clinic: user.ClinicID, Account: user.AccountID, Client: number(r.PathValue("id")), Session: token(r)}
	if !a.hasClinicalAccess(user) || actor.Client <= 0 {
		reject(w, fault.CodeResourceNotFound, "care.scope", 404)
		return
	}
	ctx := r.Context()
	if r.Method == "POST" {
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			id, err := a.submitMedia(w, r, actor)
			if err != nil {
				careFailure(w, err)
				return
			}
			http.Redirect(w, r, r.URL.Path+"?case="+url.QueryEscape(id)+"&gallery=1#care-gallery", 303)
			return
		}
		cmd, err := parseCare(w, r)
		if err != nil {
			careFailure(w, err)
			return
		}
		secret, err := a.care.Apply(ctx, actor, cmd)
		if err != nil {
			var issue *fault.Error
			if (cmd.Action == "open" || cmd.Action == "draft") && errors.As(err, &issue) && (issue.Code == "CARE_DRAFT_CONFLICT" || issue.Code == "CARE_INVALID_INPUT") {
				page, readErr := a.care.Read(ctx, actor, "", "intake", time.Time{}, "", 0, cmd.Appointment, false)
				if readErr != nil {
					careFailure(w, readErr)
					return
				}
				if page.Active && !page.ReadOnly {
					if issue.Code == "CARE_DRAFT_CONFLICT" || cmd.DraftVersion != page.Draft.Revision {
						page.DraftConflict = true
						page.Submitted = cmd.Concerns
					} else {
						page.DraftInvalid = true
						page.Draft.Concerns = cmd.Concerns
					}
					v := a.baseClinicView(user)
					v.Care = &page
					w.Header().Set("X-Error-Code", string(issue.Code))
					render(w, issue.Status, v)
					return
				}
			}
			if cmd.Action == "answer" && errors.As(err, &issue) && issue.Code == "CARE_INVALID_INPUT" {
				page, readErr := a.care.Read(ctx, actor, cmd.Case, "questions", time.Time{}, "", 0, cmd.Appointment, false)
				if readErr != nil {
					careFailure(w, readErr)
					return
				}
				if form := page.Survey; form != nil && !page.ReadOnly && !form.Saved && form.Model == cmd.Submission.Model && form.Service == cmd.Submission.Service {
					form.Retry = true
					for i := range form.Questions {
						field := &form.Questions[i]
						field.Selected = cmd.Submission.Fields["answer_"+field.Key]
						if field.Selected == field.When {
							field.Detail = cmd.Submission.Fields["detail_"+field.Key]
						}
					}
					v := a.baseClinicView(user)
					v.Care = &page
					w.Header().Set("X-Error-Code", string(issue.Code))
					render(w, issue.Status, v)
					return
				}
			}
			if cmd.Action == "plan" && errors.As(err, &issue) && issue.Code == "CARE_VERSION_CONFLICT" {
				page, readErr := a.care.Read(ctx, actor, cmd.Case, "intake", time.Time{}, "", 0, cmd.Appointment, false)
				if readErr != nil {
					careFailure(w, readErr)
					return
				}
				if page.Role == "owner" && !page.ReadOnly {
					page.Review = &care.PlanReview{Plan: cmd.Plan, Sessions: cmd.Sessions, Frequency: cmd.Frequency, NextVisit: cmd.NextVisit}
					v := a.baseClinicView(user)
					v.Care = &page
					w.Header().Set("X-Error-Code", string(issue.Code))
					render(w, http.StatusConflict, v)
					return
				}
			}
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
			if cmd.Action == "answer" {
				location += "&section=questions"
			}
			if cmd.Action == "entry" {
				location += "&section=entries"
			}
			if cmd.Action == "share" {
				location += "&section=team"
			}
		}
		if cmd.Appointment > 0 {
			sep := "?"
			if cmd.Case != "" {
				sep = "&"
			}
			location += sep + "appointment=" + strconv.FormatInt(cmd.Appointment, 10)
		}
		http.Redirect(w, r, location, 303)
		return
	}
	f := r.URL.Query()
	id := f.Get("case")
	if asset := r.PathValue("asset"); asset != "" {
		ink := f.Get("type") == "signature"
		data, mime, err := a.care.Asset(ctx, actor, id, asset, ink, f.Get("thumb") == "1")
		if err != nil {
			careFailure(w, err)
			return
		}
		w.Header().Set("Content-Type", mime)
		if _, err = w.Write(data); err != nil {
			report(w, fault.New(fault.CodeResponseWriteFailed, "care.media", 503, err))
		}
		return
	}
	scope := pagination.Scope{ClinicID: user.ClinicID, List: "care.cases", Sort: "created", RoleScope: fmt.Sprint(user.AccountID), FilterHash: fmt.Sprint(actor.Client)}
	history := scope
	history.List = "care.entries"
	if f.Get("section") == "questions" {
		history.List = "care.questions"
	}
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
	photos := scope
	photos.List = "care.photos"
	photos.FilterHash += ":" + id
	var p care.Page
	fragment := r.Header.Get("X-Care-Gallery") == "1"
	if fragment || f.Get("photos") != "" {
		var pos pagination.Cursor
		if f.Get("photos") != "" {
			pos, err = a.pager.Decode(photos, f.Get("photos"))
			if err != nil {
				careFailure(w, err)
				return
			}
		}
		p, err = a.care.Gallery(ctx, actor, id, pos.Time, pos.Text)
	} else {
		section := f.Get("section")
		if section == "" {
			section = "intake"
		}
		if f.Get("gallery") == "1" {
			section = "gallery"
		} else if entry.ID != 0 && section != "questions" {
			section = "entries"
		}
		p, err = a.care.Read(ctx, actor, id, section, cursor.Time, cursor.Text, entry.ID, number(f.Get("appointment")), f.Get("mode") == "read")
	}
	if err != nil {
		careFailure(w, err)
		return
	}
	if len(p.Assets) > 12 {
		p.Assets = p.Assets[:12]
		end := p.Assets[11]
		photos.FilterHash = fmt.Sprint(actor.Client) + ":" + p.ID
		p.PhotoNext, err = a.pager.Encode(photos, pagination.Cursor{Time: end.Created, Text: end.ID, ID: actor.Client})
		if err != nil {
			careFailure(w, err)
			return
		}
	}
	if fragment {
		renderFragment(w, 200, "care-gallery", view{Care: &p})
		return
	}
	if f.Get("photos") != "" {
		v := a.baseClinicView(user)
		v.Care = &p
		v.CarePhotos = true
		render(w, 200, v)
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
	if len(p.Responses) > 5 {
		p.Responses = p.Responses[:5]
		history.FilterHash = fmt.Sprint(actor.Client) + ":" + p.ID
		p.Older, err = a.pager.Encode(history, pagination.Cursor{ID: p.Responses[4].ID})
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

	p.ReadOnly = p.ReadOnly || f.Get("mode") == "read"
	v := a.baseClinicView(user)
	v.Care = &p
	v.CareEnabled = true
	a.populateCareExtras(r, user.ClinicID, user.AccountID, actor.Client, &v)
	render(w, 200, v)
}

func zeroTime() time.Time { return time.Time{} }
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
			d.Ink, err = care.NormalizeInk(raw)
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
