package appointments

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"estetica/internal/clients"
	"estetica/internal/dashboard"
	"estetica/internal/platform/fault"
	"github.com/lib/pq"
)

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,47}$`)

// BookingSettings controls a clinic's public self-booking portal (/book/{slug}).
type BookingSettings struct {
	ClinicID       int64
	Slug           string
	Enabled        bool
	WorkStartMin   int // minutes since midnight local time (default 540 = 09:00)
	WorkEndMin     int // minutes since midnight local time (default 1080 = 18:00)
	SlotStepMin    int // 15, 20, 30, 45 or 60
	WorkWeekdays   []int
	RequireDeposit bool
	DepositCents   int64
	UpdatedAt      time.Time
}

// PublicService exposes only non-PII catalog service metadata.
type PublicService struct {
	ID              int64
	Name            string
	PriceCents      int64
	DurationMinutes int
}

// PublicProfessional exposes only active professional names for booking.
type PublicProfessional struct {
	ID   int64
	Name string
}

// PublicClinic holds the public portal view for a clinic slug.
type PublicClinic struct {
	ClinicID      int64
	ClinicName    string
	Timezone      string
	Settings      BookingSettings
	Services      []PublicService
	Professionals []PublicProfessional
}

// TimeSlot represents a bookable local interval.
type TimeSlot struct {
	Date       string // YYYY-MM-DD
	StartValue string // HH:MM
	EndValue   string // HH:MM
	StartAt    time.Time
	EndAt      time.Time
}

// PublicBookInput captures a self-booking submission from /book/{slug}.
type PublicBookInput struct {
	ServiceID      int64
	ProfessionalID int64
	Date           string // YYYY-MM-DD
	StartTime      string // HH:MM
	ClientName     string
	ClientPhone    string
	ClientEmail    string
	Notes          string
}

// PublicBookResult summarizes a confirmed public booking.
type PublicBookResult struct {
	AppointmentID    int64
	ClinicID         int64
	ClinicName       string
	ServiceName      string
	ProfessionalName string
	StartLabel       string
	EndLabel         string
	RequireDeposit   bool
	DepositCents     int64
}

// DefaultBookingSettings returns sensible working-hours defaults before a clinic configures its slug.
func DefaultBookingSettings(clinicID int64) BookingSettings {
	return BookingSettings{
		ClinicID:     clinicID,
		WorkStartMin: 540,
		WorkEndMin:   1080,
		SlotStepMin:  30,
		WorkWeekdays: []int{1, 2, 3, 4, 5, 6},
	}
}

// NormalizeSlug validates a URL-safe clinic slug (lowercase alphanumeric and hyphens, 3..48 chars).
func NormalizeSlug(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	return s, slugPattern.MatchString(s)
}

func validateBookingSettings(in BookingSettings) (BookingSettings, error) {
	const op = "appointments.validate_booking_settings"
	slug, ok := NormalizeSlug(in.Slug)
	if !ok {
		return BookingSettings{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	in.Slug = slug
	if in.WorkStartMin < 0 || in.WorkStartMin >= 1440 || in.WorkEndMin <= in.WorkStartMin || in.WorkEndMin > 1440 {
		return BookingSettings{}, fault.New(fault.CodeInvalidSchedule, op, 400, nil)
	}
	switch in.SlotStepMin {
	case 15, 20, 30, 45, 60:
	default:
		return BookingSettings{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	seen := map[int]bool{}
	var days []int
	for _, d := range in.WorkWeekdays {
		if d >= 1 && d <= 7 && !seen[d] {
			seen[d] = true
			days = append(days, d)
		}
	}
	if len(days) == 0 {
		return BookingSettings{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	slices.Sort(days)
	in.WorkWeekdays = days
	if in.DepositCents < 0 {
		return BookingSettings{}, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	if !in.RequireDeposit {
		in.DepositCents = 0
	} else if in.DepositCents == 0 {
		return BookingSettings{}, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	return in, nil
}

// GetBookingSettings returns the clinic's self-booking configuration (or defaults if unset).
func (s Store) GetBookingSettings(ctx context.Context, clinicID int64) (BookingSettings, bool, error) {
	const op = "appointments.get_booking_settings"
	var out BookingSettings
	var days pq.Int64Array
	err := s.db.QueryRowContext(
		ctx,
		`SELECT clinic_id, slug, enabled, work_start_min, work_end_min, slot_step_min, work_weekdays, require_deposit, deposit_cents, updated_at
		 FROM clinic_booking_settings
		 WHERE clinic_id=$1`,
		clinicID,
	).Scan(&out.ClinicID, &out.Slug, &out.Enabled, &out.WorkStartMin, &out.WorkEndMin, &out.SlotStepMin, &days, &out.RequireDeposit, &out.DepositCents, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultBookingSettings(clinicID), false, nil
	}
	if err != nil {
		return BookingSettings{}, false, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	out.WorkWeekdays = make([]int, len(days))
	for i, d := range days {
		out.WorkWeekdays[i] = int(d)
	}
	return out, true, nil
}

// UpsertBookingSettings saves or updates the clinic's public booking portal configuration.
func (s Store) UpsertBookingSettings(ctx context.Context, clinicID, actorID int64, in BookingSettings) (BookingSettings, error) {
	const op = "appointments.upsert_booking_settings"
	clean, err := validateBookingSettings(in)
	if err != nil {
		return BookingSettings{}, err
	}
	days := make([]int64, len(clean.WorkWeekdays))
	for i, d := range clean.WorkWeekdays {
		days[i] = int64(d)
	}
	now := s.now().UTC()
	var out BookingSettings
	var outDays pq.Int64Array
	err = s.db.QueryRowContext(
		ctx,
		`INSERT INTO clinic_booking_settings(clinic_id, slug, enabled, work_start_min, work_end_min, slot_step_min, work_weekdays, require_deposit, deposit_cents, updated_at)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		 ON CONFLICT (clinic_id) DO UPDATE
		 SET slug = EXCLUDED.slug,
		     enabled = EXCLUDED.enabled,
		     work_start_min = EXCLUDED.work_start_min,
		     work_end_min = EXCLUDED.work_end_min,
		     slot_step_min = EXCLUDED.slot_step_min,
		     work_weekdays = EXCLUDED.work_weekdays,
		     require_deposit = EXCLUDED.require_deposit,
		     deposit_cents = EXCLUDED.deposit_cents,
		     updated_at = EXCLUDED.updated_at
		 RETURNING clinic_id, slug, enabled, work_start_min, work_end_min, slot_step_min, work_weekdays, require_deposit, deposit_cents, updated_at`,
		clinicID, clean.Slug, clean.Enabled, clean.WorkStartMin, clean.WorkEndMin, clean.SlotStepMin, pq.Array(days), clean.RequireDeposit, clean.DepositCents, now,
	).Scan(&out.ClinicID, &out.Slug, &out.Enabled, &out.WorkStartMin, &out.WorkEndMin, &out.SlotStepMin, &outDays, &out.RequireDeposit, &out.DepositCents, &out.UpdatedAt)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return BookingSettings{}, fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
		}
		return BookingSettings{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	out.WorkWeekdays = make([]int, len(outDays))
	for i, d := range outDays {
		out.WorkWeekdays[i] = int(d)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	_, _ = s.db.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1,$2,'booking_settings.updated','clinic_booking_settings',$1)`,
		clinicID, actor,
	)
	return out, nil
}

