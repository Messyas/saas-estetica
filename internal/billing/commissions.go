package billing

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"sort"
	"strings"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/platform/fault"
	"github.com/lib/pq"
)

const (
	CommissionModePercent = "percent"
	CommissionModeFixed   = "fixed"

	CommissionBasisAccrual  = "accrual"
	CommissionBasisReceived = "received"

	CommissionStatusClosed = "closed"
	CommissionStatusPaid   = "paid"
)

type CommissionRule struct {
	ID               int64
	ClinicID         int64
	ProfessionalID   int64
	ProfessionalName string
	CatalogItemID    int64 // 0 = default rule for professional
	CatalogItemName  string
	CalcMode         string // "percent" | "fixed"
	Basis            string // "accrual" | "received"
	RateBps          int    // 0..10000
	FixedCents       int64
	Active           bool
	UpdatedAt        time.Time
}

type CommissionRuleInput struct {
	ProfessionalID int64
	CatalogItemID  int64 // 0 = default
	CalcMode       string
	Basis          string
	RateBps        int
	FixedCents     int64
}

type CommissionLine struct {
	ProfessionalID   int64
	ProfessionalName string
	Basis            string
	GrossBaseCents   int64
	AdjustmentCents  int64
	NetBaseCents     int64
	CommissionCents  int64
	SalesCount       int
}

type CommissionClosing struct {
	ID                   int64
	Month                string
	Status               string // "closed" | "paid"
	TotalBaseCents       int64
	TotalAdjustmentCents int64
	TotalCommissionCents int64
	ClosedAt             time.Time
	PaidAt               *time.Time
	Lines                []CommissionLine
}

type CommissionReport struct {
	Month                string
	TotalBaseCents       int64
	TotalAdjustmentCents int64
	TotalCommissionCents int64
	Lines                []CommissionLine
	Closing              *CommissionClosing
}

func roundHalfUpRatio(num, den int64) int64 {
	if num == 0 || den <= 0 {
		return 0
	}
	neg := num < 0
	if neg {
		num = -num
	}
	n := big.NewInt(num)
	d := big.NewInt(den)
	half := new(big.Int).Quo(d, big.NewInt(2))
	n.Add(n, half)
	n.Quo(n, d)
	out := n.Int64()
	if neg {
		return -out
	}
	return out
}

func mulDivRoundHalfUp(a, b, den int64) int64 {
	if a == 0 || b == 0 || den <= 0 {
		return 0
	}
	p := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	d := big.NewInt(den)
	half := new(big.Int).Quo(d, big.NewInt(2))
	p.Add(p, half)
	p.Quo(p, d)
	return p.Int64()
}

