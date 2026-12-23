package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/catalog"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
)

type appointmentEditView struct {
	ID         int64
	ClientName string
	TimeLabel  string
	ServiceID  int64
	Notes      string
	Query      string
	ReturnURL  string
	Locked     bool
}

func (a *app) appointmentEdit(w http.ResponseWriter, r *http.Request) {
	const op = "appointments.edit"
	account, ok := a.requireClinicRole(w, r, op, identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
		return
	}
	ap, err := a.appointments.Get(r.Context(), account.ClinicID, id)
	if err != nil {
		respondAppointmentEditError(w, err)
		return
	}

	q := r.URL.Query()
	mode := q.Get("view")
	fromAgenda := mode == "day" || mode == "week" || mode == "list"
	if !fromAgenda {
		mode = "day"
	}
	start := ap.StartAt.In(dashboard.LoadLocation(account.Timezone))
	date := q.Get("date")
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		date = start.Format(time.DateOnly)
	}
	profID, err := strconv.ParseInt(q.Get("professional_id"), 10, 64)
	if err != nil || profID < 0 {
		profID = 0
	}
	query := fmt.Sprintf("?view=%s&date=%s&professional_id=%d", mode, date, profID)
	returnURL := fmt.Sprintf("/appointments/%d", id)
	if fromAgenda {
		returnURL = "/appointments" + query
	} else {
		query = ""
	}
	edit := &appointmentEditView{
		ID: id, ClientName: ap.ClientName, TimeLabel: start.Format("02/01/2006 às 15:04"),
		ServiceID: ap.ServiceID, Notes: ap.Notes, Query: query, ReturnURL: returnURL,
		Locked: !appointments.CanEditDetails(ap.Status),
	}
	var issue *fault.Error
	isHTMX := r.Header.Get("HX-Request") == "true"
	if edit.Locked {
		issue = fault.New(fault.CodeInvalidTransition, op, http.StatusConflict, nil)
	} else if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := r.ParseForm(); err != nil {
			reject(w, fault.CodeInvalidForm, op, http.StatusBadRequest)
			return
		}
		edit.Notes = r.PostForm.Get("notes")
		edit.ServiceID, err = strconv.ParseInt(r.PostForm.Get("service_id"), 10, 64)
		if err != nil {
			edit.ServiceID = 0
		}
		err = a.appointments.UpdateDetails(r.Context(), account.ClinicID, account.AccountID, id, edit.ServiceID, edit.Notes)
		if err == nil {
			if !isHTMX || !fromAgenda {
				http.Redirect(w, r, returnURL, http.StatusSeeOther)
				return
			}
			v, err := a.buildAgendaView(r, account, mode, date, profID)
			if err != nil {
				respondAppointmentEditError(w, err)
				return
			}
			w.Header().Set("HX-Retarget", "#agenda-results")
			w.Header().Set("HX-Reswap", "outerHTML")
			setHXTriggerAfterSwap(w, true, "Agendamento atualizado.", "success")
			renderFragment(w, http.StatusOK, "agenda-results", v)
			return
		}
		if !errors.As(err, &issue) || (issue.Status != http.StatusBadRequest && issue.Status != http.StatusConflict) {
			respondAppointmentEditError(w, err)
			return
		}
		edit.Locked = issue.Code == fault.CodeInvalidTransition
	}

	v := a.baseClinicView(account)
	v.AppointmentEdit = edit
	v.Standalone = !isHTMX
	if !edit.Locked {
		items, err := a.catalog.ListItems(r.Context(), account.ClinicID, true)
		if err != nil {
			respondAppointmentEditError(w, err)
			return
		}
		hasCurrent := false
		for _, item := range items {
			if item.Kind == catalog.KindService {
				v.CatalogItems = append(v.CatalogItems, item)
				hasCurrent = hasCurrent || item.ID == ap.ServiceID
			}
		}
		if !hasCurrent {
			v.CatalogItems = append(v.CatalogItems, catalog.Item{ID: ap.ServiceID, Name: ap.ServiceName + " (arquivado)"})
		}
	}
	status := http.StatusOK
	if issue != nil {
		status = issue.Status
		v.Error = publicMessage(issue.Code, status)
		switch issue.Code {
		case fault.CodeInvalidTransition:
			v.Error = "Este agendamento não pode mais ser editado."
		case fault.CodeInactiveReference:
			v.Error = "Selecione um serviço ativo."
		case fault.CodeInvalidForm:
			v.Error = "Informe uma observação de até 1.000 caracteres."
		}
		w.Header().Set("X-Error-Code", string(issue.Code))
		w.Header().Set("X-Error-Fragment", "1")
	}
	if isHTMX {
		renderFragment(w, status, "appointment-edit-form", v)
		return
	}
	render(w, status, v)
}

func respondAppointmentEditError(w http.ResponseWriter, err error) {
	var issue *fault.Error
	if errors.As(err, &issue) {
		respond(w, issue)
		return
	}
	unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.edit", err)
}
