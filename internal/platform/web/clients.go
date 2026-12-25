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

	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

func (a *app) clientSearchScope(r *http.Request, account identity.AccountSummary) pagination.Scope {
	return pagination.Scope{List: "client-search-history", ClinicID: account.ClinicID, RoleScope: roleScope(account.Roles), FilterHash: fmt.Sprintf("%x", token(r))}
}

func (a *app) encodeClientSearch(r *http.Request, account identity.AccountSummary, query string) (string, error) {
	raw := base64.RawURLEncoding.EncodeToString([]byte(query))
	var parts []string
	for len(raw) > 0 {
		size := min(len(raw), 300)
		part, err := a.pager.Encode(a.clientSearchScope(r, account), pagination.Cursor{Text: raw[:size]})
		if err != nil {
			return "", err
		}
		parts = append(parts, part)
		raw = raw[size:]
	}
	return strings.Join(parts, "."), nil
}

func (a *app) decodeClientSearch(r *http.Request, account identity.AccountSummary, encoded string) (string, error) {
	var result strings.Builder
	for _, part := range strings.Split(encoded, ".") {
		value, err := a.pager.Decode(a.clientSearchScope(r, account), part)
		if err != nil {
			return "", err
		}
		result.WriteString(value.Text)
	}
	raw, err := base64.RawURLEncoding.DecodeString(result.String())
	return string(raw), err
}

type ClientTrackingRowView struct {
	ID               int64
	Name             string
	PhoneE164        string
	Email            string
	Active           bool
	LastVisitLabel   string
	NextApptLabel    string
	CameInMonth      bool
	NoShowInMonth    bool
	BoughtInMonth    bool
	PurchasedCents   int64
	OpenBalanceCents int64
	OverdueCents     int64
	UpcomingCents    int64
	LastContactLabel string
}

func roleScope(r identity.Roles) string {
	switch {
	case r.Owner:
		return "owner"
	case r.Operator:
		return "operator"
	case r.Finance:
		return "finance"
	default:
		return "none"
	}
}

func parseClientForm(r *http.Request) (clients.Input, error) {
	var profID int64
	if raw := strings.TrimSpace(r.PostForm.Get("owner_professional_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 0 {
			return clients.Input{}, fault.New(fault.CodeInvalidForm, "clients.parse_form", http.StatusBadRequest, err)
		}
		profID = id
	}
	return clients.Input{
		Name:                r.PostForm.Get("name"),
		Phone:               r.PostForm.Get("phone"),
		Email:               r.PostForm.Get("email"),
		PreferredChannel:    r.PostForm.Get("preferred_channel"),
		MarketingConsent:    r.PostForm.Get("marketing_consent") == "on",
		MarketingOptOut:     r.PostForm.Get("marketing_opt_out") == "on",
		OwnerProfessionalID: profID,
		ReturnDueOn:         r.PostForm.Get("return_due_on"),
		Notes:               r.PostForm.Get("notes"),
	}, nil
}

func formatOptionalTime(t *time.Time, loc *time.Location) string {
	if t == nil {
		return "—"
	}
	return t.In(loc).Format("02/01/2006 15:04")
}

func toTrackingRows(items []clients.TrackingRow, tz string) []ClientTrackingRowView {
	loc := dashboard.LoadLocation(tz)
	out := make([]ClientTrackingRowView, 0, len(items))
	for _, r := range items {
		out = append(out, ClientTrackingRowView{
			ID:               r.ID,
			Name:             r.Name,
			PhoneE164:        r.PhoneE164,
			Email:            r.Email,
			Active:           r.Active,
			LastVisitLabel:   formatOptionalTime(r.LastVisitAt, loc),
			NextApptLabel:    formatOptionalTime(r.NextAppointmentAt, loc),
			CameInMonth:      r.CameInMonth,
			NoShowInMonth:    r.NoShowInMonth,
			BoughtInMonth:    r.BoughtInMonth,
			PurchasedCents:   r.PurchasedCents,
			OpenBalanceCents: r.OpenBalanceCents,
			OverdueCents:     r.OverdueCents,
			UpcomingCents:    r.UpcomingCents,
			LastContactLabel: formatOptionalTime(r.LastContactAt, loc),
		})
	}
	return out
}

