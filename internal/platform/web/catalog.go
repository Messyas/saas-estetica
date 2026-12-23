package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"estetica/internal/catalog"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

func (a *app) buildCatalogView(r *http.Request, account identity.AccountSummary) (view, error) {
	v := a.baseClinicView(account)
	v.Catalog = true
	v.CatalogShowItems = strings.HasPrefix(r.URL.Path, "/catalog/items")
	v.CatalogArchived = r.URL.Query().Get("status") == "archived"
	var err error
	if v.CatalogShowItems {
		if v.CatalogArchived {
			v.CatalogItems, err = a.catalog.ListArchivedItems(r.Context(), account.ClinicID)
		} else {
			v.CatalogItems, err = a.catalog.ListItems(r.Context(), account.ClinicID, true)
		}
	} else if v.CatalogArchived {
		v.Professionals, err = a.catalog.ListArchivedProfessionals(r.Context(), account.ClinicID)
	} else {
		v.Professionals, err = a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	}
	return v, err
}

func (a *app) catalogView(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, status int, issue *fault.Error) {
	v, err := a.buildCatalogView(r, account)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "catalog.list", err)
		return
	}
	if issue != nil {
		renderError(w, issue, v)
		return
	}
	render(w, status, v)
}

func (a *app) catalogPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	a.catalogView(w, r, account, http.StatusOK, nil)
}

func (a *app) catalogProfessionalNewPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "catalog.new_professional", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	v := a.baseClinicView(account)
	v.CatalogProfNew = true
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "catalog-professional-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) catalogItemNewPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "catalog.new_item", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	v := a.baseClinicView(account)
	v.CatalogItemNew = true
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "catalog-item-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) catalogCreateProfessional(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "catalog.create_professional", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "catalog.create_professional", http.StatusBadRequest)
		return
	}
	if _, err := a.catalog.CreateProfessional(r.Context(), account.ClinicID, account.AccountID, r.PostForm.Get("name"), 0); err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			if issue.Status >= 500 {
				respond(w, issue)
				return
			}
			a.catalogView(w, r, account, issue.Status, issue)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "catalog.create_professional", err)
		return
	}
	http.Redirect(w, r, "/catalog/professionals", http.StatusSeeOther)
}

func (a *app) catalogToggleProfessional(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "catalog.toggle_professional", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "catalog.toggle_professional", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "catalog.toggle_professional", http.StatusBadRequest)
		return
	}
	active := r.PostForm.Get("active") == "true"
	if err := a.catalog.SetProfessionalActive(r.Context(), account.ClinicID, account.AccountID, id, active); err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			if issue.Status >= 500 {
				respond(w, issue)
				return
			}
			a.catalogView(w, r, account, issue.Status, issue)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "catalog.toggle_professional", err)
		return
	}
	a.catalogActiveDone(w, r, account, "/catalog/professionals", "Profissional", active)
}

func (a *app) catalogCreateItem(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "catalog.create_item", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "catalog.create_item", http.StatusBadRequest)
		return
	}
	cents, err := catalog.ParseMoneyBRL(r.PostForm.Get("price"))
	if err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			a.catalogView(w, r, account, issue.Status, issue)
			return
		}
		reject(w, fault.CodeInvalidMoney, "catalog.create_item", http.StatusBadRequest)
		return
	}
	duration := 0
	if raw := r.PostForm.Get("duration_minutes"); raw != "" {
		duration, err = strconv.Atoi(raw)
		if err != nil {
			a.catalogView(w, r, account, http.StatusBadRequest, fault.New(fault.CodeInvalidCatalogItem, "catalog.create_item", http.StatusBadRequest, err))
			return
		}
	}
	sessions := 0
	if raw := r.PostForm.Get("session_count"); raw != "" {
		sessions, err = strconv.Atoi(raw)
		if err != nil {
			a.catalogView(w, r, account, http.StatusBadRequest, fault.New(fault.CodeInvalidCatalogItem, "catalog.create_item", http.StatusBadRequest, err))
			return
		}
	}
	in := catalog.ItemInput{
		Kind:            r.PostForm.Get("kind"),
		Name:            r.PostForm.Get("name"),
		PriceCents:      cents,
		DurationMinutes: duration,
		SessionCount:    sessions,
	}
	if _, err := a.catalog.CreateItem(r.Context(), account.ClinicID, account.AccountID, in); err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			if issue.Status >= 500 {
				respond(w, issue)
				return
			}
			a.catalogView(w, r, account, issue.Status, issue)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "catalog.create_item", err)
		return
	}
	http.Redirect(w, r, "/catalog/items", http.StatusSeeOther)
}

func (a *app) catalogToggleItem(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "catalog.toggle_item", identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "catalog.toggle_item", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "catalog.toggle_item", http.StatusBadRequest)
		return
	}
	active := r.PostForm.Get("active") == "true"
	if err := a.catalog.SetItemActive(r.Context(), account.ClinicID, account.AccountID, id, active); err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) {
			if issue.Status >= 500 {
				respond(w, issue)
				return
			}
			a.catalogView(w, r, account, issue.Status, issue)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "catalog.toggle_item", err)
		return
	}
	a.catalogActiveDone(w, r, account, "/catalog/items", "Item", active)
}
