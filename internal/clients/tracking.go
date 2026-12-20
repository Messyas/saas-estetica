package clients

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

type TrackingFilter struct {
	Month          string // "YYYY-MM", default current month in clinic TZ
	Status         string // "active", "archived", "all"
	Sort           string // "recent", "name"
	Limit          int
	Dir            string // "", "after", "before"
	Cursor         string
	Query          string
	ProfessionalID int64
	Activity       string // "", "all", "came", "no_show", "came_without_buy", "bought_without_come", "no_buy", "bought"
	Overdue        string // "", "all", "overdue"
	Contact        string // "", "all", "no_contact", "contacted"
}

type TrackingRow struct {
	ID                int64
	Name              string
	PhoneE164         string
	Email             string
	PreferredChannel  string
	Active            bool
	CreatedAt         time.Time
	LastVisitAt       *time.Time
	NextAppointmentAt *time.Time
	CameInMonth       bool
	NoShowInMonth     bool
	BoughtInMonth     bool
	PurchasedCents    int64
	OpenBalanceCents  int64
	OverdueCents      int64
	UpcomingCents     int64
	LastContactAt     *time.Time
}

type TrackingPage struct {
	Month      string
	IsFuture   bool
	CutoffDate string
	Items      []TrackingRow
	Limit      int
	Sort       string
	HasPrev    bool
	HasNext    bool
	PrevCursor string
	NextCursor string
}

