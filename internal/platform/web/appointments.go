package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

type AgendaRow struct {
	ID               int64
	DateLabel        string
	TimeLabel        string
	ClientName       string
	ServiceName      string
	ProfessionalName string
	Status           string
}

type EventRow struct {
	FromStatus    string
	ToStatus      string
	Note          string
	OccurredLabel string
}

type AppointmentView struct {
	ID               int64
	ClientID         int64
	ClientName       string
	ProfessionalID   int64
	ProfessionalName string
	ServiceName      string
	PreviousID       int64
	DateValue        string
	StartValue       string
	EndValue         string
	StartLabel       string
	EndLabel         string
	Status           string
	CameLabel        string
	Notes            string
}

func parseLocalRange(dateStr, startStr, endStr, tz string) (time.Time, time.Time, error) {
	loc := dashboard.LoadLocation(tz)
	start, err := time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(dateStr)+" "+strings.TrimSpace(startStr), loc)
	if err != nil {
		return time.Time{}, time.Time{}, fault.New(fault.CodeInvalidSchedule, "appointments.parse_time", http.StatusBadRequest, err)
	}
	end, err := time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(dateStr)+" "+strings.TrimSpace(endStr), loc)
	if err != nil {
		return time.Time{}, time.Time{}, fault.New(fault.CodeInvalidSchedule, "appointments.parse_time", http.StatusBadRequest, err)
	}
	if !end.After(start) {
		return time.Time{}, time.Time{}, fault.New(fault.CodeInvalidSchedule, "appointments.parse_time", http.StatusBadRequest, nil)
	}
	return start.UTC(), end.UTC(), nil
}

func (a *app) agendaPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.loadSession(w, r)
	if !ok {
		return
	}
	if !account.MembershipActive {
		if account.Platform.Admin {
			target := "/admin/dashboard"
			if !account.MFA {
				target = "/account"
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
			return
		}
		reject(w, fault.CodeMembershipInactive, "authz.clinic", http.StatusForbidden)
		return
	}
	q := r.URL.Query()
	mode := q.Get("view")
	if mode != "week" {
		mode = "day"
	}
	loc := dashboard.LoadLocation(account.Timezone)
	dateStr := strings.TrimSpace(q.Get("date"))
	var day time.Time
	var err error
	if dateStr == "" {
		nowLocal := time.Now().In(loc)
		day = time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
		dateStr = day.Format("2006-01-02")
	} else {
		day, err = time.ParseInLocation("2006-01-02", dateStr, loc)
		if err != nil {
			reject(w, fault.CodeInvalidSchedule, "appointments.agenda", http.StatusBadRequest)
			return
		}
	}
	var profID int64
	if raw := strings.TrimSpace(q.Get("professional_id")); raw != "" {
		profID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || profID < 0 {
			reject(w, fault.CodeInvalidForm, "appointments.agenda", http.StatusBadRequest)
			return
		}
	}
	startUTC := day.UTC()
	endUTC := day.AddDate(0, 0, 1).UTC()
	if mode == "week" {
		endUTC = day.AddDate(0, 0, 7).UTC()
	}

	items, err := a.appointments.ListRange(r.Context(), account.ClinicID, profID, startUTC, endUTC)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.list", err)
		return
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.list_professionals", err)
		return
	}
	allItems, err := a.catalog.ListItems(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.list_services", err)
		return
	}
	var services []catalog.Item
	for _, it := range allItems {
		if it.Kind == catalog.KindService {
			services = append(services, it)
		}
	}
	clientPage, err := a.clients.ListPage(r.Context(), a.pager, account.ClinicID, roleScope(account.Roles), clients.Filter{
		Status: "active", Sort: "name", Limit: pagination.DefaultLimit,
	})
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.list_clients", err)
		return
	}

	var rows []AgendaRow
	var attended, completed int
	for _, it := range items {
		localStart := it.StartAt.In(loc)
		localEnd := it.EndAt.In(loc)
		if it.CameAt != nil {
			attended++
		}
		if it.Status == appointments.StatusCompleted {
			completed++
		}
		rows = append(rows, AgendaRow{
			ID:               it.ID,
			DateLabel:        localStart.Format("02/01"),
			TimeLabel:        localStart.Format("15:04") + "–" + localEnd.Format("15:04"),
			ClientName:       it.ClientName,
			ServiceName:      it.ServiceName,
			ProfessionalName: it.ProfessionalName,
			Status:           it.Status,
		})
	}

	nowLocal := time.Now().In(loc)
	todayStr := time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc).Format("2006-01-02")
	stepDays := 1
	if mode == "week" {
		stepDays = 7
	}
	prevDate := day.AddDate(0, 0, -stepDays).Format("2006-01-02")
	nextDate := day.AddDate(0, 0, stepDays).Format("2006-01-02")
	heading := "Agenda de hoje"
	if mode == "week" {
		heading = "Agenda da semana · " + day.Format("02/01/2006")
	} else if dateStr != todayStr {
		heading = "Agenda de " + day.Format("02/01/2006")
	}

	v := a.baseClinicView(account)
	v.AgendaDate = dateStr
	v.AgendaToday = todayStr
	v.AgendaPrevDate = prevDate
	v.AgendaNextDate = nextDate
	v.AgendaHeading = heading
	v.AgendaView = mode
	v.AgendaProfID = profID
	v.AgendaItems = rows
	v.AgendaTotal = len(rows)
	v.AgendaAttended = attended
	v.AgendaCompleted = completed
	v.Professionals = profs
	v.CatalogItems = services
	v.AgendaClients = clientPage.Items
	render(w, http.StatusOK, v)
}

