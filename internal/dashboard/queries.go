package dashboard

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
)

const (
	FreshnessFresh       = "fresh"
	FreshnessUpdating    = "updating"
	FreshnessStale       = "stale"
	FreshnessUnavailable = "unavailable"
)

type UpcomingAppointment struct {
	ID               int64
	ClientName       string
	ServiceName      string
	ProfessionalName string
	StartAt          time.Time
	Status           string
}

type ClinicDashboard struct {
	Month                string
	LocalDate            string
	Freshness            string
	RefreshedAt          *time.Time
	TodayScheduled       int
	TodayAttended        int
	TodayCompleted       int
	TodayNoShow          int
	TodayCancelled       int
	MonthScheduled       int
	MonthAttended        int
	MonthCompleted       int
	MonthNoShow          int
	MonthCancelled       int
	MonthSalesCount      int
	MonthDistinctBuyers  int
	MonthBilledCents     int64
	MonthReceivedCents   int64
	MonthRefundedCents   int64
	MonthReceivableCents int64
	MonthOverdueCents    int64
	OpenAlerts           int
	ActiveCampaigns      int
	Upcoming             []UpcomingAppointment
}

type AdminDashboard struct {
	Month              string
	Freshness          string
	RefreshedAt        *time.Time
	ActiveClinics      int
	InactiveClinics    int
	ActiveMembers      int
	ActiveUsers        int
	AppointmentsTotal  int
	AttendedTotal      int
	CompletedTotal     int
	BilledCents        int64
	ReceivedCents      int64
	ReceivableCents    int64
	OutboxQueued       int
	OutboxFailed       int
	OutboxUnknown      int
	OldestQueuedAgeSec int64
}

type AdminClinicRow struct {
	ID                  int64
	Name                string
	Active              bool
	CreatedAt           time.Time
	MemberCount         int
	MonthlyAppointments int
}

type AdminClinicPage struct {
	Items      []AdminClinicRow
	Limit      int
	HasPrev    bool
	HasNext    bool
	PrevCursor string
	NextCursor string
}

func computeFreshness(hasSnapshot bool, refreshedAt time.Time, dirtyPending int, status string, now time.Time, maxAge time.Duration) string {
	if !hasSnapshot {
		return FreshnessUnavailable
	}
	if status == "error" {
		return FreshnessStale
	}
	if dirtyPending > 0 {
		return FreshnessUpdating
	}
	if now.Sub(refreshedAt) > maxAge {
		return FreshnessStale
	}
	return FreshnessFresh
}

