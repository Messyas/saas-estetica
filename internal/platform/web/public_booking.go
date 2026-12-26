package web

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/catalog"
	"estetica/internal/dashboard"
	"estetica/internal/identity"
	"estetica/internal/messaging"
	"estetica/internal/payments"
	"estetica/internal/platform/fault"
)

// PostCareTaskView adapts appointments.PostCareTask with WhatsApp link and local timestamp.
type PostCareTaskView struct {
	ID               int64
	AppointmentID    int64
	ClientName       string
	ProfessionalName string
	Kind             string
	Status           string
	DueLabel         string
	Message          string
	WhatsAppURL      string
}

// PublicBookingView backs the unauthenticated /book/{slug} portal.
type PublicBookingView struct {
	Clinic       appointments.PublicClinic
	DefaultDate  string
	SelectedDate string
	ServiceID    int64
	ProfID       int64
	Slots        []appointments.TimeSlot
	Result       *appointments.PublicBookResult
	Deposit      *ChargeView
	ErrorMsg     string
}

// BookingSettingsFormView backs /settings/booking modal and standalone page.
type BookingSettingsFormView struct {
	Settings       appointments.BookingSettings
	Configured     bool
	StartValue     string
	EndValue       string
	DepositValue   string
	PublicURL      string
	Weekdays       map[int]bool
	OnlinePayReady bool
}

func formatMinHHMM(min int) string {
	if min < 0 {
		min = 0
	}
	if min > 1440 {
		min = 1440
	}
	return fmt.Sprintf("%02d:%02d", min/60, min%60)
}

func parseHHMMMin(raw string, fallback int) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback, true
	}
	h, m, ok := strings.Cut(raw, ":")
	if !ok {
		return 0, false
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || hh < 0 || hh > 24 || mm < 0 || mm > 59 || (hh == 24 && mm > 0) {
		return 0, false
	}
	return hh*60 + mm, true
}

func (a *app) publicBookingBaseURL() string {
	u := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_URL")), "/")
	if u == "" {
		return "http://localhost:8080"
	}
	return u
}

func (a *app) buildPostCareTaskViews(tasks []appointments.PostCareTask, tz string) []PostCareTaskView {
	loc := dashboard.LoadLocation(tz)
	out := make([]PostCareTaskView, 0, len(tasks))
	for _, t := range tasks {
		wa := ""
		if strings.TrimSpace(t.ClientPhone) != "" {
			if u, err := messaging.BuildWhatsAppURL(t.ClientPhone, t.Message); err == nil {
				wa = u
			}
		}
		out = append(out, PostCareTaskView{
			ID:               t.ID,
			AppointmentID:    t.AppointmentID,
			ClientName:       t.ClientName,
			ProfessionalName: t.ProfessionalName,
			Kind:             t.Kind,
			Status:           t.Status,
			DueLabel:         t.DueAt.In(loc).Format("02/01/2006 15:04"),
			Message:          t.Message,
			WhatsAppURL:      wa,
		})
	}
	return out
}

func (a *app) buildBookingSettingsView(r *http.Request, account identity.AccountSummary) (view, error) {
	cfg, configured, err := a.appointments.GetBookingSettings(r.Context(), account.ClinicID)
	if err != nil {
		return view{}, err
	}
	days := map[int]bool{}
	for _, d := range cfg.WorkWeekdays {
		days[d] = true
	}
	dep := "0,00"
	if cfg.DepositCents > 0 {
		dep = strings.TrimSpace(strings.TrimPrefix(catalog.FormatMoneyBRL(cfg.DepositCents), "R$"))
	}
	pubURL := ""
	if cfg.Slug != "" {
		pubURL = a.publicBookingBaseURL() + "/book/" + cfg.Slug
	}
	_, payOK, _ := a.payments.GetActiveProviderConfig(r.Context(), account.ClinicID)
	v := a.baseClinicView(account)
	v.BookingSettings = true
	v.BookingForm = &BookingSettingsFormView{
		Settings:       cfg,
		Configured:     configured,
		StartValue:     formatMinHHMM(cfg.WorkStartMin),
		EndValue:       formatMinHHMM(cfg.WorkEndMin),
		DepositValue:   dep,
		PublicURL:      pubURL,
		Weekdays:       days,
		OnlinePayReady: payOK,
	}
	return v, nil
}

