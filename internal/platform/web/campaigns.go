package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/campaigns"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/platform/fault"
)

type WhatsAppPreview struct {
	TaskID     int64
	ClientName string
	URL        string
	Message    string
}

func (a *app) campaignsPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "campaigns.view", identity.Roles.CanOperate)
	if !ok {
		return
	}
	loc := dashboard.LoadLocation(account.Timezone)
	year := time.Now().In(loc).Year()
	if raw := strings.TrimSpace(r.URL.Query().Get("year")); raw != "" {
		if y, err := strconv.Atoi(raw); err == nil && y >= 2000 && y <= 2100 {
			year = y
		}
	}
	list, err := a.campaigns.ListByYear(r.Context(), account.ClinicID, year)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.list", err)
		return
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.list_professionals", err)
		return
	}
	tpls, err := a.messaging.ListTemplates(r.Context(), account.ClinicID, "")
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.list_templates", err)
		return
	}
	v := a.baseClinicView(account)
	v.Campaigns = true
	v.CampaignYear = year
	v.CampaignList = list
	v.Professionals = profs
	v.MessageTemplates = tpls
	render(w, http.StatusOK, v)
}

func parseCampaignForm(r *http.Request) (campaigns.CampaignInput, error) {
	inactiveDays := 60
	if raw := strings.TrimSpace(r.PostForm.Get("inactive_days")); raw != "" {
		d, err := strconv.Atoi(raw)
		if err != nil || d < 0 {
			return campaigns.CampaignInput{}, fault.New(fault.CodeInvalidForm, "campaigns.parse", 400, err)
		}
		inactiveDays = d
	}
	recDay := 0
	if raw := strings.TrimSpace(r.PostForm.Get("recurrence_day")); raw != "" {
		d, err := strconv.Atoi(raw)
		if err != nil || d < 0 || d > 31 {
			return campaigns.CampaignInput{}, fault.New(fault.CodeInvalidForm, "campaigns.parse", 400, err)
		}
		recDay = d
	}
	var profID, tplID int64
	if raw := strings.TrimSpace(r.PostForm.Get("owner_professional_id")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			return campaigns.CampaignInput{}, fault.New(fault.CodeInvalidForm, "campaigns.parse", 400, err)
		}
		profID = v
	}
	if raw := strings.TrimSpace(r.PostForm.Get("template_id")); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			return campaigns.CampaignInput{}, fault.New(fault.CodeInvalidForm, "campaigns.parse", 400, err)
		}
		tplID = v
	}
	return campaigns.CampaignInput{
		Name:                r.PostForm.Get("name"),
		Objective:           r.PostForm.Get("objective"),
		StartsOn:            r.PostForm.Get("starts_on"),
		EndsOn:              r.PostForm.Get("ends_on"),
		Recurrence:          r.PostForm.Get("recurrence"),
		RecurrenceDay:       recDay,
		SeriesEndsOn:        r.PostForm.Get("series_ends_on"),
		InactiveDays:        inactiveDays,
		IncludeNeverVisited: r.PostForm.Get("include_never_visited") == "on",
		OwnerProfessionalID: profID,
		Channel:             r.PostForm.Get("channel"),
		TemplateID:          tplID,
		ContactWindowStart:  r.PostForm.Get("contact_window_start"),
		ContactWindowEnd:    r.PostForm.Get("contact_window_end"),
	}, nil
}

