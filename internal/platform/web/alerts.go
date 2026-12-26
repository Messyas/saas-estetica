package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/alerts"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

type systemAlertRule struct {
	Key         string
	Name        string
	Description string
}

// systemAlertRules describes the conditions implemented by the alert workers.
func systemAlertRules() []systemAlertRule {
	return []systemAlertRule{
		{alerts.RuleReturnDue, "Retorno previsto", "Cliente ativo com data de retorno prevista para hoje ou anterior."},
		{alerts.RuleNoShow, "Falta ao atendimento", "Agendamento marcado como falta nos últimos sete dias."},
		{alerts.RuleNoBuyMonth, "Clientes sem compra no mês", "Agrupa clientes ativos sem venda confirmada de valor líquido positivo no mês atual."},
		{alerts.RulePaymentOverdue, "Parcela vencida", "Parcela de venda confirmada com vencimento anterior a hoje e saldo em aberto."},
		{alerts.RuleCampaignTaskOpen, "Tarefas de campanha abertas", "Agrupa tarefas de campanha pendentes ou abertas pelo destinatário."},
		{alerts.RuleMissingEmail, "E-mail não cadastrado", "O envio não pode ser realizado porque o destinatário não tem e-mail cadastrado."},
		{alerts.RuleEmailFailed, "Falha no e-mail", "O envio falhou ou a cota diária de e-mails foi atingida."},
		{alerts.RuleEmailUnknown, "Entrega de e-mail incerta", "Não foi possível confirmar se o servidor de e-mail aceitou o envio."},
		{alerts.RuleSupplyLowStock, "Estoque abaixo do mínimo", "Insumo ativo com quantidade válida igual ou abaixo do mínimo configurado."},
		{alerts.RuleSupplyExpiring, "Validade de lote próxima", "Lote com saldo positivo vencido ou com vencimento nos próximos 30 dias."},
	}
}

func safeAlertStatus(raw string) string {
	switch strings.TrimSpace(raw) {
	case alerts.StatusOpen, alerts.StatusSnoozed, alerts.StatusResolved:
		return strings.TrimSpace(raw)
	default:
		return alerts.StatusOpen
	}
}

// alertTypeLabel maps internal rule keys to concise, user-facing pt-BR alert types.
func alertTypeLabel(ruleKey string) string {
	switch ruleKey {
	case alerts.RuleReturnDue:
		return "Retorno"
	case alerts.RuleNoShow:
		return "Falta"
	case alerts.RuleNoBuyMonth:
		return "Sem compra"
	case alerts.RulePaymentOverdue:
		return "Cobrança"
	case alerts.RuleCampaignTaskOpen:
		return "Campanha"
	case alerts.RuleMissingEmail, alerts.RuleEmailFailed, alerts.RuleEmailUnknown:
		return "E-mail"
	case alerts.RuleSupplyLowStock, alerts.RuleSupplyExpiring:
		return "Estoque"
	default:
		return "Operacional"
	}
}

func alertStatusLabel(status string) string {
	switch status {
	case alerts.StatusOpen:
		return "Aberto"
	case alerts.StatusSnoozed:
		return "Adiado"
	case alerts.StatusResolved:
		return "Resolvido"
	default:
		return "Indisponível"
	}
}

func alertActionHref(al alerts.Alert) string {
	switch al.EntityType {
	case "client":
		if al.EntityID > 0 {
			return "/clients/" + strconv.FormatInt(al.EntityID, 10)
		}
		return "/clients"
	case "appointment":
		if al.EntityID > 0 {
			return "/appointments/" + strconv.FormatInt(al.EntityID, 10)
		}
		return "/"
	case "month":
		return "/clients?activity=no_buy"
	case "campaign_tasks":
		return "/campaigns"
	case "installment":
		return "/billing"
	case "email_outbox", "notification_rule":
		return "/notifications"
	case "supply_item", "supply_lot":
		return "/catalog/supplies"
	default:
		return ""
	}
}

func alertActionLabel(al alerts.Alert) string {
	switch al.EntityType {
	case "client":
		if al.EntityID > 0 {
			return "Abrir ficha"
		}
		return "Ver clientes"
	case "appointment":
		if al.EntityID > 0 {
			return "Abrir horário"
		}
		return "Ver agenda"
	case "month":
		return "Ver clientes"
	case "campaign_tasks":
		return "Ver campanhas"
	case "installment":
		return "Ver financeiro"
	case "email_outbox":
		return "Ver fila"
	case "notification_rule":
		return "Ver regras"
	case "supply_item", "supply_lot":
		return "Ver estoque"
	default:
		return ""
	}
}

func alertMeta(tz string, al alerts.Alert) string {
	loc := dashboard.LoadLocation(tz)
	switch {
	case al.Status == alerts.StatusSnoozed && al.SnoozedUntil != nil:
		return "Adiado até " + al.SnoozedUntil.In(loc).Format("02/01 15:04")
	case al.Status == alerts.StatusResolved && al.ResolvedAt != nil:
		return "Concluído em " + al.ResolvedAt.In(loc).Format("02/01/2006")
	case al.DueAt != nil:
		return "Prazo: " + al.DueAt.In(loc).Format("02/01/2006")
	case !al.CreatedAt.IsZero():
		return "Registrado em " + al.CreatedAt.In(loc).Format("02/01/2006")
	default:
		return ""
	}
}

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
	v.AlertTimezone = account.Timezone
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
	v.AlertTimezone = account.Timezone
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
	status := safeAlertStatus(r.PostForm.Get("filter_status"))
	if isHTMX {
		a.renderAlertsPanelOOB(w, r, account, status, strings.TrimSpace(r.PostForm.Get("filter_rule")), "Alerta adiado por 24h.")
		return
	}
	http.Redirect(w, r, "/alerts?status="+status, http.StatusSeeOther)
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
	status := safeAlertStatus(r.PostForm.Get("filter_status"))
	if isHTMX {
		a.renderAlertsPanelOOB(w, r, account, status, strings.TrimSpace(r.PostForm.Get("filter_rule")), "Alerta concluído.")
		return
	}
	http.Redirect(w, r, "/alerts?status="+status, http.StatusSeeOther)
}

func (a *app) alertDelete(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "alerts.delete", identity.Roles.CanOperate)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "alerts.delete", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "alerts.delete", http.StatusBadRequest)
		return
	}
	if err := a.alerts.Delete(r.Context(), account.ClinicID, account.AccountID, id); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "alerts.delete", err)
		return
	}
	status := safeAlertStatus(r.PostForm.Get("filter_status"))
	if isHTMX {
		a.renderAlertsPanelOOB(w, r, account, status, strings.TrimSpace(r.PostForm.Get("filter_rule")), "Alerta excluído.")
		return
	}
	http.Redirect(w, r, "/alerts?status="+status, http.StatusSeeOther)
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
	if pc, pErr := a.appointments.GetPostCareSettings(r.Context(), account.ClinicID); pErr == nil {
		v.PostCareSettings = pc
	}
	if tasks, tErr := a.appointments.ListPendingPostCareTasks(r.Context(), account.ClinicID, 25); tErr == nil {
		v.PostCareTasks = a.buildPostCareTaskViews(tasks, account.Timezone)
	}
	if r.URL.Query().Get("postcare_saved") == "1" {
		v.Notice = "Configurações de pós-procedimento atualizadas."
	}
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