func (a *app) renderClientsPage(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, filter clients.TrackingFilter, usePOST bool, statusCode int, notice string, issue *fault.Error) {
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.list_professionals", err)
		return
	}
	includeFinance := account.Roles.CanAccessFinance()
	page, err := a.clients.TrackMonth(r.Context(), a.pager, account.ClinicID, account.Timezone, roleScope(account.Roles), time.Now(), includeFinance, filter)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.list", err)
		return
	}
	filter.Month = page.Month
	if filter.Status == "" {
		filter.Status = "active"
	}
	v := a.baseClinicView(account)
	v.Clients = true
	v.ClientTracking = page
	v.ClientTrackingFilter = filter
	v.ClientTrackingRows = toTrackingRows(page.Items, account.Timezone)
	v.ClientSearchPOST = usePOST
	v.Professionals = profs
	v.Notice = notice
	if issue != nil {
		renderError(w, issue, v)
		return
	}
	render(w, statusCode, v)
}

func parseTrackingFilter(get func(string) string, req pagination.Request) (clients.TrackingFilter, error) {
	statusFilter := get("status")
	if statusFilter == "" {
		statusFilter = "active"
	}
	var profID int64
	if raw := strings.TrimSpace(get("professional_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 0 {
			return clients.TrackingFilter{}, fault.New(fault.CodeInvalidForm, "clients.list", http.StatusBadRequest, err)
		}
		profID = id
	}
	return clients.TrackingFilter{
		Month:          strings.TrimSpace(get("month")),
		Status:         statusFilter,
		Sort:           req.Sort,
		Limit:          req.Limit,
		Dir:            req.Dir,
		Cursor:         req.Cursor,
		ProfessionalID: profID,
		Activity:       strings.TrimSpace(get("activity")),
		Overdue:        strings.TrimSpace(get("overdue")),
		Contact:        strings.TrimSpace(get("contact")),
	}, nil
}

func (a *app) clientsList(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	req, err := pagination.ParseRequest(q.Get("limit"), q.Get("sort"), q.Get("after"), q.Get("before"), clients.AllowedSorts())
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidForm, "clients.list", http.StatusBadRequest)
		return
	}
	filter, err := parseTrackingFilter(q.Get, req)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidForm, "clients.list", http.StatusBadRequest)
		return
	}
	a.renderClientsPage(w, r, account, filter, false, http.StatusOK, "", nil)
}

func (a *app) clientsSearch(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "clients.search", http.StatusBadRequest)
		return
	}
	restoring := r.PostForm.Get("history_id") != ""
	if restoring {
		query, decodeErr := a.decodeClientSearch(r, account, r.PostForm.Get("history_id"))
		if decodeErr != nil {
			reject(w, fault.CodeInvalidForm, "clients.search_history", http.StatusBadRequest)
			return
		}
		r.PostForm.Set("q", query)
	}
	req, err := pagination.ParseRequest(r.PostForm.Get("limit"), r.PostForm.Get("sort"), r.PostForm.Get("after"), r.PostForm.Get("before"), clients.AllowedSorts())
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidForm, "clients.search", http.StatusBadRequest)
		return
	}
	filter, err := parseTrackingFilter(r.PostForm.Get, req)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidForm, "clients.search", http.StatusBadRequest)
		return
	}
	filter.Query = r.PostForm.Get("q")
	if !restoring && filter.Query != "" && r.Header.Get("HX-Request") == "true" {
		id, err := a.encodeClientSearch(r, account, filter.Query)
		if err != nil {
			unavailable(w, fault.CodeInvalidCursor, "clients.search_history", err)
			return
		}
		w.Header().Set("X-Client-Search-History", id)
	}
	a.renderClientsPage(w, r, account, filter, true, http.StatusOK, "", nil)
}