func (a *app) bookingSettingsPage(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "booking.settings", identity.Roles.CanOperate)
	if !ok {
		return
	}
	v, err := a.buildBookingSettingsView(r, account)
	if err != nil {
		unavailable(w, fault.CodeDatabaseQueryFailed, "booking.settings", err)
		return
	}
	if r.URL.Query().Get("saved") == "1" {
		v.Notice = "Configuração de agendamento online atualizada."
	}
	if r.Header.Get("HX-Request") == "true" {
		renderFragment(w, http.StatusOK, "booking-settings-form", v)
		return
	}
	render(w, http.StatusOK, v)
}

func (a *app) bookingSettingsSave(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "booking.settings_save", identity.Roles.CanOperate)
	if !ok {
		return
	}
	isHTMX := r.Header.Get("HX-Request") == "true"
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "booking.settings_save", http.StatusBadRequest)
		return
	}
	startMin, ok1 := parseHHMMMin(r.PostForm.Get("work_start"), 540)
	endMin, ok2 := parseHHMMMin(r.PostForm.Get("work_end"), 1080)
	step, errStep := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("slot_step_min")))
	if !ok1 || !ok2 || errStep != nil {
		v, vErr := a.buildBookingSettingsView(r, account)
		if vErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "booking.settings_save", vErr)
			return
		}
		v.Error = "Confira o horário de atendimento e o intervalo entre vagas."
		if isHTMX {
			w.Header().Set("X-Error-Code", string(fault.CodeInvalidSchedule))
			w.Header().Set("X-Error-Fragment", "1")
			renderFragment(w, http.StatusBadRequest, "booking-settings-form", v)
			return
		}
		render(w, http.StatusBadRequest, v)
		return
	}
	var weekdays []int
	for _, raw := range r.PostForm["weekdays"] {
		if d, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && d >= 1 && d <= 7 {
			weekdays = append(weekdays, d)
		}
	}
	reqDep := r.PostForm.Get("require_deposit") == "1"
	var depCents int64
	if reqDep {
		parsed, err := catalog.ParseMoneyBRL(r.PostForm.Get("deposit_amount"))
		if err != nil || parsed <= 0 {
			v, vErr := a.buildBookingSettingsView(r, account)
			if vErr != nil {
				unavailable(w, fault.CodeDatabaseQueryFailed, "booking.settings_save", vErr)
				return
			}
			v.Error = publicMessage(fault.CodeInvalidMoney, http.StatusBadRequest)
			if isHTMX {
				w.Header().Set("X-Error-Code", string(fault.CodeInvalidMoney))
				w.Header().Set("X-Error-Fragment", "1")
				renderFragment(w, http.StatusBadRequest, "booking-settings-form", v)
				return
			}
			render(w, http.StatusBadRequest, v)
			return
		}
		depCents = parsed
	}
	_, err := a.appointments.UpsertBookingSettings(r.Context(), account.ClinicID, account.AccountID, appointments.BookingSettings{
		Slug:           r.PostForm.Get("slug"),
		Enabled:        r.PostForm.Get("enabled") == "1",
		WorkStartMin:   startMin,
		WorkEndMin:     endMin,
		SlotStepMin:    step,
		WorkWeekdays:   weekdays,
		RequireDeposit: reqDep,
		DepositCents:   depCents,
	})
	if err != nil {
		v, vErr := a.buildBookingSettingsView(r, account)
		if vErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "booking.settings_save", vErr)
			return
		}
		var fe *fault.Error
		if errors.As(err, &fe) {
			v.Error = publicMessage(fe.Code, fe.Status)
			if fe.Code == fault.CodeIdempotencyConflict {
				v.Error = "Este endereço (slug) já está em uso por outra clínica. Escolha outro."
			}
			if isHTMX {
				w.Header().Set("X-Error-Code", string(fe.Code))
				w.Header().Set("X-Error-Fragment", "1")
				renderFragment(w, fe.Status, "booking-settings-form", v)
				return
			}
			render(w, fe.Status, v)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "booking.settings_save", err)
		return
	}
	if isHTMX {
		v, vErr := a.buildBookingSettingsView(r, account)
		if vErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "booking.settings_save", vErr)
			return
		}
		v.Notice = "Configuração de agendamento online atualizada."
		setHXTriggerAfterSwap(w, false, "Configuração de agendamento online atualizada.", "success")
		renderFragment(w, http.StatusOK, "booking-settings-form", v)
		return
	}
	http.Redirect(w, r, "/settings/booking?saved=1", http.StatusSeeOther)
}