func (a *app) campaignNewPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "campaigns.new", identity.Roles.CanOperate)
	if !ok {
		return
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.list_professionals", err)
		return
	}
	tpls, err := a.messaging.ListTemplates(r.Context(), account.ClinicID, "")
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.list_templates", err)
		return
	}
	v := a.baseClinicView(account)
	v.CampaignNew = true
	v.Professionals = profs
	v.MessageTemplates = tpls
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "campaign-create-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) campaignCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "campaigns.create", identity.Roles.CanOperate)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "campaigns.create", http.StatusBadRequest)
		return
	}
	in, err := parseCampaignForm(r)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidForm, "campaigns.create", http.StatusBadRequest)
		return
	}
	id, err := a.campaigns.Create(r.Context(), account.ClinicID, account.AccountID, in)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.create", err)
		return
	}
	http.Redirect(w, r, "/campaigns/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

func (a *app) renderCampaignDetail(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, id int64, wa *WhatsAppPreview, notice string, status int, issue *fault.Error) {
	c, err := a.campaigns.Get(r.Context(), account.ClinicID, id)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.get", err)
		return
	}
	occs, err := a.campaigns.ListOccurrences(r.Context(), account.ClinicID, id)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.list_occurrences", err)
		return
	}
	eligible, err := a.campaigns.PreviewEligible(r.Context(), account.ClinicID, account.Timezone, time.Now(), id)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.preview_eligible", err)
		return
	}
	eligibleTotal, err := a.campaigns.CountEligible(r.Context(), account.ClinicID, account.Timezone, time.Now(), id)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.count_eligible", err)
		return
	}
	q := r.URL.Query()
	dir, cursor := "", ""
	if after := strings.TrimSpace(q.Get("after")); after != "" {
		dir, cursor = "after", after
	} else if before := strings.TrimSpace(q.Get("before")); before != "" {
		dir, cursor = "before", before
	}
	taskPage, err := a.campaigns.ListTasksPage(r.Context(), a.pager, account.ClinicID, roleScope(account.Roles), id, 25, dir, cursor)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.list_tasks", err)
		return
	}
	res, err := a.campaigns.Results(r.Context(), account.ClinicID, id, account.Roles.CanAccessFinance())
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.results", err)
		return
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.list_professionals", err)
		return
	}
	tpls, err := a.messaging.ListTemplates(r.Context(), account.ClinicID, "")
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.list_templates", err)
		return
	}
	v := a.baseClinicView(account)
	v.CampaignDetail = true
	v.Campaign = c
	v.CampaignOccurrences = occs
	v.CampaignEligible = eligible
	v.CampaignEligibleTotal = eligibleTotal
	v.CampaignTasks = taskPage.Items
	v.CampaignTaskPage = taskPage
	v.CampaignResults = res
	v.CampaignTransitions = campaigns.AllowedTransitions(c.Status)
	v.Professionals = profs
	v.MessageTemplates = tpls
	v.WhatsAppPreview = wa
	v.Notice = notice
	if r.Method == http.MethodGet && r.URL.Query().Get("preview") == "1" && r.Header.Get("HX-Request") == "true" {
		renderFragment(w, status, "campaign-preview", v)
		return
	}
	if issue != nil {
		renderError(w, issue, v)
		return
	}
	render(w, status, v)
}

func (a *app) campaignDetailPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "campaigns.detail", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "campaigns.detail", http.StatusBadRequest)
		return
	}
	a.renderCampaignDetail(w, r, account, id, nil, "", http.StatusOK, nil)
}

func (a *app) campaignEdit(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "campaigns.edit", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "campaigns.edit", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "campaigns.edit", http.StatusBadRequest)
		return
	}
	current, err := a.campaigns.Get(r.Context(), account.ClinicID, id)
	if err != nil {
		respondCampaignActionError(w, "campaigns.edit", err)
		return
	}
	if current.Status == campaigns.StatusEnded {
		reject(w, fault.CodeInvalidCampaignState, "campaigns.edit", http.StatusConflict)
		return
	}
	in, err := parseCampaignForm(r)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			a.renderCampaignEditor(w, r, account, current, fe)
			return
		}
		reject(w, fault.CodeInvalidForm, "campaigns.edit", http.StatusBadRequest)
		return
	}
	if !r.PostForm.Has("contact_window_start") {
		in.ContactWindowStart = current.ContactWindowStart
	}
	if !r.PostForm.Has("contact_window_end") {
		in.ContactWindowEnd = current.ContactWindowEnd
	}
	if err := a.campaigns.Update(r.Context(), account.ClinicID, account.AccountID, id, in); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if fe.Status == http.StatusBadRequest || fe.Code == fault.CodeInactiveReference {
				current.Name, current.Objective = in.Name, in.Objective
				current.StartsOn, current.EndsOn, current.SeriesEndsOn = in.StartsOn, in.EndsOn, in.SeriesEndsOn
				current.Recurrence, current.RecurrenceDay = in.Recurrence, in.RecurrenceDay
				current.InactiveDays, current.IncludeNeverVisited = in.InactiveDays, in.IncludeNeverVisited
				current.Channel, current.TemplateID, current.OwnerProfessionalID = in.Channel, in.TemplateID, in.OwnerProfessionalID
				a.renderCampaignEditor(w, r, account, current, fe)
				return
			}
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.edit", err)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		target := "/campaigns/" + strconv.FormatInt(id, 10)
		if year := campaignActionYear(r); year > 0 {
			target = campaignListReturn(year)
		}
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if year := campaignActionYear(r); year > 0 {
		http.Redirect(w, r, campaignListReturn(year), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/campaigns/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

func (a *app) campaignTransition(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "campaigns.transition", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "campaigns.transition", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "campaigns.transition", http.StatusBadRequest)
		return
	}
	if err := a.campaigns.Transition(r.Context(), account.ClinicID, account.AccountID, id, strings.TrimSpace(r.PostForm.Get("to"))); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.transition", err)
		return
	}
	http.Redirect(w, r, "/campaigns/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

func (a *app) campaignDuplicate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "campaigns.duplicate", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "campaigns.duplicate", http.StatusBadRequest)
		return
	}
	newID, err := a.campaigns.Duplicate(r.Context(), account.ClinicID, account.AccountID, id)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.duplicate", err)
		return
	}
	http.Redirect(w, r, "/campaigns/"+strconv.FormatInt(newID, 10), http.StatusSeeOther)
}