func (a *app) clientNewPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "clients.new", identity.Roles.CanOperate)
	if !ok {
		return
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.list_professionals", err)
		return
	}
	v := a.baseClinicView(account)
	v.ClientNew = true
	v.Professionals = profs
	v.ClientForm = clients.Input{PreferredChannel: "whatsapp"}
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "client-create-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) buildClientTrackingView(r *http.Request, account identity.AccountSummary, filter clients.TrackingFilter) (view, error) {
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		return view{}, err
	}
	includeFinance := account.Roles.CanAccessFinance()
	page, err := a.clients.TrackMonth(r.Context(), a.pager, account.ClinicID, account.Timezone, roleScope(account.Roles), time.Now(), includeFinance, filter)
	if err != nil {
		return view{}, err
	}
	filter.Month = page.Month
	if filter.Status == "" {
		filter.Status = "active"
	}
	v := a.baseClinicView(account)
	v.Clients = true
	v.ClientTracking = page
	v.ClientTrackingFilter = filter
	v.ClientTrackingRows = toTrackingRows(page.Items, account.Timezone)
	v.ClientSearchPOST = filter.Query != ""
	v.Professionals = profs
	return v, nil
}

func parseClientFiltersFromPostForm(r *http.Request) clients.TrackingFilter {
	status := strings.TrimSpace(r.PostForm.Get("status"))
	if status == "" {
		status = "active"
	}
	limit := pagination.DefaultLimit
	if raw := strings.TrimSpace(r.PostForm.Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && (n == 25 || n == 50 || n == 100) {
			limit = n
		}
	}
	var profID int64
	if raw := strings.TrimSpace(r.PostForm.Get("professional_id")); raw != "" {
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n > 0 {
			profID = n
		}
	}
	sortKey := strings.TrimSpace(r.PostForm.Get("sort"))
	if sortKey != "name" {
		sortKey = "recent"
	}
	return clients.TrackingFilter{
		Query:          strings.TrimSpace(r.PostForm.Get("q")),
		Month:          strings.TrimSpace(r.PostForm.Get("month")),
		Status:         status,
		Sort:           sortKey,
		Limit:          limit,
		ProfessionalID: profID,
		Activity:       strings.TrimSpace(r.PostForm.Get("activity")),
		Overdue:        strings.TrimSpace(r.PostForm.Get("overdue")),
		Contact:        strings.TrimSpace(r.PostForm.Get("contact")),
	}
}

func (a *app) renderClientCreateFormError(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, in clients.Input, issue *fault.Error) {
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.list_professionals", err)
		return
	}
	v := a.baseClinicView(account)
	v.ClientForm = in
	v.Professionals = profs
	msg := publicMessage(issue.Code, issue.Status)
	v.Error = msg
	if issue.Code == fault.CodeInvalidForm || issue.Code == fault.CodeNameRequired {
		v.ClientNameError = msg
	}
	w.Header().Set("HX-Retarget", "#modal-dialog [data-dialog-body]")
	w.Header().Set("HX-Reswap", "innerHTML")
	w.Header().Set("X-Error-Code", string(issue.Code))
	w.Header().Set("X-Error-Fragment", "1")
	renderFragment(w, issue.Status, "client-create-form", v)
}

