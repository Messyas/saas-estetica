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

type catalogMutationView struct {
	ID         int64
	Collection string
	Action     string
	Title      string
	RecordName string
	Kind       string
	Name       string
	Price      string
	Duration   string
	Sessions   string
}

func (a *app) catalogRecord(w http.ResponseWriter, r *http.Request) {
	const op = "catalog.record"
	account, ok := a.requireClinicRole(w, r, op, identity.Roles.CanManageTeam)
	if !ok {
		return
	}
	collection := r.PathValue("collection")
	items := collection == "items"
	action := r.PathValue("catalogAction")
	if r.Method == http.MethodPost {
		action = "edit"
	}
	if (!items && collection != "professionals") || (action != "edit" && action != "archive") {
		reject(w, fault.CodeResourceNotFound, op, http.StatusNotFound)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
		return
	}

	edit := &catalogMutationView{ID: id, Collection: collection, Action: action}
	v := a.baseClinicView(account)
	v.CatalogMutation = edit
	v.CatalogShowItems = items
	v.CatalogArchived = r.URL.Query().Get("status") == "archived"
	if items {
		item, err := a.catalog.Item(r.Context(), account.ClinicID, id)
		if err != nil {
			respondCatalogFailure(w, op, err)
			return
		}
		edit.Title, edit.Name, edit.Kind = "Editar item", item.Name, item.Kind
		edit.Price = strings.TrimPrefix(catalog.FormatMoneyBRL(item.PriceCents), "R$ ")
		edit.Duration = strconv.Itoa(item.DurationMinutes)
		edit.Sessions = strconv.Itoa(item.SessionCount)
		if action == "archive" {
			edit.Title = "Excluir item"
		}
	} else {
		prof, err := a.catalog.Professional(r.Context(), account.ClinicID, id)
		if err != nil {
			respondCatalogFailure(w, op, err)
			return
		}
		edit.Title, edit.Name = "Editar profissional", prof.Name
		if action == "archive" {
			edit.Title = "Excluir profissional"
		}
	}
	edit.RecordName = edit.Name
	if r.Method == http.MethodGet {
		renderCatalogRecord(w, r, v, nil)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
		return
	}
	edit.Name = r.PostForm.Get("name")
	if items {
		edit.Price = r.PostForm.Get("price")
		if edit.Kind == catalog.KindService {
			edit.Duration = r.PostForm.Get("duration_minutes")
		}
		if edit.Kind == catalog.KindPackage {
			edit.Sessions = r.PostForm.Get("session_count")
		}
		in, parseErr := edit.itemInput()
		err = parseErr
		if err == nil {
			err = a.catalog.UpdateItem(r.Context(), account.ClinicID, account.AccountID, id, in)
		}
	} else {
		err = a.catalog.UpdateProfessional(r.Context(), account.ClinicID, account.AccountID, id, edit.Name)
	}
	if err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) && issue.Status == http.StatusBadRequest {
			renderCatalogRecord(w, r, v, issue)
			return
		}
		respondCatalogFailure(w, op, err)
		return
	}
	a.catalogWriteDone(w, r, account, "/catalog/"+collection, "Alterações salvas.")
}

func (edit catalogMutationView) itemInput() (catalog.ItemInput, error) {
	cents, err := catalog.ParseMoneyBRL(edit.Price)
	if err != nil {
		return catalog.ItemInput{}, err
	}
	duration, err := strconv.Atoi(edit.Duration)
	if err != nil {
		return catalog.ItemInput{}, fault.New(fault.CodeInvalidCatalogItem, "catalog.edit_duration", 400, err)
	}
	sessions, err := strconv.Atoi(edit.Sessions)
	if err != nil {
		return catalog.ItemInput{}, fault.New(fault.CodeInvalidCatalogItem, "catalog.edit_sessions", 400, err)
	}
	return catalog.ItemInput{Kind: edit.Kind, Name: edit.Name, PriceCents: cents, DurationMinutes: duration, SessionCount: sessions}, nil
}

func renderCatalogRecord(w http.ResponseWriter, r *http.Request, v view, issue *fault.Error) {
	status := http.StatusOK
	if issue != nil {
		status = issue.Status
		v.Error = publicMessage(issue.Code, status)
		w.Header().Set("X-Error-Code", string(issue.Code))
		w.Header().Set("X-Error-Fragment", "1")
	}
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, status, "catalog-mutation-form", v)
		return
	}
	render(w, status, v)
}

func respondCatalogFailure(w http.ResponseWriter, op string, err error) {
	var issue *fault.Error
	if errors.As(err, &issue) {
		respond(w, issue)
		return
	}
	unavailable(w, fault.CodeDatabaseQueryFailed, op, err)
}

func (a *app) catalogActiveDone(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, list, label string, active bool) {
	message := label + " removido da lista de ativos."
	if active {
		message = label + " voltou à lista de ativos."
	}
	a.catalogWriteDone(w, r, account, list, message)
}

func (a *app) catalogWriteDone(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, list, message string) {
	if r.Header.Get("HX-Request") != "true" {
		if r.URL.Query().Get("status") == "archived" {
			list += "?status=archived"
		}
		http.Redirect(w, r, list, http.StatusSeeOther)
		return
	}
	v, err := a.buildCatalogView(r, account)
	if err != nil {
		respondCatalogFailure(w, "catalog.list", err)
		return
	}
	w.Header().Set("HX-Retarget", "#catalog-results")
	w.Header().Set("HX-Reswap", "outerHTML")
	setHXTriggerAfterSwap(w, true, message, "success")
	renderFragment(w, http.StatusOK, "catalog-results", v)
}