func (a *app) campaignMaterialize(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "campaigns.materialize", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "campaigns.materialize", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "campaigns.materialize", http.StatusBadRequest)
		return
	}
	var occID int64
	if raw := strings.TrimSpace(r.PostForm.Get("occurrence_id")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			reject(w, fault.CodeInvalidForm, "campaigns.materialize", http.StatusBadRequest)
			return
		}
		occID = parsed
	}
	if occID <= 0 {
		occs, err := a.campaigns.ListOccurrences(r.Context(), account.ClinicID, id)
		if err != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.materialize", err)
			return
		}
		if len(occs) == 0 {
			reject(w, fault.CodeResourceNotFound, "campaigns.materialize", http.StatusNotFound)
			return
		}
		occID = occs[0].ID
	}
	if _, err := a.campaigns.MaterializeTasks(r.Context(), account.ClinicID, account.Timezone, time.Now(), id, occID); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "campaigns.materialize", err)
		return
	}
	http.Redirect(w, r, "/campaigns/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

func (a *app) templatesPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "templates.view", identity.Roles.CanOperate)
	if !ok {
		return
	}
	tpls, err := a.messaging.ListTemplates(r.Context(), account.ClinicID, "")
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "templates.list", err)
		return
	}
	v := a.baseClinicView(account)
	v.Templates = true
	v.MessageTemplates = tpls
	render(w, http.StatusOK, v)
}

func (a *app) templateNewPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "templates.new", identity.Roles.CanOperate)
	if !ok {
		return
	}
	v := a.baseClinicView(account)
	v.TemplateNew = true
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "template-create-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) templateCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "templates.create", identity.Roles.CanOperate)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "templates.create", http.StatusBadRequest)
		return
	}
	if _, err := a.messaging.CreateTemplate(r.Context(), account.ClinicID, account.AccountID, messaging.TemplateInput{
		Title:   r.PostForm.Get("title"),
		Channel: r.PostForm.Get("channel"),
		Purpose: r.PostForm.Get("purpose"),
		Body:    r.PostForm.Get("body"),
		Active:  true,
	}); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if fe.Status < 500 {
				v := a.baseClinicView(account)
				v.TemplateNew = true
				v.MessageTemplate = messaging.Template{Title: r.PostForm.Get("title"), Channel: r.PostForm.Get("channel"), Purpose: r.PostForm.Get("purpose"), Body: r.PostForm.Get("body")}
				renderError(w, fe, v)
				return
			}
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "templates.create", err)
		return
	}
	http.Redirect(w, r, "/templates", http.StatusSeeOther)
}

func (a *app) templateEdit(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "templates.edit", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "templates.edit", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "templates.edit", http.StatusBadRequest)
		return
	}
	if err := a.messaging.UpdateTemplate(r.Context(), account.ClinicID, account.AccountID, id, messaging.TemplateInput{
		Title:   r.PostForm.Get("title"),
		Channel: r.PostForm.Get("channel"),
		Purpose: r.PostForm.Get("purpose"),
		Body:    r.PostForm.Get("body"),
		Active:  r.PostForm.Get("active") != "off",
	}); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if fe.Status == http.StatusBadRequest {
				v := a.baseClinicView(account)
				v.TemplateNew, v.TemplateEditing = true, true
				v.MessageTemplate = messaging.Template{ID: id, Title: r.PostForm.Get("title"), Channel: r.PostForm.Get("channel"), Purpose: r.PostForm.Get("purpose"), Body: r.PostForm.Get("body")}
				renderError(w, fe, v)
				return
			}
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "templates.edit", err)
		return
	}
	http.Redirect(w, r, "/templates", http.StatusSeeOther)
}