func (a *app) clientsCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "clients.create", identity.Roles.CanOperate)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "clients.create", http.StatusBadRequest)
		return
	}
	in, err := parseClientForm(r)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX {
				a.renderClientCreateFormError(w, r, account, in, fe)
				return
			}
			a.renderClientsPage(w, r, account, clients.TrackingFilter{Status: "active", Sort: "recent", Limit: pagination.DefaultLimit}, false, fe.Status, "", fe)
			return
		}
		reject(w, fault.CodeInvalidForm, "clients.create", http.StatusBadRequest)
		return
	}
	id, err := a.clients.Create(r.Context(), account.ClinicID, account.AccountID, in)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if fe.Status >= 500 {
				respond(w, fe)
				return
			}
			if isHTMX {
				a.renderClientCreateFormError(w, r, account, in, fe)
				return
			}
			a.renderClientsPage(w, r, account, clients.TrackingFilter{Status: "active", Sort: "recent", Limit: pagination.DefaultLimit}, false, fe.Status, "", fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.create", err)
		return
	}
	detail, detailErr := a.clients.GetDetail(r.Context(), account.ClinicID, id)
	var dupCount int
	if detailErr == nil {
		dups, dupErr := a.clients.FindPotentialDuplicates(r.Context(), account.ClinicID, detail.PhoneE164, detail.Email, id)
		if dupErr == nil {
			dupCount = len(dups)
			if !isHTMX && dupCount > 0 {
				v, err := a.buildClientDetailView(r, account, id)
				if err != nil {
					unavailable(w, fault.CodeDatabaseQueryFailed, "clients.created_detail", err)
					return
				}
				v.Notice = "Possível duplicidade detectada com outro cadastro desta clínica. Nenhuma mesclagem automática foi feita."
				render(w, http.StatusOK, v)
				return
			}
		}
	}
	if isHTMX {
		filter := parseClientFiltersFromPostForm(r)
		v, err := a.buildClientTrackingView(r, account, filter)
		if err != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "clients.list", err)
			return
		}
		visible := false
		for _, row := range v.ClientTrackingRows {
			if row.ID == id {
				visible = true
				break
			}
		}
		toast := "Cliente cadastrado com sucesso."
		kind := "success"
		if dupCount > 0 {
			toast = "Cliente cadastrado. Possível duplicidade detectada; revise a ficha."
			kind = "info"
		} else if !visible && (filter.Query != "" || filter.Status == "archived" || (filter.Activity != "" && filter.Activity != "all")) {
			toast = "Cliente cadastrado fora dos filtros atuais."
			kind = "info"
		}
		setHXTriggerAfterSwap(w, true, toast, kind)
		renderFragment(w, http.StatusOK, "client-results", v)
		return
	}
	http.Redirect(w, r, "/clients", http.StatusSeeOther)
}

type clientSection struct{ Key, Label string }