// GetPublicClinicBySlug loads public portal metadata when enabled. Returns 404 when missing or disabled.
func (s Store) GetPublicClinicBySlug(ctx context.Context, rawSlug string) (PublicClinic, error) {
	const op = "appointments.public_clinic"
	slug, ok := NormalizeSlug(rawSlug)
	if !ok {
		return PublicClinic{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	var pc PublicClinic
	var days pq.Int64Array
	err := s.db.QueryRowContext(
		ctx,
		`SELECT c.id, c.name, c.timezone,
		        b.clinic_id, b.slug, b.enabled, b.work_start_min, b.work_end_min, b.slot_step_min, b.work_weekdays, b.require_deposit, b.deposit_cents, b.updated_at
		 FROM clinic_booking_settings b
		 JOIN clinics c ON c.id = b.clinic_id AND c.active
		 WHERE b.slug = $1 AND b.enabled = true`,
		slug,
	).Scan(
		&pc.ClinicID, &pc.ClinicName, &pc.Timezone,
		&pc.Settings.ClinicID, &pc.Settings.Slug, &pc.Settings.Enabled, &pc.Settings.WorkStartMin, &pc.Settings.WorkEndMin,
		&pc.Settings.SlotStepMin, &days, &pc.Settings.RequireDeposit, &pc.Settings.DepositCents, &pc.Settings.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return PublicClinic{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return PublicClinic{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	pc.Settings.WorkWeekdays = make([]int, len(days))
	for i, d := range days {
		pc.Settings.WorkWeekdays[i] = int(d)
	}

	sRows, err := s.db.QueryContext(
		ctx,
		`SELECT id, name, price_cents, duration_minutes
		 FROM catalog_items
		 WHERE clinic_id=$1 AND kind='service' AND active=true AND duration_minutes > 0
		 ORDER BY name ASC, id ASC`,
		pc.ClinicID,
	)
	if err != nil {
		return PublicClinic{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer sRows.Close()
	for sRows.Next() {
		var sv PublicService
		if err := sRows.Scan(&sv.ID, &sv.Name, &sv.PriceCents, &sv.DurationMinutes); err != nil {
			return PublicClinic{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		pc.Services = append(pc.Services, sv)
	}
	if err := sRows.Err(); err != nil {
		return PublicClinic{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	pRows, err := s.db.QueryContext(
		ctx,
		`SELECT id, name
		 FROM professionals
		 WHERE clinic_id=$1 AND active=true
		 ORDER BY name ASC, id ASC`,
		pc.ClinicID,
	)
	if err != nil {
		return PublicClinic{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer pRows.Close()
	for pRows.Next() {
		var pr PublicProfessional
		if err := pRows.Scan(&pr.ID, &pr.Name); err != nil {
			return PublicClinic{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		pc.Professionals = append(pc.Professionals, pr)
	}
	return pc, pRows.Err()
}

func isoWeekday(w time.Weekday) int {
	if w == time.Sunday {
		return 7
	}
	return int(w)
}

// AvailableSlots returns non-overlapping future booking slots for a given service, professional, and clinic-local date.
func (s Store) AvailableSlots(ctx context.Context, clinicID, professionalID, serviceID int64, localDate string) ([]TimeSlot, error) {
	const op = "appointments.available_slots"
	localDate = strings.TrimSpace(localDate)
	day, err := time.Parse("2006-01-02", localDate)
	if err != nil {
		return nil, fault.New(fault.CodeInvalidSchedule, op, 400, nil)
	}
	cfg, ok, err := s.GetBookingSettings(ctx, clinicID)
	if err != nil {
		return nil, err
	}
	if !ok || !cfg.Enabled {
		return nil, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	var tz string
	if err := s.db.QueryRowContext(ctx, `SELECT timezone FROM clinics WHERE id=$1 AND active`, clinicID).Scan(&tz); err != nil {
		return nil, fault.New(fault.CodeResourceNotFound, op, 404, err)
	}
	var duration int
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT duration_minutes FROM catalog_items WHERE clinic_id=$1 AND id=$2 AND kind='service' AND active=true`,
		clinicID, serviceID,
	).Scan(&duration); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fault.New(fault.CodeInactiveReference, op, 404, nil)
		}
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if duration <= 0 {
		return nil, fault.New(fault.CodeInvalidCatalogItem, op, 400, nil)
	}
	var profActive bool
	if err := s.db.QueryRowContext(ctx, `SELECT active FROM professionals WHERE clinic_id=$1 AND id=$2`, clinicID, professionalID).Scan(&profActive); err != nil || !profActive {
		return nil, fault.New(fault.CodeInactiveReference, op, 404, nil)
	}

	loc := dashboard.LoadLocation(tz)
	dayStart := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	if !slices.Contains(cfg.WorkWeekdays, isoWeekday(dayStart.Weekday())) {
		return []TimeSlot{}, nil
	}
	dayEnd := dayStart.AddDate(0, 0, 1)

	rows, err := s.db.QueryContext(
		ctx,
		`SELECT start_at, end_at FROM appointments
		 WHERE clinic_id=$1 AND professional_id=$2
		   AND status IN ('scheduled', 'confirmed', 'waiting', 'in_progress')
		   AND start_at < $4 AND end_at > $3`,
		clinicID, professionalID, dayStart.UTC(), dayEnd.UTC(),
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	type busySpan struct{ start, end time.Time }
	var busy []busySpan
	for rows.Next() {
		var bs busySpan
		if err := rows.Scan(&bs.start, &bs.end); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		busy = append(busy, bs)
	}
	if err := rows.Err(); err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	now := s.now().UTC()
	var slots []TimeSlot
	for min := cfg.WorkStartMin; min+duration <= cfg.WorkEndMin; min += cfg.SlotStepMin {
		startLocal := dayStart.Add(time.Duration(min) * time.Minute)
		endLocal := startLocal.Add(time.Duration(duration) * time.Minute)
		if !startLocal.UTC().After(now) {
			continue
		}
		conflict := false
		for _, bs := range busy {
			if bs.start.Before(endLocal.UTC()) && bs.end.After(startLocal.UTC()) {
				conflict = true
				break
			}
		}
		if conflict {
			continue
		}
		slots = append(slots, TimeSlot{
			Date:       localDate,
			StartValue: startLocal.Format("15:04"),
			EndValue:   endLocal.Format("15:04"),
			StartAt:    startLocal.UTC(),
			EndAt:      endLocal.UTC(),
		})
	}
	return slots, nil
}

// BookPublic creates a client (or reuses an existing active client matching phone) and books an available slot.
func (s Store) BookPublic(ctx context.Context, rawSlug string, in PublicBookInput) (PublicBookResult, error) {
	const op = "appointments.book_public"
	pc, err := s.GetPublicClinicBySlug(ctx, rawSlug)
	if err != nil {
		return PublicBookResult{}, err
	}
	name := strings.TrimSpace(in.ClientName)
	if len(name) < 2 || len(name) > 120 {
		return PublicBookResult{}, fault.New(fault.CodeNameRequired, op, 400, nil)
	}
	phone, err := clients.NormalizePhone(in.ClientPhone)
	if err != nil {
		return PublicBookResult{}, err
	}
	email := strings.ToLower(strings.TrimSpace(in.ClientEmail))
	if len(email) > 180 {
		return PublicBookResult{}, fault.New(fault.CodeInvalidEmail, op, 400, nil)
	}
	slots, err := s.AvailableSlots(ctx, pc.ClinicID, in.ProfessionalID, in.ServiceID, in.Date)
	if err != nil {
		return PublicBookResult{}, err
	}
	var chosen *TimeSlot
	startVal := strings.TrimSpace(in.StartTime)
	for i := range slots {
		if slots[i].StartValue == startVal {
			chosen = &slots[i]
			break
		}
	}
	if chosen == nil {
		return PublicBookResult{}, fault.New(fault.CodeScheduleConflict, op, 409, nil)
	}

	var clientID int64
	err = s.db.QueryRowContext(
		ctx,
		`SELECT id FROM clients WHERE clinic_id=$1 AND phone_e164=$2 AND active=true ORDER BY id ASC LIMIT 1`,
		pc.ClinicID, phone,
	).Scan(&clientID)
	if errors.Is(err, sql.ErrNoRows) {
		clientID, err = clients.NewStore(s.db).Create(ctx, pc.ClinicID, 0, clients.Input{
			Name:             name,
			Phone:            phone,
			Email:            email,
			PreferredChannel: "whatsapp",
		})
	}
	if err != nil {
		return PublicBookResult{}, err
	}

	notes := strings.TrimSpace(in.Notes)
	if len(notes) > 500 {
		notes = notes[:500]
	}
	idem := fmt.Sprintf("pub:%d:%d:%d:%d:%s:%s", pc.ClinicID, clientID, in.ProfessionalID, in.ServiceID, chosen.Date, chosen.StartValue)
	apptID, err := s.Book(ctx, pc.ClinicID, 0, BookInput{
		ClientID:       clientID,
		ProfessionalID: in.ProfessionalID,
		ServiceID:      in.ServiceID,
		StartAt:        chosen.StartAt,
		EndAt:          chosen.EndAt,
		Notes:          notes,
		IdempotencyKey: idem,
	})
	if err != nil {
		return PublicBookResult{}, err
	}

	svcName := ""
	for _, sv := range pc.Services {
		if sv.ID == in.ServiceID {
			svcName = sv.Name
			break
		}
	}
	profName := ""
	for _, pr := range pc.Professionals {
		if pr.ID == in.ProfessionalID {
			profName = pr.Name
			break
		}
	}
	loc := dashboard.LoadLocation(pc.Timezone)
	return PublicBookResult{
		AppointmentID:    apptID,
		ClinicID:         pc.ClinicID,
		ClinicName:       pc.ClinicName,
		ServiceName:      svcName,
		ProfessionalName: profName,
		StartLabel:       chosen.StartAt.In(loc).Format("02/01/2006 15:04"),
		EndLabel:         chosen.EndAt.In(loc).Format("15:04"),
		RequireDeposit:   pc.Settings.RequireDeposit && pc.Settings.DepositCents > 0,
		DepositCents:     pc.Settings.DepositCents,
	}, nil
}
