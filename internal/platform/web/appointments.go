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
	ClientID         int64
	ClientArchived   bool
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

type AppointmentFormView struct {
	ClientID       int64
	ClientName     string
	ProfessionalID int64
	ServiceID      int64
	Date           string
	StartTime      string
	EndTime        string
	Notes          string
}

type AppointmentView struct {
	ID               int64
	ClientID         int64
	ClientName       string
	ClientArchived   bool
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

func (a *app) buildAgendaView(r *http.Request, account identity.AccountSummary, mode, dateStr string, profID int64) (view, error) {
	if mode != "week" && mode != "list" {
		mode = "day"
	}
	loc := dashboard.LoadLocation(account.Timezone)
	var day time.Time
	var err error
	if dateStr == "" {
		nowLocal := time.Now().In(loc)
		day = time.Date(nowLocal.Year(), nowLocal.Month(), nowLocal.Day(), 0, 0, 0, 0, loc)
		dateStr = day.Format("2006-01-02")
	} else {
		day, err = time.ParseInLocation("2006-01-02", dateStr, loc)
		if err != nil {
			return view{}, fault.New(fault.CodeInvalidSchedule, "appointments.agenda", http.StatusBadRequest, err)
		}
	}
	startUTC := day.UTC()
	endUTC := day.AddDate(0, 0, 1).UTC()
	if mode == "week" {
		endUTC = day.AddDate(0, 0, 7).UTC()
	}

	items, err := a.appointments.ListRange(r.Context(), account.ClinicID, profID, startUTC, endUTC)
	if err != nil {
		return view{}, err
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		return view{}, err
	}
	allItems, err := a.catalog.ListItems(r.Context(), account.ClinicID, true)
	if err != nil {
		return view{}, err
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
		return view{}, err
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
			ClientID:         it.ClientID,
			ClientArchived:   it.ClientArchived,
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
		heading = "Agenda da semana de " + day.Format("02/01/2006")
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
	v.AgendaCanOperate = account.Roles.CanOperate() && len(profs) > 0 && len(services) > 0 && len(clientPage.Items) > 0
	if mode == "week" {
		v.AgendaWeek = buildWeekTimeline(day, todayStr, items, loc)
	} else {
		v.AgendaDay = buildDayTimeline(day, dateStr, dateStr == todayStr, profs, profID, items, loc)
	}
	v.Professionals = profs
	v.CatalogItems = services
	v.AgendaClients = clientPage.Items
	return v, nil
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
	var profID int64
	if raw := strings.TrimSpace(q.Get("professional_id")); raw != "" {
		var err error
		profID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || profID < 0 {
			reject(w, fault.CodeInvalidForm, "appointments.agenda", http.StatusBadRequest)
			return
		}
	}
	v, err := a.buildAgendaView(r, account, q.Get("view"), strings.TrimSpace(q.Get("date")), profID)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.list", err)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) loadAppointmentFormRefs(r *http.Request, account identity.AccountSummary) ([]catalog.Professional, []catalog.Item, clients.Page, error) {
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		return nil, nil, clients.Page{}, err
	}
	allItems, err := a.catalog.ListItems(r.Context(), account.ClinicID, true)
	if err != nil {
		return nil, nil, clients.Page{}, err
	}
	var services []catalog.Item
	for _, it := range allItems {
		if it.Kind == catalog.KindService {
			services = append(services, it)
		}
	}
	clientPage, err := a.clientPickerPage(r, account)
	if err != nil {
		return nil, nil, clients.Page{}, err
	}
	return profs, services, clientPage, nil
}

func (a *app) appointmentNewPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "appointments.new", identity.Roles.CanOperate)
	if !ok {
		return
	}
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if err := r.ParseForm(); err != nil {
			reject(w, fault.CodeInvalidForm, "clients.picker", 400)
			return
		}
	}
	profs, services, cliList, err := a.loadAppointmentFormRefs(r, account)
	if err != nil {
		var issue *fault.Error
		if errors.As(err, &issue) && issue.Status < 500 {
			respond(w, issue)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.new", err)
		return
	}
	loc := dashboard.LoadLocation(account.Timezone)
	q := r.URL.Query()
	dateStr := strings.TrimSpace(q.Get("date"))
	if dateStr == "" {
		dateStr = time.Now().In(loc).Format("2006-01-02")
	}
	var profID int64
	if raw := strings.TrimSpace(q.Get("professional_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			profID = id
		}
	}
	viewMode := strings.TrimSpace(q.Get("view"))
	if viewMode != "week" && viewMode != "list" {
		viewMode = "day"
	}
	startTime := strings.TrimSpace(q.Get("start_time"))
	endTime := strings.TrimSpace(q.Get("end_time"))
	if startTime != "" && endTime == "" && len(services) > 0 && services[0].DurationMinutes > 0 {
		if t, pErr := time.Parse("15:04", startTime); pErr == nil {
			end := t.Add(time.Duration(services[0].DurationMinutes) * time.Minute)
			if end.Day() == t.Day() {
				endTime = end.Format("15:04")
			}
		}
	}
	v := a.baseClinicView(account)
	v.AppointmentNew = true
	v.AgendaView = viewMode
	v.AgendaDate = dateStr
	v.AgendaProfID = profID
	// A column selects the booking professional, not the surrounding agenda filter.
	if raw := q.Get("filter_professional_id"); raw != "" {
		filterID, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || filterID < 0 {
			reject(w, fault.CodeInvalidForm, "appointments.new", 400)
			return
		}
		v.AgendaProfID = filterID
	}
	v.Professionals = profs
	v.CatalogItems = services
	v.AgendaClients = cliList.Items
	v.ClientPicker = cliList
	v.ClientSearch = r.PostForm.Get("client_search")
	v.AppointmentForm = AppointmentFormView{
		ProfessionalID: profID,
		Date:           dateStr,
		StartTime:      startTime,
		EndTime:        endTime,
	}
	if r.Method == http.MethodGet && q.Has("client_id") {
		id, parseErr := strconv.ParseInt(q.Get("client_id"), 10, 64)
		if parseErr != nil || id <= 0 {
			reject(w, fault.CodeInvalidForm, "appointments.prefill", 400)
			return
		}
		client, lookupErr := a.clients.GetDetail(r.Context(), account.ClinicID, id)
		if lookupErr != nil {
			var issue *fault.Error
			if errors.As(lookupErr, &issue) {
				respond(w, issue)
			} else {
				unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.prefill", lookupErr)
			}
			return
		}
		if !client.Active {
			reject(w, fault.CodeResourceNotFound, "appointments.prefill", 404)
			return
		}
		// Keep the fallback selection even when this client is outside the first search page.
		v.AppointmentForm.ClientID = id
		v.AppointmentForm.ClientName = client.Name
		v.AgendaClients = []clients.Summary{{ID: id, Name: client.Name, Active: true}}
		v.ClientPicker = clients.Page{Items: v.AgendaClients}
	}
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "appointment-create-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) renderAppointmentCreateError(w http.ResponseWriter, r *http.Request, account identity.AccountSummary, form AppointmentFormView, filterView, filterDate string, filterProfID int64, issue *fault.Error) {
	profs, services, cliList, err := a.loadAppointmentFormRefs(r, account)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.new", err)
		return
	}
	if form.ClientID > 0 {
		if d, dErr := a.clients.GetDetail(r.Context(), account.ClinicID, form.ClientID); dErr == nil {
			form.ClientName = d.Name
		}
	}
	v := a.baseClinicView(account)
	v.AgendaView = filterView
	v.AgendaDate = filterDate
	v.AgendaProfID = filterProfID
	v.Professionals = profs
	v.CatalogItems = services
	v.AgendaClients = cliList.Items
	v.AppointmentForm = form
	v.Error = publicMessage(issue.Code, issue.Status)
	w.Header().Set("HX-Retarget", "#modal-dialog [data-dialog-body]")
	w.Header().Set("HX-Reswap", "innerHTML")
	w.Header().Set("X-Error-Code", string(issue.Code))
	w.Header().Set("X-Error-Fragment", "1")
	renderFragment(w, issue.Status, "appointment-create-form", v)
}