func (a *app) buildClientDetailView(r *http.Request, account identity.AccountSummary, id int64) (view, error) {
	section := "profile"
	if r.Method == http.MethodGet {
		section = r.URL.Query().Get("section")
		if section == "" {
			section = "overview"
		}
	}
	ctx := r.Context()
	clinic := account.ClinicID
	v := a.baseClinicView(account)
	v.ClientDetail = true
	v.ClientSection = section
	v.ClientSheet = r.Header.Get("HX-Request") == "true"
	v.CareEnabled = a.care.Enabled(clinic, account.AccountID)
	v.ClientSections = []clientSection{{"overview", "Resumo"}, {"timeline", "Histórico"}, {"profile", "Cadastro"}, {"visits", "Agendamentos"}, {"communication", "Comunicação"}}
	if account.Roles.CanAccessFinance() {
		v.ClientSections = append(v.ClientSections, clientSection{"finance", "Financeiro"}, clientSection{"packages", "Pacotes"})
	} else if section == "finance" || section == "packages" {
		return view{}, fault.New(fault.CodeForbidden, "clients.section", 403, nil)
	}
	var err error
	switch section {
	case "profile":
		v.Client, err = a.clients.GetDetail(ctx, clinic, id)
	case "overview", "communication", "timeline", "visits", "finance", "packages":
		v.Client, err = a.clients.Header(ctx, clinic, id)
	default:
		return view{}, fault.New(fault.CodeInvalidForm, "clients.section", 400, nil)
	}
	if err != nil {
		return view{}, err
	}
	loc := dashboard.LoadLocation(account.Timezone)
	switch section {
	case "timeline":
		v.ClientTimeline, err = a.clientTimeline(r, account, id, loc)
	case "overview":
		now := time.Now().In(loc)
		next, e := a.appointments.NextByClient(ctx, clinic, id, now)
		if e != nil {
			return view{}, e
		}
		if next.ID != 0 {
			local := next.StartAt.In(loc)
			v.NextVisit = AgendaRow{ID: next.ID, DateLabel: local.Format("02/01/2006"), TimeLabel: local.Format("15:04"), ServiceName: next.ServiceName, ProfessionalName: next.ProfessionalName}
		}
		v.ReturnPending = v.Client.Active && v.Client.ReturnDueOn != "" && v.Client.ReturnDueOn <= now.Format(time.DateOnly) && next.ID == 0 && account.Roles.CanOperate()
		if account.Roles.CanAccessFinance() {
			v.ClientOverview, err = a.billing.Overview(ctx, clinic, id, now)
		}
	case "profile":
		if account.Roles.CanOperate() {
			v.Duplicates, err = a.clients.FindPotentialDuplicates(ctx, clinic, v.Client.PhoneE164, v.Client.Email, id)
		}
	case "visits":
		aps, e := a.appointments.ListByClient(ctx, clinic, id, 10)
		if e != nil {
			return view{}, e
		}
		for _, ap := range aps {
			v.ClientAppointments = append(v.ClientAppointments, AgendaRow{
				ID: ap.ID, DateLabel: ap.StartAt.In(loc).Format("02/01/2006"),
				TimeLabel:   ap.StartAt.In(loc).Format("15:04") + "–" + ap.EndAt.In(loc).Format("15:04"),
				ServiceName: ap.ServiceName, ProfessionalName: ap.ProfessionalName, Status: ap.Status,
			})
		}
	case "finance":
		v.ClientSales, err = a.billing.ListByClient(ctx, clinic, id, 10)
	case "packages":
		v.ClientPackages, err = a.billing.RecentPackages(ctx, clinic, id)
	}
	return v, err
}