func (a *app) appointmentBook(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "appointments.book", identity.Roles.CanOperate)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "appointments.book", http.StatusBadRequest)
		return
	}
	clientID, err := strconv.ParseInt(r.PostForm.Get("client_id"), 10, 64)
	if err != nil || clientID <= 0 {
		reject(w, fault.CodeInactiveReference, "appointments.book", http.StatusBadRequest)
		return
	}
	profID, err := strconv.ParseInt(r.PostForm.Get("professional_id"), 10, 64)
	if err != nil || profID <= 0 {
		reject(w, fault.CodeInactiveReference, "appointments.book", http.StatusBadRequest)
		return
	}
	serviceID, err := strconv.ParseInt(r.PostForm.Get("service_id"), 10, 64)
	if err != nil || serviceID <= 0 {
		reject(w, fault.CodeInactiveReference, "appointments.book", http.StatusBadRequest)
		return
	}
	dateStr := r.PostForm.Get("date")
	startUTC, endUTC, err := parseLocalRange(dateStr, r.PostForm.Get("start_time"), r.PostForm.Get("end_time"), account.Timezone)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidSchedule, "appointments.book", http.StatusBadRequest)
		return
	}
	_, err = a.appointments.Book(r.Context(), account.ClinicID, account.AccountID, appointments.BookInput{
		ClientID:       clientID,
		ProfessionalID: profID,
		ServiceID:      serviceID,
		StartAt:        startUTC,
		EndAt:          endUTC,
		Notes:          r.PostForm.Get("notes"),
		IdempotencyKey: r.PostForm.Get("idempotency_key"),
	})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.book", err)
		return
	}
	http.Redirect(w, r, "/appointments?view=day&date="+dateStr, http.StatusSeeOther)
}

func (a *app) appointmentDetailView(w http.ResponseWriter, r *http.Request, fragment bool) {
	account, ok := a.requireClinic(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "appointments.detail", http.StatusBadRequest)
		return
	}
	ap, events, err := a.appointments.GetDetail(r.Context(), account.ClinicID, id)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.detail", err)
		return
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.list_professionals", err)
		return
	}
	loc := dashboard.LoadLocation(account.Timezone)
	ls, le := ap.StartAt.In(loc), ap.EndAt.In(loc)
	av := AppointmentView{
		ID:               ap.ID,
		ClientID:         ap.ClientID,
		ClientName:       ap.ClientName,
		ProfessionalID:   ap.ProfessionalID,
		ProfessionalName: ap.ProfessionalName,
		ServiceName:      ap.ServiceName,
		PreviousID:       ap.PreviousID,
		DateValue:        ls.Format("2006-01-02"),
		StartValue:       ls.Format("15:04"),
		EndValue:         le.Format("15:04"),
		StartLabel:       ls.Format("02/01/2006 15:04"),
		EndLabel:         le.Format("15:04"),
		Status:           ap.Status,
		Notes:            ap.Notes,
	}
	if ap.CameAt != nil {
		av.CameLabel = ap.CameAt.In(loc).Format("02/01/2006 15:04")
	}
	evRows := make([]EventRow, 0, len(events))
	for _, ev := range events {
		evRows = append(evRows, EventRow{
			FromStatus:    ev.FromStatus,
			ToStatus:      ev.ToStatus,
			Note:          ev.Note,
			OccurredLabel: ev.OccurredAt.In(loc).Format("02/01/2006 15:04"),
		})
	}
	v := a.baseClinicView(account)
	v.AppointmentDetail = true
	v.Appointment = av
	v.AppointmentEvents = evRows
	v.AllowedTransitions = appointments.AllowedTransitions(ap.Status)
	v.Professionals = profs
	if fragment {
		renderFragment(w, http.StatusOK, "appointment-detail-card", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) appointmentDetailPage(w http.ResponseWriter, r *http.Request) {
	a.appointmentDetailView(w, r, false)
}

func (a *app) appointmentDetailFragment(w http.ResponseWriter, r *http.Request) {
	a.appointmentDetailView(w, r, true)
}

func (a *app) appointmentTransition(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "appointments.transition", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "appointments.transition", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "appointments.transition", http.StatusBadRequest)
		return
	}
	if err := a.appointments.Transition(r.Context(), account.ClinicID, account.AccountID, id, r.PostForm.Get("status"), r.PostForm.Get("note")); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.transition", err)
		return
	}
	http.Redirect(w, r, "/appointments/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

func (a *app) appointmentReschedule(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "appointments.reschedule", identity.Roles.CanOperate)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		reject(w, fault.CodeInvalidForm, "appointments.reschedule", http.StatusBadRequest)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "appointments.reschedule", http.StatusBadRequest)
		return
	}
	var profID int64
	if raw := strings.TrimSpace(r.PostForm.Get("professional_id")); raw != "" {
		profID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || profID < 0 {
			reject(w, fault.CodeInvalidForm, "appointments.reschedule", http.StatusBadRequest)
			return
		}
	}
	startUTC, endUTC, err := parseLocalRange(r.PostForm.Get("date"), r.PostForm.Get("start_time"), r.PostForm.Get("end_time"), account.Timezone)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		reject(w, fault.CodeInvalidSchedule, "appointments.reschedule", http.StatusBadRequest)
		return
	}
	newID, err := a.appointments.Reschedule(r.Context(), account.ClinicID, account.AccountID, id, profID, startUTC, endUTC, r.PostForm.Get("note"))
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.reschedule", err)
		return
	}
	http.Redirect(w, r, "/appointments/"+strconv.FormatInt(newID, 10), http.StatusSeeOther)
}
