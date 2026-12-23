package web

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"estetica/internal/campaigns"
	"estetica/internal/catalog"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/platform/fault"
)

func campaignActionYear(r *http.Request) int {
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	if year >= 2000 && year <= 2100 {
		return year
	}
	return 0
}

func campaignListReturn(year int) string {
	if year > 0 {
		return "/campaigns?year=" + strconv.Itoa(year)
	}
	return "/campaigns"
}

func (a *app) campaignActionPage(w http.ResponseWriter, r *http.Request) {
	const op = "campaigns.action"
	account, ok := a.requireClinicRole(w, r, op, identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
		return
	}
	c, err := a.campaigns.Get(r.Context(), account.ClinicID, id)
	if err != nil {
		respondCampaignActionError(w, op, err)
		return
	}
	if strings.HasSuffix(r.URL.Path, "/delete") {
		v := a.baseClinicView(account)
		v.Campaign = c
		v.CampaignAction = "delete"
		v.CampaignYear = campaignActionYear(r)
		v.CampaignReturn = "/campaigns/" + strconv.FormatInt(c.ID, 10)
		if v.CampaignYear > 0 {
			v.CampaignReturn = campaignListReturn(v.CampaignYear)
		}
		if r.Header.Get("HX-Request") == "true" {
			renderFragment(w, http.StatusOK, "campaign-delete-form", v)
			return
		}
		render(w, http.StatusOK, v)
		return
	}
	if !strings.HasSuffix(r.URL.Path, "/discard") {
		if c.Status == campaigns.StatusEnded {
			reject(w, fault.CodeInvalidCampaignState, op, http.StatusConflict)
			return
		}
		a.renderCampaignEditor(w, r, account, c, nil)
		return
	}
	if c.Status != campaigns.StatusDraft {
		reject(w, fault.CodeInvalidCampaignState, op, http.StatusConflict)
		return
	}
	v := a.baseClinicView(account)
	v.Campaign = c
	v.CampaignAction = "discard"
	v.CampaignYear = campaignActionYear(r)
	v.CampaignReturn = campaignListReturn(v.CampaignYear)
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "campaign-discard-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) renderCampaignEditor(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, c campaigns.Campaign, issue *fault.Error) {
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		respondCampaignActionError(w, "campaigns.edit_professionals", err)
		return
	}
	tpls, err := a.messaging.ListTemplates(r.Context(), account.ClinicID, "")
	if err != nil {
		respondCampaignActionError(w, "campaigns.edit_templates", err)
		return
	}
	if c.OwnerProfessionalID > 0 && !slices.ContainsFunc(profs, func(p catalog.Professional) bool { return p.ID == c.OwnerProfessionalID }) {
		profs = append(profs, catalog.Professional{ID: c.OwnerProfessionalID, Name: "Responsável atual"})
	}
	if c.TemplateID > 0 && !slices.ContainsFunc(tpls, func(t messaging.Template) bool { return t.ID == c.TemplateID }) {
		tpls = append(tpls, messaging.Template{ID: c.TemplateID, Title: "Modelo atual"})
	}
	v := a.baseClinicView(account)
	v.Campaign = c
	v.CampaignAction = "edit"
	v.CampaignYear = campaignActionYear(r)
	v.CampaignReturn = "/campaigns/" + strconv.FormatInt(c.ID, 10)
	if v.CampaignYear > 0 {
		v.CampaignReturn = campaignListReturn(v.CampaignYear)
	}
	v.Professionals, v.MessageTemplates = profs, tpls
	v.Standalone = r.Header.Get("HX-Request") != "true"
	if issue != nil {
		if !v.Standalone {
			v.Error = publicMessage(issue.Code, issue.Status)
			w.Header().Set("X-Error-Fragment", "1")
			w.Header().Set("X-Error-Code", string(issue.Code))
			renderFragment(w, issue.Status, "campaign-edit-form", v)
			return
		}
		renderError(w, issue, v)
		return
	}
	if !v.Standalone {
		renderFragment(w, http.StatusOK, "campaign-edit-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) campaignDiscard(w http.ResponseWriter, r *http.Request) {
	const op = "campaigns.discard"
	account, ok := a.requireClinicRole(w, r, op, identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
		return
	}
	if err := a.campaigns.DiscardDraft(r.Context(), account.ClinicID, account.AccountID, id); err != nil {
		respondCampaignActionError(w, op, err)
		return
	}
	target := campaignListReturn(campaignActionYear(r))
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (a *app) campaignDelete(w http.ResponseWriter, r *http.Request) {
	const op = "campaigns.delete"
	account, ok := a.requireClinicRole(w, r, op, identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
		return
	}
	if err := a.campaigns.Delete(r.Context(), account.ClinicID, account.AccountID, id); err != nil {
		respondCampaignActionError(w, op, err)
		return
	}
	target := campaignListReturn(campaignActionYear(r))
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func respondCampaignActionError(w http.ResponseWriter, op string, err error) {
	var issue *fault.Error
	if errors.As(err, &issue) {
		respond(w, issue)
		return
	}
	unavailable(w, fault.CodeDatabaseQueryFailed, op, err)
}