func loadClinicLocation(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		return time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

func validateTrackingFilter(f TrackingFilter, includeFinance bool) (TrackingFilter, error) {
	const op = "clients.track_month"
	if f.Limit <= 0 {
		f.Limit = pagination.DefaultLimit
	}
	if f.Sort == "" {
		f.Sort = "recent"
	}
	if !slices.Contains(AllowedSorts(), f.Sort) {
		return TrackingFilter{}, fault.New(fault.CodeInvalidSort, op, 400, nil)
	}
	f.Status = strings.TrimSpace(f.Status)
	if f.Status == "" {
		f.Status = "active"
	}
	if f.Status != "active" && f.Status != "archived" && f.Status != "all" {
		return TrackingFilter{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	f.Activity = strings.TrimSpace(f.Activity)
	switch f.Activity {
	case "", "all", "came", "no_show", "came_without_buy", "bought_without_come", "no_buy", "bought":
	default:
		return TrackingFilter{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	f.Overdue = strings.TrimSpace(f.Overdue)
	switch f.Overdue {
	case "", "all":
	case "overdue":
		if !includeFinance {
			return TrackingFilter{}, fault.New(fault.CodeForbidden, op, 403, nil)
		}
	default:
		return TrackingFilter{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	f.Contact = strings.TrimSpace(f.Contact)
	switch f.Contact {
	case "", "all", "no_contact", "contacted":
	default:
		return TrackingFilter{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	f.Query = strings.TrimSpace(f.Query)
	return f, nil
}

// TrackMonth computes CL-02 monthly client tracking with clinic-local boundaries,
// as-of historical balances, role-gated financial columns, and HMAC-signed cursor pagination.
func (s Store) TrackMonth(ctx context.Context, codec pagination.Codec, clinicID int64, timezone, roleScope string, now time.Time, includeFinance bool, f TrackingFilter) (TrackingPage, error) {
	const op = "clients.track_month"
	f, err := validateTrackingFilter(f, includeFinance)
	if err != nil {
		return TrackingPage{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	loc := loadClinicLocation(timezone)
	localNow := now.In(loc)
	curMonth := localNow.Format("2006-01")

	var mStart time.Time
	month := strings.TrimSpace(f.Month)
	if month == "" {
		mStart = time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, loc)
		month = mStart.Format("2006-01")
	} else {
		mStart, err = time.ParseInLocation("2006-01", month, loc)
		if err != nil {
			return TrackingPage{}, fault.New(fault.CodeInvalidForm, op, 400, err)
		}
	}
	mEnd := mStart.AddDate(0, 1, 0)
	isFuture := month > curMonth
	var cutoffUTC time.Time
	var cutoffLocalDate string
	var visitCutoffUTC time.Time
	switch {
	case isFuture:
		cutoffUTC = mStart.UTC()
		cutoffLocalDate = mStart.Format("2006-01-02")
		visitCutoffUTC = now.UTC()
	case month == curMonth:
		cutoffUTC = now.UTC()
		cutoffLocalDate = localNow.Format("2006-01-02")
		visitCutoffUTC = now.UTC()
	default:
		cutoffUTC = mEnd.UTC()
		cutoffLocalDate = mEnd.AddDate(0, 0, -1).Format("2006-01-02")
		visitCutoffUTC = mEnd.UTC()
	}

	scope := pagination.Scope{
		List:      "clients_month",
		ClinicID:  clinicID,
		RoleScope: roleScope,
		Sort:      f.Sort,
		FilterHash: pagination.FilterHash(map[string]string{
			"month":           month,
			"status":          f.Status,
			"q":               strings.ToLower(f.Query),
			"professional_id": strconv.FormatInt(f.ProfessionalID, 10),
			"activity":        f.Activity,
			"overdue":         f.Overdue,
			"contact":         f.Contact,
		}),
	}
	var cur pagination.Cursor
	if f.Cursor != "" {
		cur, err = codec.Decode(scope, f.Cursor)
		if err != nil {
			return TrackingPage{}, err
		}
	}

	// Base parameters $1..$7 are shared by the CTE.
	args := []any{
		clinicID,        // $1
		mStart.UTC(),    // $2
		mEnd.UTC(),      // $3
		cutoffUTC,       // $4
		cutoffLocalDate, // $5
		now.UTC(),       // $6
		visitCutoffUTC,  // $7
		isFuture,        // $8
	}
	baseWhere := []string{"c.clinic_id = $1"}
	switch f.Status {
	case "active":
		baseWhere = append(baseWhere, "c.active = true")
	case "archived":
		baseWhere = append(baseWhere, "c.active = false")
	}
	if f.ProfessionalID > 0 {
		args = append(args, f.ProfessionalID)
		pIdx := len(args)
		baseWhere = append(baseWhere, fmt.Sprintf(
			`(c.owner_professional_id = $%d
			  OR EXISTS (SELECT 1 FROM appointments ap WHERE ap.clinic_id = c.clinic_id AND ap.client_id = c.id AND ap.professional_id = $%d AND ap.start_at >= $2 AND ap.start_at < $3)
			  OR EXISTS (SELECT 1 FROM sales sl WHERE sl.clinic_id = c.clinic_id AND sl.client_id = c.id AND sl.professional_id = $%d AND sl.status = 'confirmed' AND sl.confirmed_at >= $2 AND sl.confirmed_at < $3))`,
			pIdx, pIdx, pIdx,
		))
	}
	if f.Query != "" {
		args = append(args, "%"+f.Query+"%")
		qIdx := len(args)
		baseWhere = append(baseWhere, fmt.Sprintf("(c.name ILIKE $%d OR c.phone_e164 ILIKE $%d OR c.email ILIKE $%d)", qIdx, qIdx, qIdx))
	}

	outerWhere := []string{"true"}
	switch f.Activity {
	case "came":
		outerWhere = append(outerWhere, "t.came_in_month = true")
	case "no_show":
		outerWhere = append(outerWhere, "t.no_show_in_month = true")
	case "came_without_buy":
		outerWhere = append(outerWhere, "t.came_in_month = true AND t.purchased_cents <= 0")
	case "bought_without_come":
		outerWhere = append(outerWhere, "t.purchased_cents > 0 AND t.came_in_month = false")
	case "no_buy":
		outerWhere = append(outerWhere, "t.purchased_cents <= 0")
	case "bought":
		outerWhere = append(outerWhere, "t.purchased_cents > 0")
	}
	if f.Overdue == "overdue" {
		outerWhere = append(outerWhere, "t.overdue_cents > 0")
	}
	if f.Contact == "contacted" {
		outerWhere = append(outerWhere, "t.last_contact_at IS NOT NULL")
	} else if f.Contact == "no_contact" {
		outerWhere = append(outerWhere, "t.last_contact_at IS NULL")
	}

	backward := f.Dir == "before"
	var orderBy string
	switch f.Sort {
	case "name":
		if f.Cursor != "" {
			args = append(args, cur.Text, cur.ID)
			opSym := ">"
			if backward {
				opSym = "<"
			}
			outerWhere = append(outerWhere, fmt.Sprintf("(t.name, t.id) %s ($%d, $%d)", opSym, len(args)-1, len(args)))
		}
		if backward {
			orderBy = "t.name DESC, t.id DESC"
		} else {
			orderBy = "t.name ASC, t.id ASC"
		}
	default: // "recent"
		if f.Cursor != "" {
			args = append(args, cur.Time, cur.ID)
			opSym := "<"
			if backward {
				opSym = ">"
			}
			outerWhere = append(outerWhere, fmt.Sprintf("(t.created_at, t.id) %s ($%d, $%d)", opSym, len(args)-1, len(args)))
		}
		if backward {
			orderBy = "t.created_at ASC, t.id ASC"
		} else {
			orderBy = "t.created_at DESC, t.id DESC"
		}
	}

	args = append(args, f.Limit+1)
	query := fmt.Sprintf(`
WITH base_clients AS (
  SELECT c.id, c.clinic_id, c.name, c.phone_e164, c.email, c.preferred_channel, c.active, c.created_at
  FROM clients c
  WHERE %s
),
contact_agg AS (
  SELECT ct.client_id, MAX(ct.occurred_at) AS last_contact_at
  FROM contacts ct
  WHERE ct.clinic_id = $1 AND ct.occurred_at <= $7
  GROUP BY ct.client_id
),
appt_agg AS (
  SELECT
    a.client_id,
    MAX(a.came_at) FILTER (WHERE a.came_at IS NOT NULL AND a.came_at <= $7) AS last_visit_at,
    MIN(a.start_at) FILTER (WHERE a.start_at >= $6 AND a.status IN ('scheduled','confirmed','waiting','in_progress')) AS next_appt_at,
    BOOL_OR(a.came_at IS NOT NULL AND a.came_at >= $2 AND a.came_at < $3 AND a.came_at <= $4) AS came_in_month,
    BOOL_OR(a.status = 'no_show' AND a.start_at >= $2 AND a.start_at < $3 AND a.start_at <= $4) AS no_show_in_month
  FROM appointments a
  WHERE a.clinic_id = $1
  GROUP BY a.client_id
),
adj_by_sale AS (
  SELECT
    ad.sale_id,
    COALESCE(SUM(ad.amount_cents) FILTER (WHERE ad.kind = 'return'), 0)::bigint AS return_cents,
    COALESCE(SUM(ad.amount_cents) FILTER (WHERE ad.kind = 'refund'), 0)::bigint AS refund_cents
  FROM financial_adjustments ad
  WHERE ad.clinic_id = $1 AND ad.effective_at <= $4
  GROUP BY ad.sale_id
),
sale_agg AS (
  SELECT
    s.client_id,
    COALESCE(SUM(s.net_cents - COALESCE(aj.return_cents, 0)) FILTER (WHERE s.confirmed_at >= $2 AND s.confirmed_at < $3), 0)::bigint AS purchased_cents,
    COALESCE(SUM(s.net_cents), 0)::bigint AS total_net_cents,
    COALESCE(SUM(COALESCE(aj.return_cents, 0)), 0)::bigint AS total_return_cents,
    COALESCE(SUM(COALESCE(aj.refund_cents, 0)), 0)::bigint AS total_refund_cents
  FROM sales s
  LEFT JOIN adj_by_sale aj ON aj.sale_id = s.id
  WHERE s.clinic_id = $1 AND s.status = 'confirmed' AND s.confirmed_at <= $4
  GROUP BY s.client_id
),
pay_by_inst AS (
  SELECT p.installment_id, p.sale_id, COALESCE(SUM(p.amount_cents), 0)::bigint AS paid_cents
  FROM payments p
  WHERE p.clinic_id = $1 AND p.received_at <= $4
  GROUP BY p.installment_id, p.sale_id
),
pay_by_client AS (
  SELECT s.client_id, COALESCE(SUM(p.paid_cents), 0)::bigint AS total_paid_cents
  FROM pay_by_inst p
  JOIN sales s ON s.clinic_id = $1 AND s.id = p.sale_id
  GROUP BY s.client_id
),
inst_agg AS (
  SELECT
    s.client_id,
    COALESCE(SUM(GREATEST(0::bigint, i.amount_cents - i.cancelled_cents - COALESCE(p.paid_cents, 0))), 0)::bigint AS raw_overdue_cents
  FROM installments i
  JOIN sales s ON s.clinic_id = i.clinic_id AND s.id = i.sale_id
  LEFT JOIN pay_by_inst p ON p.installment_id = i.id
  WHERE i.clinic_id = $1 AND s.status = 'confirmed' AND s.confirmed_at <= $4 AND i.due_on < $5
  GROUP BY s.client_id
),
tracked AS (
  SELECT
    bc.id, bc.name, bc.phone_e164, bc.email, bc.preferred_channel, bc.active, bc.created_at,
    ca.last_contact_at,
    aa.last_visit_at,
    aa.next_appt_at,
    CASE WHEN $8 THEN false ELSE COALESCE(aa.came_in_month, false) END AS came_in_month,
    CASE WHEN $8 THEN false ELSE COALESCE(aa.no_show_in_month, false) END AS no_show_in_month,
    CASE WHEN $8 THEN 0::bigint ELSE COALESCE(sa.purchased_cents, 0::bigint) END AS purchased_cents,
    CASE WHEN $8 THEN 0::bigint ELSE (
      COALESCE(sa.total_net_cents, 0::bigint)
      - COALESCE(sa.total_return_cents, 0::bigint)
      - COALESCE(pc.total_paid_cents, 0::bigint)
      + COALESCE(sa.total_refund_cents, 0::bigint)
    )::bigint END AS open_balance_cents,
    CASE WHEN $8 THEN 0::bigint ELSE COALESCE(ia.raw_overdue_cents, 0::bigint) END AS raw_overdue_cents
  FROM base_clients bc
  LEFT JOIN contact_agg ca ON ca.client_id = bc.id
  LEFT JOIN appt_agg aa ON aa.client_id = bc.id
  LEFT JOIN sale_agg sa ON sa.client_id = bc.id
  LEFT JOIN pay_by_client pc ON pc.client_id = bc.id
  LEFT JOIN inst_agg ia ON ia.client_id = bc.id
),
normalized AS (
  SELECT t.*, LEAST(GREATEST(t.open_balance_cents, 0::bigint), t.raw_overdue_cents)::bigint AS overdue_cents
  FROM tracked t
)
SELECT t.id, t.name, t.phone_e164, t.email, t.preferred_channel, t.active, t.created_at,
       t.last_contact_at, t.last_visit_at, t.next_appt_at, t.came_in_month, t.no_show_in_month,
       t.purchased_cents, t.open_balance_cents, t.overdue_cents
FROM normalized t
WHERE %s
ORDER BY %s
LIMIT $%d`,
		strings.Join(baseWhere, " AND "),
		strings.Join(outerWhere, " AND "),
		orderBy,
		len(args),
	)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return TrackingPage{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()

	var items []TrackingRow
	for rows.Next() {
		var r TrackingRow
		var lastContact, lastVisit, nextAppt sql.NullTime
		if err := rows.Scan(
			&r.ID, &r.Name, &r.PhoneE164, &r.Email, &r.PreferredChannel, &r.Active, &r.CreatedAt,
			&lastContact, &lastVisit, &nextAppt, &r.CameInMonth, &r.NoShowInMonth,
			&r.PurchasedCents, &r.OpenBalanceCents, &r.OverdueCents,
		); err != nil {
			return TrackingPage{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if lastContact.Valid {
			t := lastContact.Time
			r.LastContactAt = &t
		}
		if lastVisit.Valid {
			t := lastVisit.Time
			r.LastVisitAt = &t
		}
		if nextAppt.Valid {
			t := nextAppt.Time
			r.NextAppointmentAt = &t
		}
		r.BoughtInMonth = r.PurchasedCents > 0
		if includeFinance && !isFuture {
			open := r.OpenBalanceCents
			if open < 0 {
				open = 0
			}
			if r.OverdueCents > open {
				r.OverdueCents = open
			}
			r.UpcomingCents = open - r.OverdueCents
		} else {
			r.PurchasedCents = 0
			r.OpenBalanceCents = 0
			r.OverdueCents = 0
			r.UpcomingCents = 0
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return TrackingPage{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	hasExtra := len(items) > f.Limit
	if hasExtra {
		items = items[:f.Limit]
	}
	if backward {
		slices.Reverse(items)
	}
	page := TrackingPage{
		Month:      month,
		IsFuture:   isFuture,
		CutoffDate: cutoffLocalDate,
		Items:      items,
		Limit:      f.Limit,
		Sort:       f.Sort,
	}
	switch f.Dir {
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
		first := items[0]
		tok, err := codec.Encode(scope, pagination.Cursor{Time: first.CreatedAt, Text: first.Name, ID: first.ID})
		if err != nil {
			return TrackingPage{}, err
		}
		page.PrevCursor = tok
	}
	if page.HasNext && len(items) > 0 {
		last := items[len(items)-1]
		tok, err := codec.Encode(scope, pagination.Cursor{Time: last.CreatedAt, Text: last.Name, ID: last.ID})
		if err != nil {
			return TrackingPage{}, err
		}
		page.NextCursor = tok
	}
	return page, nil
}