// ListCommissionRules returns active commission rules for the clinic.
func (s Store) ListCommissionRules(ctx context.Context, clinicID int64) ([]CommissionRule, error) {
	const op = "billing.list_commission_rules"
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT r.id, r.clinic_id, r.professional_id, p.name,
		        COALESCE(r.catalog_item_id, 0), COALESCE(c.name, ''),
		        r.calc_mode, r.basis, r.rate_bps, r.fixed_cents, r.active, r.updated_at
		 FROM commission_rules r
		 JOIN professionals p ON p.clinic_id = r.clinic_id AND p.id = r.professional_id
		 LEFT JOIN catalog_items c ON c.clinic_id = r.clinic_id AND c.id = r.catalog_item_id
		 WHERE r.clinic_id = $1 AND r.active = true
		 ORDER BY p.name ASC, COALESCE(r.catalog_item_id, 0) ASC, r.id ASC`,
		clinicID,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var out []CommissionRule
	for rows.Next() {
		var r CommissionRule
		if err := rows.Scan(
			&r.ID, &r.ClinicID, &r.ProfessionalID, &r.ProfessionalName,
			&r.CatalogItemID, &r.CatalogItemName,
			&r.CalcMode, &r.Basis, &r.RateBps, &r.FixedCents, &r.Active, &r.UpdatedAt,
		); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpsertCommissionRule creates or updates a default or item-specific commission rule.
func (s Store) UpsertCommissionRule(ctx context.Context, clinicID, actorID int64, in CommissionRuleInput) (int64, error) {
	const op = "billing.upsert_commission_rule"
	if in.ProfessionalID <= 0 {
		return 0, fault.New(fault.CodeInactiveReference, op, 400, nil)
	}
	mode := strings.TrimSpace(in.CalcMode)
	if mode != CommissionModePercent && mode != CommissionModeFixed {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	basis := strings.TrimSpace(in.Basis)
	if basis != CommissionBasisAccrual && basis != CommissionBasisReceived {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	rateBps := in.RateBps
	fixedCents := in.FixedCents
	if mode == CommissionModePercent {
		if rateBps < 0 || rateBps > 10000 {
			return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
		}
		fixedCents = 0
	} else {
		if fixedCents < 0 {
			return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
		}
		rateBps = 0
	}

	var profExists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM professionals WHERE clinic_id=$1 AND id=$2 AND active=true)`, clinicID, in.ProfessionalID).Scan(&profExists); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if !profExists {
		return 0, fault.New(fault.CodeInactiveReference, op, 404, nil)
	}
	var itemID sql.NullInt64
	if in.CatalogItemID > 0 {
		var itemExists bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM catalog_items WHERE clinic_id=$1 AND id=$2 AND active=true)`, clinicID, in.CatalogItemID).Scan(&itemExists); err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if !itemExists {
			return 0, fault.New(fault.CodeInactiveReference, op, 404, nil)
		}
		itemID = sql.NullInt64{Int64: in.CatalogItemID, Valid: true}
	}

	now := s.now().UTC()
	var id int64
	var err error
	if !itemID.Valid {
		err = s.db.QueryRowContext(
			ctx,
			`INSERT INTO commission_rules(clinic_id, professional_id, catalog_item_id, calc_mode, basis, rate_bps, fixed_cents, active, updated_at)
			 VALUES($1,$2,NULL,$3,$4,$5,$6,true,$7)
			 ON CONFLICT (clinic_id, professional_id) WHERE catalog_item_id IS NULL DO UPDATE
			 SET calc_mode=EXCLUDED.calc_mode, basis=EXCLUDED.basis, rate_bps=EXCLUDED.rate_bps,
			     fixed_cents=EXCLUDED.fixed_cents, active=true, updated_at=EXCLUDED.updated_at
			 RETURNING id`,
			clinicID, in.ProfessionalID, mode, basis, rateBps, fixedCents, now,
		).Scan(&id)
	} else {
		err = s.db.QueryRowContext(
			ctx,
			`INSERT INTO commission_rules(clinic_id, professional_id, catalog_item_id, calc_mode, basis, rate_bps, fixed_cents, active, updated_at)
			 VALUES($1,$2,$3,$4,$5,$6,$7,true,$8)
			 ON CONFLICT (clinic_id, professional_id, catalog_item_id) WHERE catalog_item_id IS NOT NULL DO UPDATE
			 SET calc_mode=EXCLUDED.calc_mode, basis=EXCLUDED.basis, rate_bps=EXCLUDED.rate_bps,
			     fixed_cents=EXCLUDED.fixed_cents, active=true, updated_at=EXCLUDED.updated_at
			 RETURNING id`,
			clinicID, in.ProfessionalID, itemID, mode, basis, rateBps, fixedCents, now,
		).Scan(&id)
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'commission_rule.upserted','commission_rule',$3)`, clinicID, actor, id)
	return id, nil
}