func (a *app) clientDetailView(w http.ResponseWriter, r *http.Request, fragment bool) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "clients.detail", http.StatusBadRequest)
		return
	}
	v, err := a.buildClientDetailView(r, account, id)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.detail", err)
		return
	}
	v.ClientSheet = fragment
	if fragment {
		renderFragment(w, http.StatusOK, "client-detail-card", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) clientDetailPage(w http.ResponseWriter, r *http.Request) {
	a.clientDetailView(w, r, false)
}

func (a *app) clientDetailFragment(w http.ResponseWriter, r *http.Request) {
	a.clientDetailView(w, r, true)
}

func (a *app) clientEdit(w http.ResponseWriter, r *http.Request) {
	a.clientAction(w, r, "edit")
}

func (a *app) clientArchive(w http.ResponseWriter, r *http.Request) {
	a.clientAction(w, r, "archive")
}

func (a *app) clientRestore(w http.ResponseWriter, r *http.Request) {
	a.clientAction(w, r, "restore")
}

func (a *app) clientAction(w http.ResponseWriter, r *http.Request, action string) {
	op := "clients." + action
	account, ok := a.requireClinicRole(w, r, op, identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
		return
	}
	v := a.baseClinicView(account)
	v.ClientAction = action
	v.Standalone = r.Header.Get("HX-Request") != "true"
	v.ClientReturnURL = "/clients/" + strconv.FormatInt(id, 10)
	if err := a.setClientActionOrigin(r, account, id, &v); err != nil {
		respondClientActionError(w, op, err)
		return
	}
	if action == "edit" {
		v.Client, err = a.clients.GetDetail(r.Context(), account.ClinicID, id)
	} else {
		v.Client, err = a.clients.Header(r.Context(), account.ClinicID, id)
	}
	if err != nil {
		respondClientActionError(w, op, err)
		return
	}
	if r.Method == http.MethodGet {
		d := v.Client
		v.ClientForm = clients.Input{
			Name: d.Name, Phone: d.PhoneE164, Email: d.Email, PreferredChannel: d.PreferredChannel,
			MarketingConsent: d.MarketingConsent, MarketingOptOut: d.MarketingOptOut,
			OwnerProfessionalID: d.OwnerProfessionalID, ReturnDueOn: d.ReturnDueOn, Notes: d.Notes,
		}
		a.renderClientAction(w, r, account, v, nil)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
		return
	}

	message := "Cliente atualizado."
	if action == "edit" {
		v.ClientForm, err = parseClientForm(r)
		if err == nil {
			err = a.clients.Update(r.Context(), account.ClinicID, account.AccountID, id, v.ClientForm)
		}
	} else {
		active := action == "restore"
		err = a.clients.SetActive(r.Context(), account.ClinicID, account.AccountID, id, active)
		message = "Cliente arquivado."
		if active {
			message = "Cliente restaurado."
		}
	}
	if err != nil {
		var issue *fault.Error
		if action == "edit" && errors.As(err, &issue) && (issue.Status == http.StatusBadRequest || issue.Status == http.StatusNotFound) {
			a.renderClientAction(w, r, account, v, issue)
			return
		}
		respondClientActionError(w, op, err)
		return
	}
	if v.Standalone {
		http.Redirect(w, r, v.ClientReturnURL, http.StatusSeeOther)
		return
	}
	if v.ClientFromList {
		list, err := a.buildClientTrackingView(r, account, parseClientFiltersFromPostForm(r))
		if err != nil {
			respondClientActionError(w, "clients.list", err)
			return
		}
		w.Header().Set("HX-Retarget", "#clients-results")
		w.Header().Set("HX-Reswap", "outerHTML")
		setHXTriggerAfterSwap(w, true, message, "success")
		renderFragment(w, http.StatusOK, "client-results", list)
		return
	}
	w.Header().Set("HX-Refresh", "true")
	w.WriteHeader(http.StatusNoContent)
}

func (a *app) setClientActionOrigin(r *http.Request, account identity.AccountSummary, clientID int64, v *view) error {
	q := r.URL.Query()
	origin := make(url.Values)
	if q.Get("from") == "client" {
		origin.Set("from", "client")
		v.ClientReturnURL = "/clients/" + strconv.FormatInt(clientID, 10)
		v.ClientReturnFragment = v.ClientReturnURL + "/detail"
	} else if q.Get("from") == "list" {
		origin.Set("from", "list")
		v.ClientFromList = true
		v.ClientReturnURL = "/clients"
	} else if raw := q.Get("appointment"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return fault.New(fault.CodeInvalidForm, "clients.action_origin", http.StatusBadRequest, err)
		}
		appointment, _, err := a.appointments.GetDetail(r.Context(), account.ClinicID, id)
		if err != nil {
			return err
		}
		if appointment.ClientID != clientID {
			return fault.New(fault.CodeResourceNotFound, "clients.action_origin", http.StatusNotFound, nil)
		}
		origin.Set("appointment", strconv.FormatInt(id, 10))
		v.ClientReturnURL = "/appointments/" + strconv.FormatInt(id, 10)
		if q.Get("from") == "appointment" {
			origin.Set("from", "appointment")
			filter := make(url.Values)
			for _, key := range []string{"view", "date", "professional_id"} {
				if value := q.Get(key); value != "" {
					filter.Set(key, value)
					origin.Set(key, value)
				}
			}
			v.ClientReturnFragment = v.ClientReturnURL + "/detail?" + filter.Encode()
		}
	}
	if len(origin) > 0 {
		v.ClientActionQuery = "?" + origin.Encode()
	}
	return nil
}