func (a *app) postCareSettingsSave(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "postcare.settings_save", identity.Roles.CanOperate)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "postcare.settings_save", http.StatusBadRequest)
		return
	}
	delayHours, err1 := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("post_care_delay_hours")))
	returnDays, err2 := strconv.Atoi(strings.TrimSpace(r.PostForm.Get("return_reminder_days")))
	if err1 != nil || err2 != nil {
		reject(w, fault.CodeInvalidForm, "postcare.settings_save", http.StatusBadRequest)
		return
	}
	if _, err := a.appointments.UpsertPostCareSettings(r.Context(), account.ClinicID, account.AccountID, appointments.PostCareSettings{
		Enabled:            r.PostForm.Get("enabled") == "1",
		PostCareDelayHours: delayHours,
		ReturnReminderDays: returnDays,
		PostCareMessage:    r.PostForm.Get("post_care_message"),
	}); err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "postcare.settings_save", err)
		return
	}
	http.Redirect(w, r, "/notifications?postcare_saved=1", http.StatusSeeOther)
}

func (a *app) postCareTaskAction(w http.ResponseWriter, r *http.Request) {
	account, ok := a.requireClinicRole(w, r, "postcare.task_action", identity.Roles.CanOperate)
	if !ok {
		return
	}
	taskID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || taskID <= 0 {
		reject(w, fault.CodeInvalidForm, "postcare.task_action", http.StatusBadRequest)
		return
	}
	action := strings.TrimSpace(r.PathValue("action"))
	status := ""
	switch action {
	case "sent":
		status = appointments.PostCareStatusSent
	case "dismiss":
		status = appointments.PostCareStatusDismissed
	default:
		reject(w, fault.CodeResourceNotFound, "postcare.task_action", http.StatusNotFound)
		return
	}
	task, err := a.appointments.UpdatePostCareTaskStatus(r.Context(), account.ClinicID, account.AccountID, taskID, status)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "postcare.task_action", err)
		return
	}
	_ = r.ParseForm()
	if r.Header.Get("HX-Request") == "true" && r.PostForm.Get("from") == "appointment" {
		v, vErr := a.buildAppointmentDetailView(r, account, task.AppointmentID, r.PostForm.Get("filter_view"), r.PostForm.Get("filter_date"), 0)
		if vErr != nil {
			unavailable(w, fault.CodeDatabaseQueryFailed, "appointments.detail", vErr)
			return
		}
		v.Notice = "Tarefa atualizada."
		setHXTriggerAfterSwap(w, false, "Tarefa atualizada.", "success")
		renderFragment(w, http.StatusOK, "appointment-detail-card", v)
		return
	}
	if r.PostForm.Get("from") == "appointment" {
		http.Redirect(w, r, "/appointments/"+strconv.FormatInt(task.AppointmentID, 10), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/notifications", http.StatusSeeOther)
}

func (a *app) publicBookingPage(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	pc, err := a.appointments.GetPublicClinicBySlug(r.Context(), slug)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "booking.public", err)
		return
	}
	loc := dashboard.LoadLocation(pc.Timezone)
	defaultDate := time.Now().In(loc).Format("2006-01-02")
	var svcID, profID int64
	if len(pc.Services) > 0 {
		svcID = pc.Services[0].ID
	}
	if len(pc.Professionals) > 0 {
		profID = pc.Professionals[0].ID
	}
	var slots []appointments.TimeSlot
	if svcID > 0 && profID > 0 {
		slots, _ = a.appointments.AvailableSlots(r.Context(), pc.ClinicID, profID, svcID, defaultDate)
	}
	renderFragment(w, http.StatusOK, "public-booking", view{
		PublicBooking: &PublicBookingView{
			Clinic:       pc,
			DefaultDate:  defaultDate,
			SelectedDate: defaultDate,
			ServiceID:    svcID,
			ProfID:       profID,
			Slots:        slots,
		},
	})
}