// GetClinicDashboard reads exclusively from precomputed projections plus bounded indexed upcoming rows.
// It issues exactly 2 SELECT statements inside a read-only REPEATABLE READ transaction and never
// aggregates historical fact tables on GET.
func GetClinicDashboard(ctx context.Context, db *sql.DB, clinicID int64, timezone, month string, now time.Time, includeFinance bool) (ClinicDashboard, error) {
	if now.IsZero() {
		now = time.Now()
	}
	loc := LoadLocation(timezone)
	localNow := now.In(loc)
	todayKey := localNow.Format("2006-01-02")
	var mStart time.Time
	var err error
	if strings.TrimSpace(month) == "" {
		mStart = time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, loc)
		month = mStart.Format("2006-01")
	} else {
		mStart, err = time.ParseInLocation("2006-01", month, loc)
		if err != nil {
			return ClinicDashboard{}, fault.New(fault.CodeInvalidForm, "dashboard.clinic", 400, err)
		}
	}
	monthStartKey := mStart.Format("2006-01-02")
	scopeKey := strconv.FormatInt(clinicID, 10)

	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return ClinicDashboard{}, fault.New(fault.CodeTransactionBeginFailed, "dashboard.clinic", 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	out := ClinicDashboard{Month: month, LocalDate: todayKey}
	var refreshed sql.NullTime
	var refStatus sql.NullString
	var dirtyPending int
	// SELECT #1: consolidated projection + refresh state + open alerts + active campaigns.
	err = tx.QueryRowContext(
		ctx,
		`WITH d AS (
		   SELECT appointments_scheduled, appointments_attended, appointments_completed, appointments_no_show, appointments_cancelled
		   FROM dashboard_clinic_daily WHERE clinic_id=$1 AND local_date=$2::date
		 ),
		 m AS (
		   SELECT appointments_scheduled, appointments_attended, appointments_completed, appointments_no_show, appointments_cancelled,
		          sales_count, distinct_buyers, billed_cents, received_cents, refunded_cents, receivable_cents, overdue_cents
		   FROM dashboard_clinic_monthly WHERE clinic_id=$1 AND month_start=$3::date
		 ),
		 rs AS (
		   SELECT refreshed_at, status FROM dashboard_refresh_state
		   WHERE projection_kind=$4 AND scope_key=$5 AND bucket_key=$3::text
		 ),
		 dq AS (
		   SELECT COUNT(*)::int AS cnt FROM dashboard_dirty
		   WHERE scope_key=$5 AND projection_kind IN ($4, $6) AND bucket_key IN ($2::text, $3::text)
		 ),
		 al AS (
		   SELECT COUNT(*)::int AS cnt FROM alerts
		   WHERE clinic_id=$1 AND (status='open' OR (status='snoozed' AND snoozed_until <= $7))
		 ),
		 cp AS (
		   SELECT COUNT(*)::int AS cnt FROM campaigns
		   WHERE clinic_id=$1 AND status='active'
		 )
		 SELECT
		   COALESCE((SELECT appointments_scheduled FROM d), 0),
		   COALESCE((SELECT appointments_attended FROM d), 0),
		   COALESCE((SELECT appointments_completed FROM d), 0),
		   COALESCE((SELECT appointments_no_show FROM d), 0),
		   COALESCE((SELECT appointments_cancelled FROM d), 0),
		   COALESCE((SELECT appointments_scheduled FROM m), 0),
		   COALESCE((SELECT appointments_attended FROM m), 0),
		   COALESCE((SELECT appointments_completed FROM m), 0),
		   COALESCE((SELECT appointments_no_show FROM m), 0),
		   COALESCE((SELECT appointments_cancelled FROM m), 0),
		   COALESCE((SELECT sales_count FROM m), 0),
		   COALESCE((SELECT distinct_buyers FROM m), 0),
		   COALESCE((SELECT billed_cents FROM m), 0),
		   COALESCE((SELECT received_cents FROM m), 0),
		   COALESCE((SELECT refunded_cents FROM m), 0),
		   COALESCE((SELECT receivable_cents FROM m), 0),
		   COALESCE((SELECT overdue_cents FROM m), 0),
		   (SELECT refreshed_at FROM rs),
		   (SELECT status FROM rs),
		   (SELECT cnt FROM dq),
		   (SELECT cnt FROM al),
		   (SELECT cnt FROM cp)`,
		clinicID, todayKey, monthStartKey, KindClinicMonthly, scopeKey, KindClinicDaily, now.UTC(),
	).Scan(
		&out.TodayScheduled, &out.TodayAttended, &out.TodayCompleted, &out.TodayNoShow, &out.TodayCancelled,
		&out.MonthScheduled, &out.MonthAttended, &out.MonthCompleted, &out.MonthNoShow, &out.MonthCancelled,
		&out.MonthSalesCount, &out.MonthDistinctBuyers,
		&out.MonthBilledCents, &out.MonthReceivedCents, &out.MonthRefundedCents, &out.MonthReceivableCents, &out.MonthOverdueCents,
		&refreshed, &refStatus, &dirtyPending, &out.OpenAlerts, &out.ActiveCampaigns,
	)
	if err != nil {
		return ClinicDashboard{}, fault.New(fault.CodeDatabaseQueryFailed, "dashboard.clinic", 503, err)
	}
	if refreshed.Valid {
		t := refreshed.Time
		out.RefreshedAt = &t
	}
	out.Freshness = computeFreshness(refreshed.Valid, refreshed.Time, dirtyPending, refStatus.String, now.UTC(), 30*time.Second)

	// Strictly omit monetary fields for non-finance roles.
	if !includeFinance {
		out.MonthBilledCents = 0
		out.MonthReceivedCents = 0
		out.MonthRefundedCents = 0
		out.MonthReceivableCents = 0
		out.MonthOverdueCents = 0
	}

	// SELECT #2: bounded indexed upcoming appointments (LIMIT 10).
	rows, err := tx.QueryContext(
		ctx,
		`SELECT a.id, c.name, i.name, p.name, a.start_at, a.status
		 FROM appointments a
		 JOIN clients c ON c.clinic_id = a.clinic_id AND c.id = a.client_id
		 JOIN catalog_items i ON i.clinic_id = a.clinic_id AND i.id = a.service_id
		 JOIN professionals p ON p.clinic_id = a.clinic_id AND p.id = a.professional_id
		 WHERE a.clinic_id=$1 AND a.start_at >= $2 AND a.status IN ('scheduled','confirmed','waiting','in_progress')
		 ORDER BY a.start_at ASC, a.id ASC
		 LIMIT 10`,
		clinicID, now.UTC(),
	)
	if err != nil {
		return ClinicDashboard{}, fault.New(fault.CodeDatabaseQueryFailed, "dashboard.clinic_upcoming", 503, err)
	}
	defer rows.Close()
	for rows.Next() {
		var u UpcomingAppointment
		if err := rows.Scan(&u.ID, &u.ClientName, &u.ServiceName, &u.ProfessionalName, &u.StartAt, &u.Status); err != nil {
			return ClinicDashboard{}, fault.New(fault.CodeDatabaseQueryFailed, "dashboard.clinic_upcoming", 503, err)
		}
		out.Upcoming = append(out.Upcoming, u)
	}
	if err := rows.Err(); err != nil {
		return ClinicDashboard{}, fault.New(fault.CodeDatabaseQueryFailed, "dashboard.clinic_upcoming", 503, err)
	}
	return out, nil
}