// DeleteCommissionRule removes a commission rule scoped to clinicID.
func (s Store) DeleteCommissionRule(ctx context.Context, clinicID, actorID, id int64) error {
	const op = "billing.delete_commission_rule"
	res, err := s.db.ExecContext(ctx, `DELETE FROM commission_rules WHERE clinic_id=$1 AND id=$2`, clinicID, id)
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'commission_rule.deleted','commission_rule',$3)`, clinicID, actor, id)
	return nil
}

type saleLineSnapshot struct {
	catalogItemID  int64
	quantity       int
	lineTotalCents int64
}

type saleCommBreakdown struct {
	accrualComm  int64
	receivedComm int64
}

type ruleKey struct {
	profID int64
	itemID int64
}

func computeSaleCommissions(profID, grossCents, netCents int64, items []saleLineSnapshot, rules map[ruleKey]CommissionRule) saleCommBreakdown {
	if netCents <= 0 || len(items) == 0 {
		return saleCommBreakdown{}
	}
	discount := grossCents - netCents
	if discount < 0 {
		discount = 0
	}
	var out saleCommBreakdown
	var allocatedDiscount int64
	for i, it := range items {
		lineDiscount := int64(0)
		if discount > 0 && grossCents > 0 {
			if i == len(items)-1 {
				lineDiscount = discount - allocatedDiscount
			} else {
				lineDiscount = mulDivRoundHalfUp(discount, it.lineTotalCents, grossCents)
				if allocatedDiscount+lineDiscount > discount {
					lineDiscount = discount - allocatedDiscount
				}
				allocatedDiscount += lineDiscount
			}
		}
		lineNet := it.lineTotalCents - lineDiscount
		if lineNet < 0 {
			lineNet = 0
		}
		rule, ok := rules[ruleKey{profID: profID, itemID: it.catalogItemID}]
		if !ok {
			rule, ok = rules[ruleKey{profID: profID, itemID: 0}]
		}
		if !ok {
			continue
		}
		var comm int64
		if rule.CalcMode == CommissionModePercent {
			comm = roundHalfUpRatio(lineNet*int64(rule.RateBps), 10000)
		} else {
			comm = rule.FixedCents * int64(it.quantity)
		}
		if rule.Basis == CommissionBasisReceived {
			out.receivedComm += comm
		} else {
			out.accrualComm += comm
		}
	}
	return out
}

// PreviewCommissions computes monthly commissions without double-counting returns and refunds.
// - Accrual basis counts confirmed sales in [mStart, mEnd) minus kind='return' adjustments only.
// - Received basis counts payments in [mStart, mEnd) minus kind='refund' adjustments only.
func (s Store) PreviewCommissions(ctx context.Context, clinicID int64, tz, month string) (CommissionReport, error) {
	const op = "billing.preview_commissions"
	loc := dashboard.LoadLocation(tz)
	month = strings.TrimSpace(month)
	mStart, err := time.ParseInLocation("2006-01", month, loc)
	if err != nil {
		return CommissionReport{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	mEnd := mStart.AddDate(0, 1, 0)
	startUTC := mStart.UTC()
	endUTC := mEnd.UTC()

	ruleList, err := s.ListCommissionRules(ctx, clinicID)
	if err != nil {
		return CommissionReport{}, err
	}
	rules := make(map[ruleKey]CommissionRule, len(ruleList))
	profBasisHint := map[int64]string{}
	for _, r := range ruleList {
		rules[ruleKey{profID: r.ProfessionalID, itemID: r.CatalogItemID}] = r
		if r.CatalogItemID == 0 {
			profBasisHint[r.ProfessionalID] = r.Basis
		} else if _, ok := profBasisHint[r.ProfessionalID]; !ok {
			profBasisHint[r.ProfessionalID] = r.Basis
		}
	}

	type lineKey struct {
		profID int64
		basis  string
	}
	type aggLine struct {
		profID    int64
		profName  string
		basis     string
		grossBase int64
		adjBase   int64
		comm      int64
		salesSeen map[int64]bool
	}
	aggs := map[lineKey]*aggLine{}
	ensureAgg := func(profID int64, profName, basis string) *aggLine {
		k := lineKey{profID: profID, basis: basis}
		a, ok := aggs[k]
		if !ok {
			a = &aggLine{profID: profID, profName: profName, basis: basis, salesSeen: map[int64]bool{}}
			aggs[k] = a
		}
		return a
	}

	// Collect all sale IDs referenced by confirmed sales, payments, or adjustments in this month.
	saleIDSet := map[int64]bool{}
	type saleRow struct {
		id         int64
		profID     int64
		profName   string
		grossCents int64
		netCents   int64
		confirmed  time.Time
	}
	sales := map[int64]saleRow{}

	// 1. Confirmed sales in month (accrual basis).
	sRows, err := s.db.QueryContext(
		ctx,
		`SELECT s.id, s.professional_id, p.name, s.gross_cents, s.net_cents, s.confirmed_at
		 FROM sales s
		 JOIN professionals p ON p.clinic_id = s.clinic_id AND p.id = s.professional_id
		 WHERE s.clinic_id = $1 AND s.status = 'confirmed' AND s.confirmed_at >= $2 AND s.confirmed_at < $3`,
		clinicID, startUTC, endUTC,
	)
	if err != nil {
		return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var accrualSales []int64
	for sRows.Next() {
		var sr saleRow
		if err := sRows.Scan(&sr.id, &sr.profID, &sr.profName, &sr.grossCents, &sr.netCents, &sr.confirmed); err != nil {
			sRows.Close()
			return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		sales[sr.id] = sr
		saleIDSet[sr.id] = true
		accrualSales = append(accrualSales, sr.id)
	}
	sRows.Close()
	if err := sRows.Err(); err != nil {
		return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	// 2. Payments in month (received basis).
	type payEntry struct {
		saleID int64
		amount int64
	}
	var payEntries []payEntry
	pRows, err := s.db.QueryContext(
		ctx,
		`SELECT pay.sale_id, pay.amount_cents, s.professional_id, p.name, s.gross_cents, s.net_cents, s.confirmed_at
		 FROM payments pay
		 JOIN sales s ON s.clinic_id = pay.clinic_id AND s.id = pay.sale_id
		 JOIN professionals p ON p.clinic_id = s.clinic_id AND p.id = s.professional_id
		 WHERE pay.clinic_id = $1 AND pay.received_at >= $2 AND pay.received_at < $3`,
		clinicID, startUTC, endUTC,
	)
	if err != nil {
		return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	for pRows.Next() {
		var pe payEntry
		var sr saleRow
		if err := pRows.Scan(&pe.saleID, &pe.amount, &sr.profID, &sr.profName, &sr.grossCents, &sr.netCents, &sr.confirmed); err != nil {
			pRows.Close()
			return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		sr.id = pe.saleID
		sales[sr.id] = sr
		saleIDSet[sr.id] = true
		payEntries = append(payEntries, pe)
	}
	pRows.Close()
	if err := pRows.Err(); err != nil {
		return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	// 3. Adjustments in month ('return' for accrual, 'refund' for received — never both on same basis).
	type adjEntry struct {
		saleID int64
		kind   string
		amount int64
	}
	var adjEntries []adjEntry
	aRows, err := s.db.QueryContext(
		ctx,
		`SELECT adj.sale_id, adj.kind, adj.amount_cents, s.professional_id, p.name, s.gross_cents, s.net_cents, s.confirmed_at
		 FROM financial_adjustments adj
		 JOIN sales s ON s.clinic_id = adj.clinic_id AND s.id = adj.sale_id
		 JOIN professionals p ON p.clinic_id = s.clinic_id AND p.id = s.professional_id
		 WHERE adj.clinic_id = $1 AND adj.effective_at >= $2 AND adj.effective_at < $3`,
		clinicID, startUTC, endUTC,
	)
	if err != nil {
		return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	for aRows.Next() {
		var ae adjEntry
		var sr saleRow
		if err := aRows.Scan(&ae.saleID, &ae.kind, &ae.amount, &sr.profID, &sr.profName, &sr.grossCents, &sr.netCents, &sr.confirmed); err != nil {
			aRows.Close()
			return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		sr.id = ae.saleID
		sales[sr.id] = sr
		saleIDSet[sr.id] = true
		adjEntries = append(adjEntries, ae)
	}
	aRows.Close()
	if err := aRows.Err(); err != nil {
		return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	// Load sale_items for all referenced sales in one batch query.
	saleItemsMap := map[int64][]saleLineSnapshot{}
	if len(saleIDSet) > 0 {
		ids := make([]int64, 0, len(saleIDSet))
		for id := range saleIDSet {
			ids = append(ids, id)
		}
		iRows, err := s.db.QueryContext(
			ctx,
			`SELECT sale_id, catalog_item_id, quantity, line_total_cents
			 FROM sale_items
			 WHERE clinic_id = $1 AND sale_id = ANY($2)
			 ORDER BY sale_id ASC, id ASC`,
			clinicID, pq.Array(ids),
		)
		if err != nil {
			return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		for iRows.Next() {
			var sid int64
			var it saleLineSnapshot
			if err := iRows.Scan(&sid, &it.catalogItemID, &it.quantity, &it.lineTotalCents); err != nil {
				iRows.Close()
				return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
			}
			saleItemsMap[sid] = append(saleItemsMap[sid], it)
		}
		iRows.Close()
		if err := iRows.Err(); err != nil {
			return CommissionReport{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}

	breakdowns := map[int64]saleCommBreakdown{}
	for sid, sr := range sales {
		breakdowns[sid] = computeSaleCommissions(sr.profID, sr.grossCents, sr.netCents, saleItemsMap[sid], rules)
	}

	for _, sid := range accrualSales {
		sr := sales[sid]
		bd := breakdowns[sid]
		if bd.accrualComm > 0 {
			ag := ensureAgg(sr.profID, sr.profName, CommissionBasisAccrual)
			ag.grossBase += sr.netCents
			ag.comm += bd.accrualComm
			ag.salesSeen[sid] = true
		}
	}
	for _, pe := range payEntries {
		sr := sales[pe.saleID]
		bd := breakdowns[pe.saleID]
		if bd.receivedComm > 0 && sr.netCents > 0 {
			ag := ensureAgg(sr.profID, sr.profName, CommissionBasisReceived)
			ag.grossBase += pe.amount
			ag.comm += mulDivRoundHalfUp(bd.receivedComm, pe.amount, sr.netCents)
			ag.salesSeen[pe.saleID] = true
		}
	}
	for _, ae := range adjEntries {
		sr := sales[ae.saleID]
		bd := breakdowns[ae.saleID]
		if sr.netCents <= 0 {
			continue
		}
		if ae.kind == "return" && bd.accrualComm > 0 {
			claw := mulDivRoundHalfUp(bd.accrualComm, ae.amount, sr.netCents)
			if claw > bd.accrualComm {
				claw = bd.accrualComm
			}
			ag := ensureAgg(sr.profID, sr.profName, CommissionBasisAccrual)
			ag.adjBase += ae.amount
			ag.comm -= claw
			ag.salesSeen[ae.saleID] = true
		} else if ae.kind == "refund" && bd.receivedComm > 0 {
			claw := mulDivRoundHalfUp(bd.receivedComm, ae.amount, sr.netCents)
			if claw > bd.receivedComm {
				claw = bd.receivedComm
			}
			ag := ensureAgg(sr.profID, sr.profName, CommissionBasisReceived)
			ag.adjBase += ae.amount
			ag.comm -= claw
			ag.salesSeen[ae.saleID] = true
		}
	}

	report := CommissionReport{Month: month}
	for _, ag := range aggs {
		ln := CommissionLine{
			ProfessionalID:   ag.profID,
			ProfessionalName: ag.profName,
			Basis:            ag.basis,
			GrossBaseCents:   ag.grossBase,
			AdjustmentCents:  ag.adjBase,
			NetBaseCents:     ag.grossBase - ag.adjBase,
			CommissionCents:  ag.comm,
			SalesCount:       len(ag.salesSeen),
		}
		report.Lines = append(report.Lines, ln)
		report.TotalBaseCents += ln.NetBaseCents
		report.TotalAdjustmentCents += ln.AdjustmentCents
		report.TotalCommissionCents += ln.CommissionCents
	}
	sort.Slice(report.Lines, func(i, j int) bool {
		if report.Lines[i].ProfessionalName != report.Lines[j].ProfessionalName {
			return report.Lines[i].ProfessionalName < report.Lines[j].ProfessionalName
		}
		return report.Lines[i].Basis < report.Lines[j].Basis
	})

	if closing, ok, err := s.getCommissionClosingByMonth(ctx, clinicID, month); err != nil {
		return CommissionReport{}, err
	} else if ok {
		report.Closing = &closing
	}
	return report, nil
}

func (s Store) getCommissionClosingByMonth(ctx context.Context, clinicID int64, month string) (CommissionClosing, bool, error) {
	const op = "billing.get_commission_closing"
	var c CommissionClosing
	var paidAt sql.NullTime
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, month, status, total_base_cents, total_adjustment_cents, total_commission_cents, closed_at, paid_at
		 FROM commission_closings
		 WHERE clinic_id=$1 AND month=$2`,
		clinicID, month,
	).Scan(&c.ID, &c.Month, &c.Status, &c.TotalBaseCents, &c.TotalAdjustmentCents, &c.TotalCommissionCents, &c.ClosedAt, &paidAt)
	if errors.Is(err, sql.ErrNoRows) {
		return CommissionClosing{}, false, nil
	}
	if err != nil {
		return CommissionClosing{}, false, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if paidAt.Valid {
		t := paidAt.Time
		c.PaidAt = &t
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT professional_id, professional_name, basis, gross_base_cents, adjustment_cents, net_base_cents, commission_cents, sales_count
		 FROM commission_closing_lines
		 WHERE clinic_id=$1 AND closing_id=$2
		 ORDER BY professional_name ASC, basis ASC, id ASC`,
		clinicID, c.ID,
	)
	if err != nil {
		return CommissionClosing{}, false, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	for rows.Next() {
		var ln CommissionLine
		if err := rows.Scan(&ln.ProfessionalID, &ln.ProfessionalName, &ln.Basis, &ln.GrossBaseCents, &ln.AdjustmentCents, &ln.NetBaseCents, &ln.CommissionCents, &ln.SalesCount); err != nil {
			return CommissionClosing{}, false, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		c.Lines = append(c.Lines, ln)
	}
	return c, true, rows.Err()
}

// CloseCommissionMonth snapshots the monthly commission preview into an immutable closing record.
func (s Store) CloseCommissionMonth(ctx context.Context, clinicID, actorID int64, tz, month string) (int64, error) {
	const op = "billing.close_commission_month"
	report, err := s.PreviewCommissions(ctx, clinicID, tz, month)
	if err != nil {
		return 0, err
	}
	if report.Closing != nil {
		return 0, fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	now := s.now().UTC()
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	var closingID int64
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO commission_closings(clinic_id, month, status, total_base_cents, total_adjustment_cents, total_commission_cents, closed_by_account_id, closed_at)
		 VALUES($1,$2,'closed',$3,$4,$5,$6,$7)
		 RETURNING id`,
		clinicID, report.Month, report.TotalBaseCents, report.TotalAdjustmentCents, report.TotalCommissionCents, actor, now,
	).Scan(&closingID)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return 0, fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
		}
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	for _, ln := range report.Lines {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO commission_closing_lines(clinic_id, closing_id, professional_id, professional_name, basis, gross_base_cents, adjustment_cents, net_base_cents, commission_cents, sales_count)
			 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			clinicID, closingID, ln.ProfessionalID, ln.ProfessionalName, ln.Basis, ln.GrossBaseCents, ln.AdjustmentCents, ln.NetBaseCents, ln.CommissionCents, ln.SalesCount,
		); err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1,$2,'commission.closed','commission_closing',$3)`,
		clinicID, actor, closingID,
	); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return closingID, nil
}

// MarkCommissionClosingPaid transitions a closed commission statement to paid.
func (s Store) MarkCommissionClosingPaid(ctx context.Context, clinicID, actorID, closingID int64) error {
	const op = "billing.mark_commission_paid"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM commission_closings WHERE clinic_id=$1 AND id=$2 FOR UPDATE`, clinicID, closingID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if status == CommissionStatusPaid {
		return nil
	}
	now := s.now().UTC()
	if _, err := tx.ExecContext(ctx, `UPDATE commission_closings SET status='paid', paid_at=$3 WHERE clinic_id=$1 AND id=$2`, clinicID, closingID, now); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'commission.paid','commission_closing',$3)`, clinicID, actor, closingID); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return tx.Commit()
}

// ListCommissionClosings returns recent monthly commission closings for the clinic.
func (s Store) ListCommissionClosings(ctx context.Context, clinicID int64) ([]CommissionClosing, error) {
	const op = "billing.list_commission_closings"
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, month, status, total_base_cents, total_adjustment_cents, total_commission_cents, closed_at, paid_at
		 FROM commission_closings
		 WHERE clinic_id=$1
		 ORDER BY month DESC, id DESC
		 LIMIT 24`,
		clinicID,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var out []CommissionClosing
	for rows.Next() {
		var c CommissionClosing
		var paidAt sql.NullTime
		if err := rows.Scan(&c.ID, &c.Month, &c.Status, &c.TotalBaseCents, &c.TotalAdjustmentCents, &c.TotalCommissionCents, &c.ClosedAt, &paidAt); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if paidAt.Valid {
			t := paidAt.Time
			c.PaidAt = &t
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