func (a *app) publicBookingSlots(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	pc, err := a.appointments.GetPublicClinicBySlug(r.Context(), slug)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "booking.slots", err)
		return
	}
	q := r.URL.Query()
	date := strings.TrimSpace(q.Get("date"))
	svcID, _ := strconv.ParseInt(strings.TrimSpace(q.Get("service_id")), 10, 64)
	profID, _ := strconv.ParseInt(strings.TrimSpace(q.Get("professional_id")), 10, 64)
	slots, err := a.appointments.AvailableSlots(r.Context(), pc.ClinicID, profID, svcID, date)
	if err != nil {
		renderFragment(w, http.StatusOK, "public-booking-slots", view{
			PublicBooking: &PublicBookingView{
				Clinic:       pc,
				SelectedDate: date,
				ServiceID:    svcID,
				ProfID:       profID,
				ErrorMsg:     "Selecione serviço, profissional e uma data válida para ver horários livres.",
			},
		})
		return
	}
	renderFragment(w, http.StatusOK, "public-booking-slots", view{
		PublicBooking: &PublicBookingView{
			Clinic:       pc,
			SelectedDate: date,
			ServiceID:    svcID,
			ProfID:       profID,
			Slots:        slots,
		},
	})
}

func (a *app) publicBookingSubmit(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(r.PathValue("slug"))
	pc, err := a.appointments.GetPublicClinicBySlug(r.Context(), slug)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) {
			respond(w, fe)
			return
		}
		unavailable(w, fault.CodeDatabaseQueryFailed, "booking.submit", err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil {
		reject(w, fault.CodeInvalidForm, "booking.submit", http.StatusBadRequest)
		return
	}
	svcID, _ := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("service_id")), 10, 64)
	profID, _ := strconv.ParseInt(strings.TrimSpace(r.PostForm.Get("professional_id")), 10, 64)
	date := strings.TrimSpace(r.PostForm.Get("date"))
	startTime := strings.TrimSpace(r.PostForm.Get("start_time"))
	res, err := a.appointments.BookPublic(r.Context(), slug, appointments.PublicBookInput{
		ServiceID:      svcID,
		ProfessionalID: profID,
		Date:           date,
		StartTime:      startTime,
		ClientName:     r.PostForm.Get("client_name"),
		ClientPhone:    r.PostForm.Get("client_phone"),
		ClientEmail:    r.PostForm.Get("client_email"),
		Notes:          r.PostForm.Get("notes"),
	})
	if err != nil {
		var fe *fault.Error
		msg := "Não foi possível confirmar este horário. Tente novamente."
		status := http.StatusBadRequest
		if errors.As(err, &fe) {
			msg = publicMessage(fe.Code, fe.Status)
			status = fe.Status
		}
		slots, _ := a.appointments.AvailableSlots(r.Context(), pc.ClinicID, profID, svcID, date)
		renderFragment(w, status, "public-booking", view{
			PublicBooking: &PublicBookingView{
				Clinic:       pc,
				DefaultDate:  date,
				SelectedDate: date,
				ServiceID:    svcID,
				ProfID:       profID,
				Slots:        slots,
				ErrorMsg:     msg,
			},
		})
		return
	}

	var depositView *ChargeView
	if res.RequireDeposit && res.DepositCents > 0 {
		if idem, kErr := newIdempotencyKey(); kErr == nil {
			if ch, cErr := a.payments.CreateAppointmentDepositCharge(r.Context(), pc.ClinicID, 0, payments.CreateAppointmentDepositInput{
				AppointmentID:  res.AppointmentID,
				AmountCents:    res.DepositCents,
				Description:    "Sinal - " + res.ServiceName,
				IdempotencyKey: idem,
			}); cErr == nil {
				cv := a.buildChargeView(ch, pc.Timezone, "", "")
				depositView = &cv
			}
		}
	}

	renderFragment(w, http.StatusOK, "public-booking", view{
		PublicBooking: &PublicBookingView{
			Clinic:  pc,
			Result:  &res,
			Deposit: depositView,
		},
	})
}