// GetAdminDashboard reads global precomputed aggregates with zero PII and zero per-clinic finance.
// It issues exactly 2 SELECT statements regardless of clinic count.
func GetAdminDashboard(ctx context.Context, db *sql.DB, month string, now time.Time, includeFinance bool) (AdminDashboard, error) {
	if now.IsZero() {
		now = time.Now()
	}
	var mStart time.Time
	var err error
	if strings.TrimSpace(month) == "" {
		uNow := now.UTC()
		mStart = time.Date(uNow.Year(), uNow.Month(), 1, 0, 0, 0, 0, time.UTC)
		month = mStart.Format("2006-01")
	} else {
		mStart, err = time.Parse("2006-01", month)
		if err != nil {
			return AdminDashboard{}, fault.New(fault.CodeInvalidForm, "dashboard.admin", 400, err)
		}
	}
	periodStart := mStart.Format("2006-01-02")

	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return AdminDashboard{}, fault.New(fault.CodeTransactionBeginFailed, "dashboard.admin", 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	out := AdminDashboard{Month: month}
	var refreshed sql.NullTime
	var refStatus sql.NullString
	var dirtyPending int
	var oldestQueued sql.NullTime
	// SELECT #1: admin period projection + refresh state + dirty count + outbox health.
	err = tx.QueryRowContext(
		ctx,
		`WITH ap AS (
		   SELECT active_clinics, inactive_clinics, active_members,
		          appointments_total, attended_total, completed_total,
		          billed_cents, received_cents, receivable_cents
		   FROM dashboard_admin_period
		   WHERE period_kind='monthly' AND period_start=$1::date AND dimension_key='all'
		 ),
		 rs AS (
		   SELECT refreshed_at, status FROM dashboard_refresh_state
		   WHERE projection_kind=$2 AND scope_key='monthly' AND bucket_key=$1::text
		 ),
		 dq AS (
		   SELECT COUNT(*)::int AS cnt FROM dashboard_dirty
		   WHERE projection_kind=$2 AND scope_key='monthly' AND bucket_key=$1::text
		 ),
		 ob AS (
		   SELECT
		     COUNT(*) FILTER (WHERE status='queued')::int AS q,
		     COUNT(*) FILTER (WHERE status='failed')::int AS f,
		     COUNT(*) FILTER (WHERE status='unknown')::int AS u,
		     MIN(created_at) FILTER (WHERE status='queued') AS oldest
		   FROM email_outbox
		 )
		 SELECT
		   COALESCE((SELECT active_clinics FROM ap), 0),
		   COALESCE((SELECT inactive_clinics FROM ap), 0),
		   COALESCE((SELECT active_members FROM ap), 0),
		   COALESCE((SELECT appointments_total FROM ap), 0),
		   COALESCE((SELECT attended_total FROM ap), 0),
		   COALESCE((SELECT completed_total FROM ap), 0),
		   COALESCE((SELECT billed_cents FROM ap), 0),
		   COALESCE((SELECT received_cents FROM ap), 0),
		   COALESCE((SELECT receivable_cents FROM ap), 0),
		   (SELECT refreshed_at FROM rs),
		   (SELECT status FROM rs),
		   (SELECT cnt FROM dq),
		   COALESCE((SELECT q FROM ob), 0),
		   COALESCE((SELECT f FROM ob), 0),
		   COALESCE((SELECT u FROM ob), 0),
		   (SELECT oldest FROM ob)`,
		periodStart, KindAdminPeriod,
	).Scan(
		&out.ActiveClinics, &out.InactiveClinics, &out.ActiveMembers,
		&out.AppointmentsTotal, &out.AttendedTotal, &out.CompletedTotal,
		&out.BilledCents, &out.ReceivedCents, &out.ReceivableCents,
		&refreshed, &refStatus, &dirtyPending,
		&out.OutboxQueued, &out.OutboxFailed, &out.OutboxUnknown, &oldestQueued,
	)
	if err != nil {
		return AdminDashboard{}, fault.New(fault.CodeDatabaseQueryFailed, "dashboard.admin", 503, err)
	}
	if refreshed.Valid {
		t := refreshed.Time
		out.RefreshedAt = &t
	}
	if oldestQueued.Valid {
		age := int64(now.UTC().Sub(oldestQueued.Time).Seconds())
		if age > 0 {
			out.OldestQueuedAgeSec = age
		}
	}
	out.Freshness = computeFreshness(refreshed.Valid, refreshed.Time, dirtyPending, refStatus.String, now.UTC(), 60*time.Second)

	if !includeFinance {
		out.BilledCents = 0
		out.ReceivedCents = 0
		out.ReceivableCents = 0
	}

	// SELECT #2: distinct active accounts with valid full sessions (zero PII).
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(DISTINCT account) FROM sessions WHERE expires > $1 AND pending = false AND clinic_id IS NOT NULL`,
		now.UTC(),
	).Scan(&out.ActiveUsers); err != nil {
		return AdminDashboard{}, fault.New(fault.CodeDatabaseQueryFailed, "dashboard.admin_users", 503, err)
	}
	return out, nil
}

// ListAdminClinics returns a cursor-paginated list of clinics with aggregate operational counts only.
// No client PII or per-clinic monetary amounts are exposed.
func ListAdminClinics(ctx context.Context, db *sql.DB, codec pagination.Codec, month string, limit int, dir, cursor string) (AdminClinicPage, error) {
	const op = "dashboard.admin_clinics"
	if limit <= 0 {
		limit = pagination.DefaultLimit
	}
	if strings.TrimSpace(month) == "" {
		uNow := time.Now().UTC()
		month = time.Date(uNow.Year(), uNow.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
	}
	mStart, err := time.Parse("2006-01", month)
	if err != nil {
		return AdminClinicPage{}, fault.New(fault.CodeInvalidForm, op, 400, err)
	}
	periodStart := mStart.Format("2006-01-02")

	scope := pagination.Scope{
		List:       "admin_clinics",
		ClinicID:   0,
		RoleScope:  "platform_admin",
		Sort:       "recent",
		FilterHash: pagination.FilterHash(map[string]string{"month": month}),
	}
	var cur pagination.Cursor
	if cursor != "" {
		cur, err = codec.Decode(scope, cursor)
		if err != nil {
			return AdminClinicPage{}, err
		}
	}
	args := []any{periodStart}
	where := []string{"true"}
	backward := dir == "before"
	orderBy := "c.created_at DESC, c.id DESC"
	if cursor != "" {
		args = append(args, cur.Time, cur.ID)
		opSym := "<"
		if backward {
			opSym = ">"
			orderBy = "c.created_at ASC, c.id ASC"
		}
		where = append(where, fmt.Sprintf("(c.created_at, c.id) %s ($%d, $%d)", opSym, len(args)-1, len(args)))
	} else if backward {
		orderBy = "c.created_at ASC, c.id ASC"
	}
	args = append(args, limit+1)
	query := fmt.Sprintf(
		`SELECT c.id, c.name, c.active, c.created_at,
		        (SELECT COUNT(*)::int FROM memberships m WHERE m.clinic_id = c.id AND m.active = true),
		        COALESCE((SELECT dm.appointments_scheduled FROM dashboard_clinic_monthly dm WHERE dm.clinic_id = c.id AND dm.month_start = $1::date), 0)
		 FROM clinics c
		 WHERE %s
		 ORDER BY %s
		 LIMIT $%d`,
		strings.Join(where, " AND "), orderBy, len(args),
	)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return AdminClinicPage{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var items []AdminClinicRow
	for rows.Next() {
		var r AdminClinicRow
		if err := rows.Scan(&r.ID, &r.Name, &r.Active, &r.CreatedAt, &r.MemberCount, &r.MonthlyAppointments); err != nil {
			return AdminClinicPage{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return AdminClinicPage{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	hasExtra := len(items) > limit
	if hasExtra {
		items = items[:limit]
	}
	if backward {
		slices.Reverse(items)
	}
	page := AdminClinicPage{Items: items, Limit: limit}
	switch dir {
	case "after":
		page.HasPrev = len(items) > 0
		page.HasNext = hasExtra
	case "before":
		page.HasPrev = hasExtra
		page.HasNext = len(items) > 0
	default:
		page.HasNext = hasExtra
	}
	if page.HasPrev && len(items) > 0 {
		tok, err := codec.Encode(scope, pagination.Cursor{Time: items[0].CreatedAt, ID: items[0].ID})
		if err != nil {
			return AdminClinicPage{}, err
		}
		page.PrevCursor = tok
	}
	if page.HasNext && len(items) > 0 {
		last := items[len(items)-1]
		tok, err := codec.Encode(scope, pagination.Cursor{Time: last.CreatedAt, ID: last.ID})
		if err != nil {
			return AdminClinicPage{}, err
		}
		page.NextCursor = tok
	}
	return page, nil
}