func readAgendaFilterPost(r *http.Request, fallbackDate string) (mode, dateStr string, profID int64) {
	mode = strings.TrimSpace(r.PostForm.Get("filter_view"))
	if mode != "week" && mode != "list" {
		mode = "day"
	}
	dateStr = strings.TrimSpace(r.PostForm.Get("filter_date"))
	if dateStr == "" {
		dateStr = fallbackDate
	}
	if raw := strings.TrimSpace(r.PostForm.Get("filter_professional_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			profID = id
		}
	}
	return mode, dateStr, profID
}

func (a *app) appointmentBook(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "appointments.book", identity.Roles.CanOperate)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "appointments.book", http.StatusBadRequest)
		return
	}
	if len(r.PostForm["client_id"]) != 1 {
		reject(w, fault.CodeInvalidForm, "clients.selection", 400)
		return
	}
	parseOptID := func(raw string) (int64, bool) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return 0, true
		}
		v, err := strconv.ParseInt(raw, 10, 64)
		return v, err == nil && v >= 0
	}
	clientID, cOK := parseOptID(r.PostForm.Get("client_id"))
	profID, pOK := parseOptID(r.PostForm.Get("professional_id"))
	serviceID, sOK := parseOptID(r.PostForm.Get("service_id"))
	if !cOK || !pOK || !sOK {
		reject(w, fault.CodeInvalidForm, "appointments.book", http.StatusBadRequest)
		return
	}
	dateStr := strings.TrimSpace(r.PostForm.Get("date"))
	form := AppointmentFormView{
		ClientID:       clientID,
		ProfessionalID: profID,
		ServiceID:      serviceID,
		Date:           dateStr,
		StartTime:      strings.TrimSpace(r.PostForm.Get("start_time")),
		EndTime:        strings.TrimSpace(r.PostForm.Get("end_time")),
		Notes:          r.PostForm.Get("notes"),
	}
	fView, fDate, fProf := readAgendaFilterPost(r, dateStr)

	if clientID <= 0 || profID <= 0 || serviceID <= 0 {
		issue := fault.New(fault.CodeInactiveReference, "appointments.book", http.StatusBadRequest, nil)
		if isHTMX {
			a.renderAppointmentCreateError(w, r, account, form, fView, fDate, fProf, issue)
			return
		}
		respond(w, issue)
		return
	}
	startUTC, endUTC, err := parseLocalRange(dateStr, form.StartTime, form.EndTime, account.Timezone)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX {
				a.renderAppointmentCreateError(w, r, account, form, fView, fDate, fProf, fe)
				return
			}
			respond(w, fe)
			return
		}
		issue := fault.New(fault.CodeInvalidSchedule, "appointments.book", http.StatusBadRequest, err)
		if isHTMX {
			a.renderAppointmentCreateError(w, r, account, form, fView, fDate, fProf, issue)
			return
		}
		respond(w, issue)
		return
	}
	_, err = a.appointments.Book(r.Context(), account.ClinicID, account.AccountID, appointments.BookInput{
		ClientID:       clientID,
		ProfessionalID: profID,
		ServiceID:      serviceID,
		StartAt:        startUTC,
		EndAt:          endUTC,
		Notes:          form.Notes,
		IdempotencyKey: r.PostForm.Get("idempotency_key"),
	})
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX && fe.Status < 500 {
				a.renderAppointmentCreateError(w, r, account, form, fView, fDate, fProf, fe)
				return
			}
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.book", err)
		return
	}
	if isHTMX {
		v, err := a.buildAgendaView(r, account, fView, fDate, fProf)
		if err != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.list", err)
			return
		}
		setHXTriggerAfterSwap(w, true, "Agendamento criado com sucesso.", "success")
		renderFragment(w, http.StatusOK, "agenda-results", v)
		return
	}
	http.Redirect(w, r, "/appointments?view=day&date="+dateStr, http.StatusSeeOther)
}