func (a *app) renderClientAction(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, v view, issue *fault.Error) {
	if v.ClientAction == "edit" {
		profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
		if err != nil {
			respondClientActionError(w, "clients.list_professionals", err)
			return
		}
		v.Professionals = profs
		if id := v.Client.OwnerProfessionalID; id != 0 {
			found := false
			for _, prof := range profs {
				found = found || prof.ID == id
			}
			if !found {
				v.Professionals = append(profs, catalog.Professional{ID: id, Name: v.Client.OwnerProfessionalName})
			}
		}
	}
	status := http.StatusOK
	if issue != nil {
		status = issue.Status
		v.Error = publicMessage(issue.Code, status)
		if issue.Code == fault.CodeNameRequired {
			v.ClientNameError = v.Error
		}
		w.Header().Set("X-Error-Code", string(issue.Code))
		w.Header().Set("X-Error-Fragment", "1")
	}
	if v.Standalone {
		render(w, status, v)
		return
	}
	renderFragment(w, status, "client-action-form", v)
}

func respondClientActionError(w http.ResponseWriter, op string, err error) {
	var issue *fault.Error
	if errors.As(err, &issue) {
		respond(w, issue)
		return
	}
	unavailable(w, fault.CodeDatabaseQueryFailed, op, err)
}

// clientsLookup serves bounded server-side combobox options (25/page, cursor-paginated)
// so clients beyond position 100 are always discoverable without dumping thousands into HTML.
func (a *app) clientsLookup(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	var rawQ, after, prefix string
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil {
			reject(w, fault.CodeInvalidForm, "clients.lookup", http.StatusBadRequest)
			return
		}
		rawQ = strings.TrimSpace(r.PostForm.Get("q"))
		after = strings.TrimSpace(r.PostForm.Get("after"))
		prefix = strings.TrimSpace(r.PostForm.Get("prefix"))
	} else {
		rawQ = strings.TrimSpace(r.URL.Query().Get("q"))
		after = strings.TrimSpace(r.URL.Query().Get("after"))
		prefix = strings.TrimSpace(r.URL.Query().Get("prefix"))
	}
	if prefix == "" || len(prefix) > 32 {
		prefix = "cb"
	}
	dir := ""
	if after != "" {
		dir = "after"
	}
	page, err := a.clients.ListPage(r.Context(), a.pager, account.ClinicID, roleScope(account.Roles), clients.Filter{
		Query:  rawQ,
		Status: "active",
		Sort:   "name",
		Limit:  pagination.DefaultLimit,
		Dir:    dir,
		Cursor: after,
	})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.lookup", err)
		return
	}
	data := struct {
		Prefix     string
		Items      []clients.Summary
		HasNext    bool
		NextCursor string
	}{
		Prefix:     prefix,
		Items:      page.Items,
		HasNext:    page.HasNext,
		NextCursor: page.NextCursor,
	}
	var buf strings.Builder
	if err := tmpl.ExecuteTemplate(&buf, "combobox-options", data); err != nil {
		unavailable(w, fault.CodeTemplateRenderFailed, "clients.lookup", err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte(buf.String())); err != nil {
		report(w, fault.New(fault.CodeResponseWriteFailed, "clients.lookup", http.StatusServiceUnavailable, err))
	}
}

// clientPickerPage keeps the plain HTML path bounded. Only the search routes
// consume picker filters, never a financial or scheduling mutation.
func (a *app) clientPickerPage(r *http.Request, account identity.AccountSummary) (clients.Page, error) {
	f := clients.Filter{Status: "active", Sort: "name", Limit: pagination.DefaultLimit}
	if r.Method == http.MethodPost && (r.URL.Path == "/appointments/new" || r.URL.Path == "/sales/new") {
		req, err := pagination.ParseRequest("", "name", r.PostForm.Get("client_after"), r.PostForm.Get("client_before"), []string{"name"})
		if err != nil {
			return clients.Page{}, err
		}
		f.Query = strings.TrimSpace(r.PostForm.Get("client_search"))
		f.Dir, f.Cursor = req.Dir, req.Cursor
	}
	return a.clients.ListPage(r.Context(), a.pager, account.ClinicID, roleScope(account.Roles), f)
}
