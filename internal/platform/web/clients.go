package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/clients"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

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
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "clients.search", http.StatusBadRequest)
		return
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
	a.renderClientsPage(w, r, account, filter, true, http.StatusOK, "", nil)
}

func (a *app) clientsCreate(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "clients.create", identity.Roles.CanOperate)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "clients.create", http.StatusBadRequest)
		return
	}
	in, err := parseClientForm(r)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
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
			a.renderClientsPage(w, r, account, clients.TrackingFilter{Status: "active", Sort: "recent", Limit: pagination.DefaultLimit}, false, fe.Status, "", fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.create", err)
		return
	}
	detail, err := a.clients.GetDetail(r.Context(), account.ClinicID, id)
	if err == nil {
		dups, dupErr := a.clients.FindPotentialDuplicates(r.Context(), account.ClinicID, detail.PhoneE164, detail.Email, id)
		if dupErr == nil && len(dups) > 0 {
			profs, _ := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
			v := a.baseClinicView(account)
			v.ClientDetail = true
			v.Client = detail
			v.Duplicates = dups
			v.Professionals = profs
			v.Notice = "Possível duplicidade detectada com outro cadastro desta clínica. Nenhuma mesclagem automática foi feita."
			render(w, http.StatusOK, v)
			return
		}
	}
	http.Redirect(w, r, "/clients", http.StatusSeeOther)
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
	detail, err := a.clients.GetDetail(r.Context(), account.ClinicID, id)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.detail", err)
		return
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.list_professionals", err)
		return
	}
	dups, _ := a.clients.FindPotentialDuplicates(r.Context(), account.ClinicID, detail.PhoneE164, detail.Email, id)
	loc := dashboard.LoadLocation(account.Timezone)
	var apRows []AgendaRow
	if aps, apErr := a.appointments.ListByClient(r.Context(), account.ClinicID, id, 10); apErr == nil {
		for _, ap := range aps {
			apRows = append(apRows, AgendaRow{
				ID:               ap.ID,
				DateLabel:        ap.StartAt.In(loc).Format("02/01/2006"),
				TimeLabel:        ap.StartAt.In(loc).Format("15:04") + "–" + ap.EndAt.In(loc).Format("15:04"),
				ClientName:       ap.ClientName,
				ServiceName:      ap.ServiceName,
				ProfessionalName: ap.ProfessionalName,
				Status:           ap.Status,
			})
		}
	}
	v := a.baseClinicView(account)
	v.ClientDetail = true
	v.Client = detail
	v.Professionals = profs
	v.Duplicates = dups
	v.ClientAppointments = apRows
	if account.Roles.CanAccessFinance() {
		if sales, sErr := a.billing.ListByClient(r.Context(), account.ClinicID, id, 10); sErr == nil {
			v.ClientSales = sales
		}
	}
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
	account, ok := a.requireClinicRole(w, r, "clients.edit", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "clients.edit", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "clients.edit", http.StatusBadRequest)
		return
	}
	in, err := parseClientForm(r)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidForm, "clients.edit", http.StatusBadRequest)
		return
	}
	if err := a.clients.Update(r.Context(), account.ClinicID, account.AccountID, id, in); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.edit", err)
		return
	}
	http.Redirect(w, r, "/clients/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

func (a *app) clientToggleActive(w http.ResponseWriter, r *http.Request, active bool) {
	account, ok := a.requireClinicRole(w, r, "clients.toggle_active", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "clients.toggle_active", http.StatusBadRequest)
		return
	}
	if err := a.clients.SetActive(r.Context(), account.ClinicID, account.AccountID, id, active); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.toggle_active", err)
		return
	}
	http.Redirect(w, r, "/clients", http.StatusSeeOther)
}

func (a *app) clientArchive(w http.ResponseWriter, r *http.Request) {
	a.clientToggleActive(w, r, false)
}

func (a *app) clientRestore(w http.ResponseWriter, r *http.Request) {
	a.clientToggleActive(w, r, true)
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
	_, _ = w.Write([]byte(buf.String()))
}
