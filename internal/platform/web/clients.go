package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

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

func (a *app) renderClientsPage(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, filter clients.Filter, usePOST bool, statusCode int, notice string, issue *fault.Error) {
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.list_professionals", err)
		return
	}
	page, err := a.clients.ListPage(r.Context(), a.pager, account.ClinicID, roleScope(account.Roles), filter)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "clients.list", err)
		return
	}
	v := a.baseClinicView(account)
	v.Clients = true
	v.ClientPage = page
	v.ClientFilter = filter
	v.ClientSearchPOST = usePOST
	v.Professionals = profs
	v.Notice = notice
	if issue != nil {
		renderError(w, issue, v)
		return
	}
	render(w, statusCode, v)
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
	statusFilter := q.Get("status")
	if statusFilter == "" {
		statusFilter = "active"
	}
	var profID int64
	if raw := strings.TrimSpace(q.Get("professional_id")); raw != "" {
		profID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || profID < 0 {
			reject(w, fault.CodeInvalidForm, "clients.list", http.StatusBadRequest)
			return
		}
	}
	filter := clients.Filter{
		Status:         statusFilter,
		Sort:           req.Sort,
		Limit:          req.Limit,
		Dir:            req.Dir,
		Cursor:         req.Cursor,
		ProfessionalID: profID,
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
	statusFilter := r.PostForm.Get("status")
	if statusFilter == "" {
		statusFilter = "active"
	}
	var profID int64
	if raw := strings.TrimSpace(r.PostForm.Get("professional_id")); raw != "" {
		profID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || profID < 0 {
			reject(w, fault.CodeInvalidForm, "clients.search", http.StatusBadRequest)
			return
		}
	}
	filter := clients.Filter{
		Status:         statusFilter,
		Sort:           req.Sort,
		Limit:          req.Limit,
		Dir:            req.Dir,
		Cursor:         req.Cursor,
		Query:          r.PostForm.Get("q"),
		ProfessionalID: profID,
	}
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
			a.renderClientsPage(w, r, account, clients.Filter{Status: "active", Sort: "recent", Limit: pagination.DefaultLimit}, false, fe.Status, "", fe)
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
			a.renderClientsPage(w, r, account, clients.Filter{Status: "active", Sort: "recent", Limit: pagination.DefaultLimit}, false, fe.Status, "", fe)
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
	v := a.baseClinicView(account)
	v.ClientDetail = true
	v.Client = detail
	v.Professionals = profs
	v.Duplicates = dups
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