func (a *app) contactOpenWhatsApp(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "contacts.open_whatsapp", identity.Roles.CanOperate)
	if !ok {
		return
	}
	taskID, err := strconv.ParseInt(r.PathValue("task_id"), 10, 64)
	if err != nil || taskID <= 0 {
		reject(w, fault.CodeInvalidForm, "contacts.open_whatsapp", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "contacts.open_whatsapp", http.StatusBadRequest)
		return
	}
	task, err := a.campaigns.ReevaluateTask(r.Context(), account.ClinicID, account.Timezone, time.Now(), taskID)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "contacts.open_whatsapp", err)
		return
	}
	camp, err := a.campaigns.Get(r.Context(), account.ClinicID, task.CampaignID)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "contacts.open_whatsapp", err)
		return
	}
	var tplID int64
	var tplVersion int
	msgBody := strings.TrimSpace(r.PostForm.Get("message"))
	if camp.TemplateID > 0 {
		if tpl, tErr := a.messaging.GetTemplate(r.Context(), account.ClinicID, camp.TemplateID); tErr == nil {
			tplID = tpl.ID
			tplVersion = tpl.Version
			if msgBody == "" {
				loc := dashboard.LoadLocation(account.Timezone)
				nowLocal := time.Now().In(loc)
				rendered, rErr := messaging.RenderTemplate(tpl.Body, messaging.TemplateVars{
					Name:         task.ClientName,
					Professional: camp.OwnerName,
					Date:         nowLocal.Format("02/01/2006"),
					Time:         nowLocal.Format("15:04"),
				})
				if rErr != nil {
					var fe *fault.Error
					if errors.As(rErr, &fe) {
						a.renderCampaignDetail(w, r, account, task.CampaignID, nil, "", fe.Status, fe)
						return
					}
					unavailable(w, fault.CodeInvalidTemplateVariable, "contacts.open_whatsapp", rErr)
					return
				}
				msgBody = rendered
			}
		}
	}
	if msgBody == "" {
		msgBody = "Olá, " + task.ClientName + "!"
	}
	waURL, err := messaging.BuildWhatsAppURL(task.ClientPhone, msgBody)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			a.renderCampaignDetail(w, r, account, task.CampaignID, nil, "", fe.Status, fe)
			return
		}
		reject(w, fault.CodeMissingContactPhone, "contacts.open_whatsapp", http.StatusBadRequest)
		return
	}
	if err := a.messaging.RecordWhatsAppOpen(r.Context(), account.ClinicID, account.AccountID, taskID, tplID, tplVersion); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "contacts.open_whatsapp", err)
		return
	}
	preview := &WhatsAppPreview{
		TaskID:     taskID,
		ClientName: task.ClientName,
		URL:        waURL,
		Message:    msgBody,
	}
	a.renderCampaignDetail(w, r, account, task.CampaignID, preview, "Link do WhatsApp gerado. O envio só é contabilizado ao confirmar 'Enviei'.", http.StatusOK, nil)
}

func (a *app) contactMarkSent(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "contacts.mark_sent", identity.Roles.CanOperate)
	if !ok {
		return
	}
	taskID, err := strconv.ParseInt(r.PathValue("task_id"), 10, 64)
	if err != nil || taskID <= 0 {
		reject(w, fault.CodeInvalidForm, "contacts.mark_sent", http.StatusBadRequest)
		return
	}
	task, err := a.campaigns.ReevaluateTask(r.Context(), account.ClinicID, account.Timezone, time.Now(), taskID)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "contacts.mark_sent", err)
		return
	}
	camp, err := a.campaigns.Get(r.Context(), account.ClinicID, task.CampaignID)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "contacts.mark_sent", err)
		return
	}
	var tplID int64
	var tplVer int
	if camp.TemplateID > 0 {
		if tpl, err := a.messaging.GetTemplate(r.Context(), account.ClinicID, camp.TemplateID); err == nil {
			tplID = tpl.ID
			tplVer = tpl.Version
		}
	}
	if err := a.messaging.RecordWhatsAppSent(r.Context(), account.ClinicID, account.AccountID, taskID, tplID, tplVer); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "contacts.mark_sent", err)
		return
	}
	http.Redirect(w, r, "/campaigns/"+strconv.FormatInt(task.CampaignID, 10), http.StatusSeeOther)
}

func (a *app) templateDetail(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "templates.view", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "templates.view", http.StatusBadRequest)
		return
	}
	tpl, err := a.messaging.GetTemplate(r.Context(), account.ClinicID, id)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "templates.view", err)
		return
	}
	if !tpl.Active {
		reject(w, fault.CodeResourceNotFound, "templates.view", http.StatusNotFound)
		return
	}
	v := a.baseClinicView(account)
	v.TemplateNew = true
	v.TemplateViewing = strings.HasSuffix(r.URL.Path, "/detail")
	v.TemplateEditing = !v.TemplateViewing
	v.MessageTemplate = tpl
	if r.Header.Get("HX-Request") == "true" {
		if v.TemplateViewing {
			renderFragment(w, http.StatusOK, "template-detail", v)
		} else {
			renderFragment(w, http.StatusOK, "template-create-form", v)
		}
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) templateDelete(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "templates.delete", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "templates.delete", http.StatusBadRequest)
		return
	}
	if err := a.messaging.ArchiveTemplate(r.Context(), account.ClinicID, account.AccountID, id); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "templates.delete", err)
		return
	}
	http.Redirect(w, r, "/templates", http.StatusSeeOther)
}
