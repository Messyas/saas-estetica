package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

func (a *app) alertsPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	req, err := pagination.ParseRequest(q.Get("limit"), q.Get("sort"), q.Get("after"), q.Get("before"), []string{"recent"})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidForm, "alerts.list", http.StatusBadRequest)
		return
	}
	status := strings.TrimSpace(q.Get("status"))
	if status == "" {
		status = "open"
	}
	var profID int64
	if raw := strings.TrimSpace(q.Get("professional_id")); raw != "" {
		var err error
		profID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || profID < 0 {
			reject(w, fault.CodeInvalidForm, "alerts.list", http.StatusBadRequest)
			return
		}
	}
	page, err := a.alerts.ListPage(r.Context(), a.pager, account.ClinicID, roleScope(account.Roles), alerts.Filter{
		Status:         status,
		RuleKey:        strings.TrimSpace(q.Get("rule_key")),
		ProfessionalID: profID,
		Limit:          req.Limit,
		Dir:            req.Dir,
		Cursor:         req.Cursor,
	})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "alerts.list", err)
		return
	}
	v := a.baseClinicView(account)
	v.Alerts = true
	v.AlertPage = page
	v.AlertStatus = status
	v.AlertRule = strings.TrimSpace(q.Get("rule_key"))
	render(w, http.StatusOK, v)
}

func (a *app) renderAlertsPanelOOB(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, status, rule string, toast string) {
	page, err := a.alerts.ListPage(r.Context(), a.pager, account.ClinicID, roleScope(account.Roles), alerts.Filter{
		Status:  status,
		RuleKey: rule,
		Limit:   pagination.DefaultLimit,
	})
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "alerts.list", err)
		return
	}
	v := a.baseClinicView(account)
	v.Alerts = true
	v.AlertPage = page
	v.AlertStatus = status
	v.AlertRule = rule
	setHXTriggerAfterSwap(w, false, toast, "success")
	renderFragment(w, http.StatusOK, "alerts-panel-oob", v)
}

func (a *app) alertSnooze(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "alerts.snooze", identity.Roles.CanOperate)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "alerts.snooze", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "alerts.snooze", http.StatusBadRequest)
		return
	}
	hours := 24
	if raw := strings.TrimSpace(r.PostForm.Get("hours")); raw != "" {
		if h, err := strconv.Atoi(raw); err == nil && h > 0 && h <= 720 {
			hours = h
		}
	}
	if err := a.alerts.Snooze(r.Context(), account.ClinicID, account.AccountID, id, time.Now().Add(time.Duration(hours)*time.Hour)); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "alerts.snooze", err)
		return
	}
	if isHTMX {
		status := strings.TrimSpace(r.PostForm.Get("filter_status"))
		if status == "" {
			status = "open"
		}
		a.renderAlertsPanelOOB(w, r, account, status, strings.TrimSpace(r.PostForm.Get("filter_rule")), "Alerta adiado por 24h.")
		return
	}
	http.Redirect(w, r, "/alerts", http.StatusSeeOther)
}

func (a *app) alertResolve(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "alerts.resolve", identity.Roles.CanOperate)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "alerts.resolve", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "alerts.resolve", http.StatusBadRequest)
		return
	}
	if err := a.alerts.Resolve(r.Context(), account.ClinicID, account.AccountID, id, r.PostForm.Get("reason")); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "alerts.resolve", err)
		return
	}
	if isHTMX {
		status := strings.TrimSpace(r.PostForm.Get("filter_status"))
		if status == "" {
			status = "open"
		}
		a.renderAlertsPanelOOB(w, r, account, status, strings.TrimSpace(r.PostForm.Get("filter_rule")), "Alerta concluído.")
		return
	}
	http.Redirect(w, r, "/alerts", http.StatusSeeOther)
}

func (a *app) notificationsPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "notifications.view", identity.Roles.CanOperate)
	if !ok {
		return
	}
	rules, err := a.messaging.ListNotificationRules(r.Context(), account.ClinicID)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "notifications.rules", err)
		return
	}
	jobs, err := a.messaging.ListOutbox(r.Context(), account.ClinicID, 50)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "notifications.outbox", err)
		return
	}
	tpls, err := a.messaging.ListTemplates(r.Context(), account.ClinicID, messaging.ChannelEmail)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "notifications.templates", err)
		return
	}
	v := a.baseClinicView(account)
	v.Notifications = true
	v.NotificationRules = rules
	v.OutboxJobs = jobs
	v.MessageTemplates = tpls
	render(w, http.StatusOK, v)
}

func (a *app) notificationRuleNewPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "notifications.rule_new", identity.Roles.CanOperate)
	if !ok {
		return
	}
	tpls, err := a.messaging.ListTemplates(r.Context(), account.ClinicID, messaging.ChannelEmail)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "notifications.templates", err)
		return
	}
	v := a.baseClinicView(account)
	v.NotificationRuleNew = true
	v.MessageTemplates = tpls
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "notification-rule-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) notificationRuleUpsert(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "notifications.rule", identity.Roles.CanOperate)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "notifications.rule", http.StatusBadRequest)
		return
	}
	lead, err := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("lead_minutes")))
	if err != nil || lead < 0 {
		reject(w, fault.CodeInvalidForm, "notifications.rule", http.StatusBadRequest)
		return
	}
	quota, err := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("daily_quota")))
	if err != nil || quota < 0 {
		reject(w, fault.CodeInvalidForm, "notifications.rule", http.StatusBadRequest)
		return
	}
	var tplID int64
	if raw := strings.TrimSpace(r.PostForm.Get("template_id")); raw != "" {
		tplID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || tplID < 0 {
			reject(w, fault.CodeInvalidForm, "notifications.rule", http.StatusBadRequest)
			return
		}
	}
	if err := a.messaging.UpsertNotificationRule(r.Context(), account.ClinicID, messaging.NotificationRule{
		TriggerKind: strings.TrimSpace(r.PostForm.Get("trigger_kind")),
		LeadMinutes: lead,
		TemplateID:  tplID,
		Enabled:     r.PostForm.Get("enabled") == "on",
		DailyQuota:  quota,
	}); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "notifications.rule", err)
		return
	}
	http.Redirect(w, r, "/notifications", http.StatusSeeOther)
}

func (a *app) outboxResolveUnknown(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "outbox.resolve_unknown", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "outbox.resolve_unknown", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "outbox.resolve_unknown", http.StatusBadRequest)
		return
	}
	if err := a.messaging.ResolveUnknown(r.Context(), account.ClinicID, account.AccountID, id, strings.TrimSpace(r.PostForm.Get("resolution"))); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "outbox.resolve_unknown", err)
		return
	}
	http.Redirect(w, r, "/notifications", http.StatusSeeOther)
}