func (a *app) buildAppointmentDetailView(r *http.Request, account identity.AccountSummary, id int64, filterView, filterDate string, filterProfID int64) (view, error) {
	ap, events, err := a.appointments.GetDetail(r.Context(), account.ClinicID, id)
	if err != nil {
		return view{}, err
	}
	profs, err := a.catalog.ListProfessionals(r.Context(), account.ClinicID, true)
	if err != nil {
		return view{}, err
	}
	loc := dashboard.LoadLocation(account.Timezone)
	ls, le := ap.StartAt.In(loc), ap.EndAt.In(loc)
	av := AppointmentView{
		ID:               ap.ID,
		ClientID:         ap.ClientID,
		ClientName:       ap.ClientName,
		ClientArchived:   ap.ClientArchived,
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
	if filterView != "week" && filterView != "list" {
		filterView = "day"
	}
	if filterDate == "" {
		filterDate = av.DateValue
	}
	v := a.baseClinicView(account)
	v.AppointmentDetail = true
	v.AppointmentDialog = r.Header.Get("HX-Request") == "true"
	v.Appointment = av
	v.CareEnabled = a.hasClinicalAccess(account)
	v.AppointmentEvents = evRows
	v.AllowedTransitions = appointments.AllowedTransitions(ap.Status)
	v.Professionals = profs
	v.AgendaView = filterView
	v.AgendaDate = filterDate
	v.AgendaProfID = filterProfID
	if err := a.enrichAppointmentDeposit(r, account, ap.ID, ap.ClientID, ap.ClientName, &v); err != nil {
		return view{}, err
	}
	if tasks, tErr := a.appointments.ListPostCareTasksByAppointment(r.Context(), account.ClinicID, ap.ID); tErr == nil {
		v.AppointmentPostCare = a.buildPostCareTaskViews(tasks, account.Timezone)
	}
	if mvs, mErr := a.catalog.ListSupplyMovementsByAppointment(r.Context(), account.ClinicID, ap.ID); mErr == nil {
		v.AppointmentSupplies = mvs
	}
	if account.Roles.CanOperate() && (ap.Status == appointments.StatusWaiting || ap.Status == appointments.StatusInProgress || ap.Status == appointments.StatusCompleted) {
		todayLocal := time.Now().In(loc).Format("2006-01-02")
		if lots, lErr := a.catalog.ListAvailableLots(r.Context(), account.ClinicID, todayLocal); lErr == nil {
			v.AvailableSupplyLots = lots
		}
		if key, kErr := newIdempotencyKey(); kErr == nil {
			v.SupplyIdempotencyKey = key
		}
	}
	return v, nil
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
	q := r.URL.Query()
	var filterProfID int64
	if raw := strings.TrimSpace(q.Get("professional_id")); raw != "" {
		if n, pErr := strconv.ParseInt(raw, 10, 64); pErr == nil && n > 0 {
			filterProfID = n
		}
	}
	v, err := a.buildAppointmentDetailView(r, account, id, q.Get("view"), strings.TrimSpace(q.Get("date")), filterProfID)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.detail", err)
		return
	}
	section := q.Get("section")
	if section == "history" || section == "reschedule" && account.Roles.CanOperate() && (v.Appointment.Status == "scheduled" || v.Appointment.Status == "confirmed") {
		v.AppointmentSection = section
	}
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
	isHTMX := r.Header.Get("HX-Request") == "true"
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
	fView, fDate, fProf := readAgendaFilterPost(r, "")
	if err := a.appointments.Transition(r.Context(), account.ClinicID, account.AccountID, id, r.PostForm.Get("status"), r.PostForm.Get("note")); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			if isHTMX && fe.Status < 500 {
				if v, vErr := a.buildAppointmentDetailView(r, account, id, fView, fDate, fProf); vErr == nil {
					v.Error = publicMessage(fe.Code, fe.Status)
					w.Header().Set("X-Error-Code", string(fe.Code))
					w.Header().Set("X-Error-Fragment", "1")
					renderFragment(w, fe.Status, "appointment-detail-card", v)
					return
				}
			}
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.transition", err)
		return
	}
	if isHTMX {
		v, err := a.buildAppointmentDetailView(r, account, id, fView, fDate, fProf)
		if err != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.detail", err)
			return
		}
		agV, agErr := a.buildAgendaView(r, account, v.AgendaView, v.AgendaDate, v.AgendaProfID)
		if agErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.list", agErr)
			return
		}
		v.AgendaItems = agV.AgendaItems
		v.AgendaTotal = agV.AgendaTotal
		v.AgendaAttended = agV.AgendaAttended
		v.AgendaCompleted = agV.AgendaCompleted
		v.AgendaDay = agV.AgendaDay
		v.AgendaWeek = agV.AgendaWeek
		v.AgendaCanOperate = agV.AgendaCanOperate
		setHXTriggerAfterSwap(w, false, "Status atualizado.", "success")
		renderFragment(w, http.StatusOK, "appointment-detail-with-results-oob", v)
		return
	}
	http.Redirect(w, r, "/appointments/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

func (a *app) appointmentReschedule(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "appointments.reschedule", identity.Roles.CanOperate)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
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
	fView, fDate, fProf := readAgendaFilterPost(r, "")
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
			if isHTMX {
				if v, vErr := a.buildAppointmentDetailView(r, account, id, fView, fDate, fProf); vErr == nil {
					v.Error = publicMessage(fe.Code, fe.Status)
					w.Header().Set("X-Error-Code", string(fe.Code))
					w.Header().Set("X-Error-Fragment", "1")
					renderFragment(w, fe.Status, "appointment-detail-card", v)
					return
				}
			}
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
			if isHTMX && fe.Status < 500 {
				if v, vErr := a.buildAppointmentDetailView(r, account, id, fView, fDate, fProf); vErr == nil {
					v.Error = publicMessage(fe.Code, fe.Status)
					w.Header().Set("X-Error-Code", string(fe.Code))
					w.Header().Set("X-Error-Fragment", "1")
					renderFragment(w, fe.Status, "appointment-detail-card", v)
					return
				}
			}
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.reschedule", err)
		return
	}
	if isHTMX {
		v, err := a.buildAppointmentDetailView(r, account, newID, fView, fDate, fProf)
		if err != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.detail", err)
			return
		}
		agV, agErr := a.buildAgendaView(r, account, v.AgendaView, v.AgendaDate, v.AgendaProfID)
		if agErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.list", agErr)
			return
		}
		v.AgendaItems = agV.AgendaItems
		v.AgendaTotal = agV.AgendaTotal
		v.AgendaAttended = agV.AgendaAttended
		v.AgendaCompleted = agV.AgendaCompleted
		v.AgendaDay = agV.AgendaDay
		v.AgendaWeek = agV.AgendaWeek
		v.AgendaCanOperate = agV.AgendaCanOperate
		setHXTriggerAfterSwap(w, false, "Horário reagendado com sucesso.", "success")
		renderFragment(w, http.StatusOK, "appointment-detail-with-results-oob", v)
		return
	}
	http.Redirect(w, r, "/appointments/"+strconv.FormatInt(newID, 10), http.StatusSeeOther)
}
