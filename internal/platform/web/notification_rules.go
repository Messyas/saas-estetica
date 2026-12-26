package web

import (
	"errors"
	"net/http"
	"strconv"

	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/platform/fault"
)

func (a *app) notificationRuleRecord(w http.ResponseWriter, r *http.Request) {
	const op = "notifications.rule_record"
	account, ok := a.requireClinicRole(w, r, op, identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
		return
	}
	if action := r.PathValue("action"); action == "enable" || action == "disable" {
		if err := a.messaging.SetNotificationRuleEnabled(r.Context(), account.ClinicID, id, action == "enable"); err != nil {
			respondNotificationRuleError(w, err)
			return
		}
		a.notificationRuleSaved(w, r, account.ClinicID, false, action == "enable")
		return
	}
	if r.Method == http.MethodPost && r.PathValue("action") != "edit" {
		reject(w, fault.CodeResourceNotFound, op, http.StatusNotFound)
		return
	}

	// Trigger kinds are bounded by the database and unique per clinic.
	rules, err := a.messaging.ListNotificationRules(r.Context(), account.ClinicID)
	if err != nil {
		respondNotificationRuleError(w, err)
		return
	}
	var rule messaging.NotificationRule
	for _, candidate := range rules {
		if candidate.ID == id {
			rule = candidate
			break
		}
	}
	if rule.ID == 0 {
		reject(w, fault.CodeResourceNotFound, op, http.StatusNotFound)
		return
	}
	v := a.baseClinicView(account)
	v.NotificationRuleNew = true
	if r.Method == http.MethodGet {
		v.NotificationRuleForm = rule
		a.renderNotificationRuleEditor(w, r, v, nil)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
		return
	}
	draft := rule
	var errLead, errQuota, errTemplate error
	draft.LeadMinutes, errLead = strconv.Atoi(r.PostForm.Get("lead_minutes"))
	draft.DailyQuota, errQuota = strconv.Atoi(r.PostForm.Get("daily_quota"))
	if raw := r.PostForm.Get("template_id"); raw != "" {
		draft.TemplateID, errTemplate = strconv.ParseInt(raw, 10, 64)
	}
	v.NotificationRuleForm = draft
	if errLead != nil || errQuota != nil || errTemplate != nil ||
		draft.LeadMinutes < 0 || draft.LeadMinutes > 259200 || draft.DailyQuota < 0 || draft.DailyQuota > 10000 || draft.TemplateID < 0 {
		a.renderNotificationRuleEditor(w, r, v, fault.New(fault.CodeInvalidForm, op, 400, nil))
		return
	}
	if draft.TemplateID > 0 && draft.TemplateID != rule.TemplateID {
		template, err := a.messaging.GetTemplate(r.Context(), account.ClinicID, draft.TemplateID)
		if err != nil {
			respondNotificationRuleError(w, err)
			return
		}
		if template.Channel != messaging.ChannelEmail {
			reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
			return
		}
	}
	if err := a.messaging.UpdateNotificationRule(r.Context(), account.ClinicID, draft); err != nil {
		respondNotificationRuleError(w, err)
		return
	}
	a.notificationRuleSaved(w, r, account.ClinicID, true, false)
}

func (a *app) renderNotificationRuleEditor(w http.ResponseWriter, r *http.Request, v view, issue *fault.Error) {
	templates, err := a.messaging.ListTemplates(r.Context(), v.ClinicID, messaging.ChannelEmail)
	if err != nil {
		respondNotificationRuleError(w, err)
		return
	}
	v.MessageTemplates = templates
	id := v.NotificationRuleForm.TemplateID
	v.NotificationCurrentTemplateMissing = id > 0
	for _, template := range templates {
		if template.ID == id {
			v.NotificationCurrentTemplateMissing = false
			break
		}
	}
	status := http.StatusOK
	if issue != nil {
		status = issue.Status
		v.Error = "Confira a antecedência, o limite diário e o modelo de e-mail."
		w.Header().Set("X-Error-Code", string(issue.Code))
		w.Header().Set("X-Error-Fragment", "1")
	}
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, status, "notification-rule-form", v)
		return
	}
	render(w, status, v)
}

func (a *app) notificationRuleSaved(w http.ResponseWriter, r *http.Request, clinicID int64, edited, enabled bool) {
	if r.Header.Get("HX-Request") != "true" {
		http.Redirect(w, r, "/notifications", http.StatusSeeOther)
		return
	}
	rules, err := a.messaging.ListNotificationRules(r.Context(), clinicID)
	if err != nil {
		respondNotificationRuleError(w, err)
		return
	}
	message := "Regra desativada."
	if edited {
		message = "Alterações salvas."
	} else if enabled {
		message = "Regra reativada."
	}
	w.Header().Set("HX-Retarget", "#notification-rules")
	w.Header().Set("HX-Reswap", "outerHTML")
	setHXTriggerAfterSwap(w, edited, message, "success")
	renderFragment(w, http.StatusOK, "notification-rules", view{NotificationRules: rules})
}

func respondNotificationRuleError(w http.ResponseWriter, err error) {
	var issue *fault.Error
	if errors.As(err, &issue) {
		respond(w, issue)
		return
	}
	unavailable(w, fault.CodeDatabaseQueryFailed, "notifications.rule_record", err)
}
