package billing

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/platform/fault"
	"estetica/internal/platform/pagination"
	"github.com/lib/pq"
)

func hashSaleRequest(in CreateSaleInput) string {
	h := sha256.New()
	fmt.Fprintf(h, "sale|%d|%d|%d|%d|%d|%d|%d|%s|%t|%s|%s|",
		in.ClientID, in.ProfessionalID, in.AppointmentID, in.SourceCampaignID,
		in.DiscountCents, in.DiscountPercentBps, in.Installments,
		strings.TrimSpace(in.FirstDueOn), in.SettleImmediately,
		strings.TrimSpace(in.PaymentMethod), strings.TrimSpace(in.Notes))
	for _, it := range in.Items {
		fmt.Fprintf(h, "%d:%d,", it.CatalogItemID, it.Quantity)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func hashPaymentRequest(installmentID, amountCents int64, method string) string {
	h := sha256.New()
	fmt.Fprintf(h, "pay|%d|%d|%s", installmentID, amountCents, strings.TrimSpace(method))
	return hex.EncodeToString(h.Sum(nil))
}

func hashReturnRequest(saleID, amountCents int64, reason string) string {
	h := sha256.New()
	fmt.Fprintf(h, "ret|%d|%d|%s", saleID, amountCents, strings.TrimSpace(reason))
	return hex.EncodeToString(h.Sum(nil))
}

func hashPackageUseRequest(entitlementID, appointmentID int64) string {
	h := sha256.New()
	fmt.Fprintf(h, "pkg|%d|%d", entitlementID, appointmentID)
	return hex.EncodeToString(h.Sum(nil))
}

func isIdempotencyConstraint(err error, constraint string) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "23505" && pqErr.Constraint == constraint
}

type Store struct {
	db  *sql.DB
	now func() time.Time
}

func NewStore(db *sql.DB, now func() time.Time) Store {
	if now == nil {
		now = time.Now
	}
	return Store{db: db, now: now}
}

func (s Store) CreateAndConfirmSale(ctx context.Context, clinicID, actorID int64, in CreateSaleInput) (int64, error) {
	const op = "billing.create_sale"
	if in.ClientID <= 0 || in.ProfessionalID <= 0 || len(in.Items) == 0 {
		return 0, fault.New(fault.CodeInactiveReference, op, 400, nil)
	}
	if in.DiscountCents < 0 || in.DiscountPercentBps < 0 || in.DiscountPercentBps > 10000 {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	if in.DiscountCents > 0 && in.DiscountPercentBps > 0 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if in.Installments == 0 {
		in.Installments = 1
	}
	if in.Installments < 1 || in.Installments > 24 {
		return 0, fault.New(fault.CodeInvalidInstallments, op, 400, nil)
	}
	in.PaymentMethod = strings.TrimSpace(in.PaymentMethod)
	if in.SettleImmediately {
		if in.Installments != 1 {
			return 0, fault.New(fault.CodeInvalidInstallments, op, 400, nil)
		}
		if !validMethod(in.PaymentMethod) {
			return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
		}
	}
	notes := strings.TrimSpace(in.Notes)
	if len(notes) > 1000 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	confirmedAt := in.ConfirmedAt
	if confirmedAt.IsZero() {
		confirmedAt = s.now()
	}
	confirmedAt = confirmedAt.UTC()
	idemKey := strings.TrimSpace(in.IdempotencyKey)
	reqHash := ""
	if idemKey != "" {
		reqHash = hashSaleRequest(in)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	if idemKey != "" {
		var existing int64
		var existingHash string
		err := tx.QueryRowContext(ctx, `SELECT id, request_hash FROM sales WHERE clinic_id=$1 AND idempotency_key=$2`, clinicID, idemKey).Scan(&existing, &existingHash)
		if err == nil {
			if existingHash != "" && existingHash != reqHash {
				return 0, fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
			}
			return existing, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}

	var tz string
	if err := tx.QueryRowContext(ctx, `SELECT timezone FROM clinics WHERE id=$1 AND active`, clinicID).Scan(&tz); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	loc := dashboard.LoadLocation(tz)

	var clientActive bool
	err = tx.QueryRowContext(ctx, `SELECT active FROM clients WHERE clinic_id=$1 AND id=$2`, clinicID, in.ClientID).Scan(&clientActive)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !clientActive) {
		return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var profActive bool
	err = tx.QueryRowContext(ctx, `SELECT active FROM professionals WHERE clinic_id=$1 AND id=$2`, clinicID, in.ProfessionalID).Scan(&profActive)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !profActive) {
		return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var appt sql.NullInt64
	if in.AppointmentID > 0 {
		var found int64
		var apptCampaign sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT id, source_campaign_id FROM appointments WHERE clinic_id=$1 AND id=$2 AND client_id=$3 AND status NOT IN ('cancelled','no_show','rescheduled') FOR SHARE`, clinicID, in.AppointmentID, in.ClientID).Scan(&found, &apptCampaign)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fault.New(fault.CodeResourceNotFound, op, 404, nil)
		}
		if err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		appt = sql.NullInt64{Int64: found, Valid: true}
		if in.SourceCampaignID == 0 && apptCampaign.Valid {
			in.SourceCampaignID = apptCampaign.Int64
		}
	}

	type resolvedItem struct {
		catalogID    int64
		kind         string
		name         string
		qty          int
		unitCents    int64
		sessionCount int
		lineTotal    int64
	}
	var resolved []resolvedItem
	var gross int64
	for _, item := range in.Items {
		if item.CatalogItemID <= 0 || item.Quantity <= 0 {
			return 0, fault.New(fault.CodeInvalidCatalogItem, op, 400, nil)
		}
		var kind, name string
		var price int64
		var sessions int
		var active bool
		err := tx.QueryRowContext(
			ctx,
			`SELECT kind, name, price_cents, session_count, active FROM catalog_items WHERE clinic_id=$1 AND id=$2`,
			clinicID, item.CatalogItemID,
		).Scan(&kind, &name, &price, &sessions, &active)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !active) {
			return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
		}
		if err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if price > 0 && int64(item.Quantity) > math.MaxInt64/price {
			return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
		}
		line := price * int64(item.Quantity)
		if gross > math.MaxInt64-line {
			return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
		}
		gross += line
		resolved = append(resolved, resolvedItem{
			catalogID: item.CatalogItemID, kind: kind, name: name,
			qty: item.Quantity, unitCents: price, sessionCount: sessions, lineTotal: line,
		})
	}
	discountCents := in.DiscountCents
	if in.DiscountPercentBps > 0 {
		discountCents, err = DiscountFromBps(gross, in.DiscountPercentBps)
		if err != nil {
			return 0, err
		}
	}
	if discountCents > gross {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	net := gross - discountCents

	var parts []int64
	if net > 0 {
		parts, err = SplitInstallments(net, in.Installments)
		if err != nil {
			return 0, err
		}
	}
	firstDueStr := strings.TrimSpace(in.FirstDueOn)
	var firstDue time.Time
	if firstDueStr == "" {
		localConf := confirmedAt.In(loc)
		firstDue = time.Date(localConf.Year(), localConf.Month(), localConf.Day(), 0, 0, 0, 0, loc)
	} else {
		firstDue, err = time.ParseInLocation("2006-01-02", firstDueStr, loc)
		if err != nil {
			return 0, fault.New(fault.CodeInvalidForm, op, 400, err)
		}
	}

	var campaign sql.NullInt64
	if in.SourceCampaignID > 0 {
		campaign = sql.NullInt64{Int64: in.SourceCampaignID, Valid: true}
	}
	var saleID int64
	if err := tx.QueryRowContext(
		ctx,
		`INSERT INTO sales(clinic_id, client_id, professional_id, appointment_id, source_campaign_id, status, gross_cents, discount_cents, net_cents, currency, confirmed_at, idempotency_key, request_hash, notes)
VALUES($1,$2,$3,$4,$5,'confirmed',$6,$7,$8,'BRL',$9,$10,$11,$12)
RETURNING id`,
		clinicID, in.ClientID, in.ProfessionalID, appt, campaign, gross, discountCents, net, confirmedAt, idemKey, reqHash, notes,
	).Scan(&saleID); err != nil {
		if idemKey != "" && isIdempotencyConstraint(err, "sales_clinic_idempotency_idx") {
			_ = tx.Rollback()
			var existing int64
			var existingHash string
			if rerr := s.db.QueryRowContext(ctx, `SELECT id, request_hash FROM sales WHERE clinic_id=$1 AND idempotency_key=$2`, clinicID, idemKey).Scan(&existing, &existingHash); rerr == nil {
				if existingHash != "" && existingHash != reqHash {
					return 0, fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
				}
				return existing, nil
			}
		}
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	for _, it := range resolved {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO sale_items(clinic_id, sale_id, catalog_item_id, item_kind, item_name, quantity, unit_price_cents, session_count, line_total_cents)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			clinicID, saleID, it.catalogID, it.kind, it.name, it.qty, it.unitCents, it.sessionCount, it.lineTotal,
		); err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if it.kind == "package" && it.sessionCount > 0 {
			totalSessions := it.sessionCount * it.qty
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO package_entitlements(clinic_id, sale_id, client_id, catalog_item_id, package_name, total_sessions, remaining_sessions)
VALUES($1,$2,$3,$4,$5,$6,$6)`,
				clinicID, saleID, in.ClientID, it.catalogID, it.name, totalSessions,
			); err != nil {
				return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
			}
		}
	}

	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	for i, amt := range parts {
		due := firstDue.AddDate(0, i, 0).Format("2006-01-02")
		paidCents := int64(0)
		if in.SettleImmediately {
			paidCents = amt
		}
		var instID int64
		if err := tx.QueryRowContext(
			ctx,
			`INSERT INTO installments(clinic_id, sale_id, sequence_no, due_on, amount_cents, paid_cents)
VALUES($1,$2,$3,$4,$5,$6) RETURNING id`,
			clinicID, saleID, i+1, due, amt, paidCents,
		).Scan(&instID); err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if in.SettleImmediately {
			payIdem := ""
			payHash := ""
			if idemKey != "" {
				payIdem = "sale:" + idemKey
				payHash = hashPaymentRequest(instID, amt, in.PaymentMethod)
			}
			var paymentID int64
			if err := tx.QueryRowContext(
				ctx,
				`INSERT INTO payments(clinic_id, sale_id, installment_id, amount_cents, method, received_at, actor_account_id, idempotency_key, request_hash)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
				clinicID, saleID, instID, amt, in.PaymentMethod, confirmedAt, actor, payIdem, payHash,
			).Scan(&paymentID); err != nil {
				return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'payment.recorded','payment',$3)`, clinicID, actor, paymentID); err != nil {
				return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
			}
		}
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'sale.confirmed','sale',$3)`, clinicID, actor, saleID); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := dashboard.MarkClinicBillingBucketsTx(ctx, tx, clinicID, tz, confirmedAt); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return saleID, nil
}

func (s Store) RecordPayment(ctx context.Context, clinicID, actorID, installmentID, amountCents int64, method string, receivedAt time.Time, idempotencyKey string) (int64, error) {
	const op = "billing.record_payment"
	if amountCents <= 0 {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	method = strings.TrimSpace(method)
	if !validMethod(method) {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if receivedAt.IsZero() {
		receivedAt = s.now()
	}
	receivedAt = receivedAt.UTC()
	idemKey := strings.TrimSpace(idempotencyKey)
	reqHash := ""
	if idemKey != "" {
		reqHash = hashPaymentRequest(installmentID, amountCents, method)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var tz string
	if err := tx.QueryRowContext(ctx, `SELECT timezone FROM clinics WHERE id=$1`, clinicID).Scan(&tz); err != nil {
		return 0, fault.New(fault.CodeResourceNotFound, op, 404, err)
	}

	var saleID, total, paid, cancelled int64
	var saleStatus string
	var confirmedAt time.Time
	err = tx.QueryRowContext(
		ctx,
		`SELECT i.sale_id, i.amount_cents, i.paid_cents, i.cancelled_cents, s.status, s.confirmed_at
		 FROM installments i
		 JOIN sales s ON s.clinic_id = i.clinic_id AND s.id = i.sale_id
		 WHERE i.clinic_id = $1 AND i.id = $2
		 FOR UPDATE OF i, s`,
		clinicID, installmentID,
	).Scan(&saleID, &total, &paid, &cancelled, &saleStatus, &confirmedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	// Check idempotency key AFTER acquiring row locks so concurrent full-payment replays never fail with PAYMENT_EXCEEDS_BALANCE.
	if idemKey != "" {
		var existing int64
		var existingHash string
		err := tx.QueryRowContext(ctx, `SELECT id, request_hash FROM payments WHERE clinic_id=$1 AND idempotency_key=$2`, clinicID, idemKey).Scan(&existing, &existingHash)
		if err == nil {
			if existingHash != "" && existingHash != reqHash {
				return 0, fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
			}
			return existing, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}

	if saleStatus != StatusConfirmed {
		return 0, fault.New(fault.CodeSaleNotConfirmed, op, 409, nil)
	}
	open := total - paid - cancelled
	if amountCents > open {
		return 0, fault.New(fault.CodePaymentExceedsBalance, op, 409, nil)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE installments SET paid_cents = paid_cents + $3 WHERE clinic_id=$1 AND id=$2`, clinicID, installmentID, amountCents); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	var paymentID int64
	if err := tx.QueryRowContext(
		ctx,
		`INSERT INTO payments(clinic_id, sale_id, installment_id, amount_cents, method, received_at, actor_account_id, idempotency_key, request_hash)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
RETURNING id`,
		clinicID, saleID, installmentID, amountCents, method, receivedAt, actor, idemKey, reqHash,
	).Scan(&paymentID); err != nil {
		if idemKey != "" && isIdempotencyConstraint(err, "payments_clinic_idempotency_idx") {
			_ = tx.Rollback()
			var existing int64
			var existingHash string
			if rerr := s.db.QueryRowContext(ctx, `SELECT id, request_hash FROM payments WHERE clinic_id=$1 AND idempotency_key=$2`, clinicID, idemKey).Scan(&existing, &existingHash); rerr == nil {
				if existingHash != "" && existingHash != reqHash {
					return 0, fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
				}
				return existing, nil
			}
		}
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'payment.recorded','payment',$3)`, clinicID, actor, paymentID); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := dashboard.MarkClinicBillingBucketsTx(ctx, tx, clinicID, tz, receivedAt); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := dashboard.MarkClinicBillingBucketsTx(ctx, tx, clinicID, tz, confirmedAt); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return paymentID, nil
}

func (s Store) RecordReturn(ctx context.Context, clinicID, actorID, saleID, amountCents int64, effectiveAt time.Time, reason, idempotencyKey string) error {
	const op = "billing.record_return"
	if amountCents <= 0 {
		return fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	if effectiveAt.IsZero() {
		effectiveAt = s.now()
	}
	effectiveAt = effectiveAt.UTC()
	reason = strings.TrimSpace(reason)
	if len(reason) > 500 {
		return fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	idemKey := strings.TrimSpace(idempotencyKey)
	reqHash := ""
	if idemKey != "" {
		reqHash = hashReturnRequest(saleID, amountCents, reason)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var tz string
	if err := tx.QueryRowContext(ctx, `SELECT timezone FROM clinics WHERE id=$1`, clinicID).Scan(&tz); err != nil {
		return fault.New(fault.CodeResourceNotFound, op, 404, err)
	}

	var saleStatus string
	var netCents int64
	var confirmedAt time.Time
	err = tx.QueryRowContext(
		ctx,
		`SELECT status, net_cents, confirmed_at FROM sales WHERE clinic_id=$1 AND id=$2 FOR UPDATE`,
		clinicID, saleID,
	).Scan(&saleStatus, &netCents, &confirmedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	if idemKey != "" {
		var existingHash string
		err := tx.QueryRowContext(ctx, `SELECT request_hash FROM financial_adjustments WHERE clinic_id=$1 AND idempotency_key=$2 AND kind='return'`, clinicID, idemKey).Scan(&existingHash)
		if err == nil {
			if existingHash != "" && existingHash != reqHash {
				return fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}

	if saleStatus != StatusConfirmed {
		return fault.New(fault.CodeSaleNotConfirmed, op, 409, nil)
	}

	var alreadyReturned int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_cents), 0) FROM financial_adjustments WHERE clinic_id=$1 AND sale_id=$2 AND kind='return'`, clinicID, saleID).Scan(&alreadyReturned); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if amountCents > netCents-alreadyReturned {
		return fault.New(fault.CodeAdjustmentExceedsLimit, op, 409, nil)
	}

	// Lock installments from latest to earliest so unpaid balance is reduced first.
	rows, err := tx.QueryContext(
		ctx,
		`SELECT id, amount_cents, paid_cents, cancelled_cents
		 FROM installments
		 WHERE clinic_id=$1 AND sale_id=$2
		 ORDER BY sequence_no DESC
		 FOR UPDATE`,
		clinicID, saleID,
	)
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	type instRow struct {
		id, amount, paid, cancelled int64
	}
	var insts []instRow
	for rows.Next() {
		var ir instRow
		if err := rows.Scan(&ir.id, &ir.amount, &ir.paid, &ir.cancelled); err != nil {
			rows.Close()
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		insts = append(insts, ir)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	remainingToCancel := amountCents
	for _, ir := range insts {
		if remainingToCancel == 0 {
			break
		}
		open := ir.amount - ir.paid - ir.cancelled
		if open <= 0 {
			continue
		}
		cut := open
		if remainingToCancel < cut {
			cut = remainingToCancel
		}
		if _, err := tx.ExecContext(ctx, `UPDATE installments SET cancelled_cents = cancelled_cents + $3 WHERE clinic_id=$1 AND id=$2`, clinicID, ir.id, cut); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		remainingToCancel -= cut
	}

	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO financial_adjustments(clinic_id, sale_id, kind, amount_cents, effective_at, reason, actor_account_id, idempotency_key, request_hash)
VALUES($1,$2,'return',$3,$4,$5,$6,$7,$8)`,
		clinicID, saleID, amountCents, effectiveAt, reason, actor, idemKey, reqHash,
	); err != nil {
		if idemKey != "" && isIdempotencyConstraint(err, "financial_adjustments_clinic_idempotency_idx") {
			_ = tx.Rollback()
			var existingHash string
			if rerr := s.db.QueryRowContext(ctx, `SELECT request_hash FROM financial_adjustments WHERE clinic_id=$1 AND idempotency_key=$2 AND kind='return'`, clinicID, idemKey).Scan(&existingHash); rerr == nil {
				if existingHash != "" && existingHash != reqHash {
					return fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
				}
				return nil
			}
		}
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	// Any return exceeding the open unpaid balance must be recorded as an explicit refund.
	if remainingToCancel > 0 {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO financial_adjustments(clinic_id, sale_id, kind, amount_cents, effective_at, reason, actor_account_id, idempotency_key, request_hash)
VALUES($1,$2,'refund',$3,$4,$5,$6,$7,$8)`,
			clinicID, saleID, remainingToCancel, effectiveAt, reason, actor, idemKey, reqHash,
		); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'sale.adjusted','sale',$3)`, clinicID, actor, saleID); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := dashboard.MarkClinicBillingBucketsTx(ctx, tx, clinicID, tz, confirmedAt); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := dashboard.MarkClinicBillingBucketsTx(ctx, tx, clinicID, tz, effectiveAt); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) ConsumePackageSession(ctx context.Context, clinicID, actorID, entitlementID, appointmentID int64, usedAt time.Time, idempotencyKey string) error {
	const op = "billing.consume_package"
	if usedAt.IsZero() {
		usedAt = s.now()
	}
	usedAt = usedAt.UTC()
	idemKey := strings.TrimSpace(idempotencyKey)
	reqHash := ""
	if idemKey != "" {
		reqHash = hashPackageUseRequest(entitlementID, appointmentID)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var remaining int
	var clientID int64
	err = tx.QueryRowContext(
		ctx,
		`SELECT remaining_sessions,client_id FROM package_entitlements WHERE clinic_id=$1 AND id=$2 FOR UPDATE`,
		clinicID, entitlementID,
	).Scan(&remaining, &clientID)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	if idemKey != "" {
		var existingHash string
		err := tx.QueryRowContext(ctx, `SELECT request_hash FROM package_uses WHERE clinic_id=$1 AND idempotency_key=$2`, clinicID, idemKey).Scan(&existingHash)
		if err == nil {
			if existingHash != "" && existingHash != reqHash {
				return fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}

	if appointmentID != 0 {
		// Serialize the visit check even when two different packages are selected.
		var matched int64
		err = tx.QueryRowContext(ctx, `SELECT id FROM appointments WHERE clinic_id=$1 AND id=$2 AND client_id=$3
 AND status NOT IN ('cancelled','no_show','rescheduled') FOR UPDATE`, clinicID, appointmentID, clientID).Scan(&matched)
		if errors.Is(err, sql.ErrNoRows) {
			return fault.New(fault.CodeResourceNotFound, op, 404, nil)
		}
		if err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		var linked bool
		if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM package_uses WHERE clinic_id=$1 AND appointment_id=$2)`, clinicID, matched).Scan(&linked); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if linked {
			return fault.New(fault.CodeVisitAlreadyDebited, op, 409, nil)
		}
	}
	if remaining <= 0 {
		return fault.New(fault.CodeInsufficientCredits, op, 409, nil)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE package_entitlements SET remaining_sessions = remaining_sessions - 1 WHERE clinic_id=$1 AND id=$2`, clinicID, entitlementID); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var appt, actor sql.NullInt64
	if appointmentID > 0 {
		appt = sql.NullInt64{Int64: appointmentID, Valid: true}
	}
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO package_uses(clinic_id, entitlement_id, appointment_id, actor_account_id, used_at, idempotency_key, request_hash)
VALUES($1,$2,$3,$4,$5,$6,$7)`,
		clinicID, entitlementID, appt, actor, usedAt, idemKey, reqHash,
	); err != nil {
		if idemKey != "" && isIdempotencyConstraint(err, "package_uses_clinic_idempotency_idx") {
			_ = tx.Rollback()
			var existingHash string
			if rerr := s.db.QueryRowContext(ctx, `SELECT request_hash FROM package_uses WHERE clinic_id=$1 AND idempotency_key=$2`, clinicID, idemKey).Scan(&existingHash); rerr == nil {
				if existingHash != "" && existingHash != reqHash {
					return fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
				}
				return nil
			}
		}
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'package.consumed','package_entitlement',$3)`, clinicID, actor, entitlementID); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) ListClientPackages(ctx context.Context, clinicID, clientID int64) ([]Entitlement, error) {
	return s.clientPackages(ctx, clinicID, clientID, nil)
}

func (s Store) RecentPackages(ctx context.Context, clinicID, clientID int64) ([]Entitlement, error) {
	limit := 10
	return s.clientPackages(ctx, clinicID, clientID, &limit)
}

func (s Store) clientPackages(ctx context.Context, clinicID, clientID int64, limit *int) ([]Entitlement, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, sale_id, client_id, package_name, total_sessions, remaining_sessions
		 FROM package_entitlements
		 WHERE clinic_id=$1 AND client_id=$2
		 ORDER BY id DESC LIMIT $3`,
		clinicID, clientID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entitlement
	for rows.Next() {
		var e Entitlement
		if err := rows.Scan(&e.ID, &e.SaleID, &e.ClientID, &e.PackageName, &e.TotalSessions, &e.RemainingSessions); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s Store) GetDetail(ctx context.Context, clinicID, saleID int64) (SaleDetail, error) {
	var d SaleDetail
	var appt sql.NullInt64
	err := s.db.QueryRowContext(
		ctx,
		`SELECT s.id, s.clinic_id, s.client_id, c.name, s.professional_id, p.name, s.appointment_id,
		        s.status, s.gross_cents, s.discount_cents, s.net_cents, s.confirmed_at, s.notes
		 FROM sales s
		 JOIN clients c ON c.clinic_id = s.clinic_id AND c.id = s.client_id
		 JOIN professionals p ON p.clinic_id = s.clinic_id AND p.id = s.professional_id
		 WHERE s.clinic_id = $1 AND s.id = $2`,
		clinicID, saleID,
	).Scan(
		&d.ID, &d.ClinicID, &d.ClientID, &d.ClientName, &d.ProfessionalID, &d.ProfessionalName,
		&appt, &d.Status, &d.GrossCents, &d.DiscountCents, &d.NetCents, &d.ConfirmedAt, &d.Notes,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return SaleDetail{}, fault.New(fault.CodeResourceNotFound, "billing.get_detail", 404, nil)
	}
	if err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}
	if appt.Valid {
		d.AppointmentID = appt.Int64
	}

	itemRows, err := s.db.QueryContext(ctx, `SELECT id, catalog_item_id, item_kind, item_name, quantity, unit_price_cents, session_count, line_total_cents FROM sale_items WHERE clinic_id=$1 AND sale_id=$2 ORDER BY id`, clinicID, saleID)
	if err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}
	defer itemRows.Close()
	for itemRows.Next() {
		var it SaleItem
		if err := itemRows.Scan(&it.ID, &it.CatalogItemID, &it.ItemKind, &it.ItemName, &it.Quantity, &it.UnitPriceCents, &it.SessionCount, &it.LineTotalCents); err != nil {
			return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
		}
		d.Items = append(d.Items, it)
	}
	if err := itemRows.Err(); err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}

	instRows, err := s.db.QueryContext(ctx, `SELECT id, sequence_no, due_on::text, amount_cents, paid_cents, cancelled_cents FROM installments WHERE clinic_id=$1 AND sale_id=$2 ORDER BY sequence_no`, clinicID, saleID)
	if err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}
	defer instRows.Close()
	for instRows.Next() {
		var in Installment
		if err := instRows.Scan(&in.ID, &in.SequenceNo, &in.DueOn, &in.AmountCents, &in.PaidCents, &in.CancelledCents); err != nil {
			return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
		}
		d.Installments = append(d.Installments, in)
	}
	if err := instRows.Err(); err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}

	payRows, err := s.db.QueryContext(ctx, `SELECT id, installment_id, amount_cents, method, received_at FROM payments WHERE clinic_id=$1 AND sale_id=$2 ORDER BY received_at, id`, clinicID, saleID)
	if err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}
	defer payRows.Close()
	for payRows.Next() {
		var p Payment
		if err := payRows.Scan(&p.ID, &p.InstallmentID, &p.AmountCents, &p.Method, &p.ReceivedAt); err != nil {
			return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
		}
		d.Payments = append(d.Payments, p)
	}
	if err := payRows.Err(); err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}

	adjRows, err := s.db.QueryContext(ctx, `SELECT id, kind, amount_cents, effective_at, reason FROM financial_adjustments WHERE clinic_id=$1 AND sale_id=$2 ORDER BY effective_at, id`, clinicID, saleID)
	if err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}
	defer adjRows.Close()
	for adjRows.Next() {
		var a Adjustment
		if err := adjRows.Scan(&a.ID, &a.Kind, &a.AmountCents, &a.EffectiveAt, &a.Reason); err != nil {
			return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
		}
		d.Adjustments = append(d.Adjustments, a)
	}
	if err := adjRows.Err(); err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}

	entRows, err := s.db.QueryContext(ctx, `SELECT id, sale_id, client_id, package_name, total_sessions, remaining_sessions FROM package_entitlements WHERE clinic_id=$1 AND sale_id=$2 ORDER BY id`, clinicID, saleID)
	if err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}
	defer entRows.Close()
	for entRows.Next() {
		var e Entitlement
		if err := entRows.Scan(&e.ID, &e.SaleID, &e.ClientID, &e.PackageName, &e.TotalSessions, &e.RemainingSessions); err != nil {
			return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
		}
		d.Entitlements = append(d.Entitlements, e)
	}
	if err := entRows.Err(); err != nil {
		return SaleDetail{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.get_detail", 503, err)
	}
	return d, nil
}

func (s Store) ListPage(ctx context.Context, codec pagination.Codec, clinicID int64, roleScope string, f Filter) (Page, error) {
	const op = "billing.list_page"
	if f.Limit <= 0 {
		f.Limit = pagination.DefaultLimit
	}
	scope := pagination.Scope{
		List:      "sales",
		ClinicID:  clinicID,
		RoleScope: roleScope,
		Sort:      "recent",
		FilterHash: pagination.FilterHash(map[string]string{
			"month":           f.Month,
			"professional_id": strconv.FormatInt(f.ProfessionalID, 10),
		}),
	}
	var cur pagination.Cursor
	if f.Cursor != "" {
		var err error
		cur, err = codec.Decode(scope, f.Cursor)
		if err != nil {
			return Page{}, err
		}
	}

	args := []any{clinicID, s.now().UTC()}
	where := []string{"s.clinic_id = $1", "s.status = 'confirmed'"}
	if f.ProfessionalID > 0 {
		args = append(args, f.ProfessionalID)
		where = append(where, fmt.Sprintf("s.professional_id = $%d", len(args)))
	}
	backward := f.Dir == "before"
	orderBy := "s.confirmed_at DESC, s.id DESC"
	if f.Cursor != "" {
		args = append(args, cur.Time, cur.ID)
		opSym := "<"
		if backward {
			opSym = ">"
			orderBy = "s.confirmed_at ASC, s.id ASC"
		}
		where = append(where, fmt.Sprintf("(s.confirmed_at, s.id) %s ($%d, $%d)", opSym, len(args)-1, len(args)))
	} else if backward {
		orderBy = "s.confirmed_at ASC, s.id ASC"
	}
	args = append(args, f.Limit+1)
	query := fmt.Sprintf(
		`SELECT s.id, s.client_id, c.name, p.name, s.status, s.gross_cents, s.discount_cents, s.net_cents, s.confirmed_at,
		        COALESCE(inst.paid_cents, 0),
		        COALESCE(inst.open_cents, 0),
		        COALESCE(inst.has_overdue, false),
		        COALESCE(inst.method, '')
		 FROM sales s
		 JOIN clinics cl ON cl.id = s.clinic_id
		 JOIN clients c ON c.clinic_id = s.clinic_id AND c.id = s.client_id
		 JOIN professionals p ON p.clinic_id = s.clinic_id AND p.id = s.professional_id
		 LEFT JOIN LATERAL (
		   SELECT SUM(i.paid_cents) AS paid_cents,
		          SUM(i.amount_cents - i.paid_cents - i.cancelled_cents) AS open_cents,
		          BOOL_OR((i.amount_cents - i.paid_cents - i.cancelled_cents) > 0 AND i.due_on < ($2::timestamptz AT TIME ZONE cl.timezone)::date) AS has_overdue,
		          (SELECT py.method FROM payments py WHERE py.clinic_id = s.clinic_id AND py.sale_id = s.id ORDER BY py.id DESC LIMIT 1) AS method
		   FROM installments i
		   WHERE i.clinic_id = s.clinic_id AND i.sale_id = s.id
		 ) inst ON true
		 WHERE %s
		 ORDER BY %s
		 LIMIT $%d`,
		strings.Join(where, " AND "),
		orderBy,
		len(args),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return Page{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()

	var items []SaleSummary
	for rows.Next() {
		var sm SaleSummary
		var paidCents, openCents int64
		var hasOverdue bool
		if err := rows.Scan(&sm.ID, &sm.ClientID, &sm.ClientName, &sm.ProfessionalName, &sm.Status, &sm.GrossCents, &sm.DiscountCents, &sm.NetCents, &sm.ConfirmedAt, &paidCents, &openCents, &hasOverdue, &sm.PaymentMethod); err != nil {
			return Page{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		switch {
		case sm.NetCents == 0 || openCents <= 0:
			sm.PaymentStatus = "paid"
		case hasOverdue:
			sm.PaymentStatus = "overdue"
		case paidCents > 0:
			sm.PaymentStatus = "partial"
		default:
			sm.PaymentStatus = "open"
		}
		items = append(items, sm)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	hasExtra := len(items) > f.Limit
	if hasExtra {
		items = items[:f.Limit]
	}
	if backward {
		slices.Reverse(items)
	}
	page := Page{Items: items, Limit: f.Limit}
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
		tok, err := codec.Encode(scope, pagination.Cursor{Time: first.ConfirmedAt, ID: first.ID})
		if err != nil {
			return Page{}, err
		}
		page.PrevCursor = tok
	}
	if page.HasNext && len(items) > 0 {
		last := items[len(items)-1]
		tok, err := codec.Encode(scope, pagination.Cursor{Time: last.ConfirmedAt, ID: last.ID})
		if err != nil {
			return Page{}, err
		}
		page.NextCursor = tok
	}
	return page, nil
}

func (s Store) ListByClient(ctx context.Context, clinicID, clientID int64, limit int) ([]SaleSummary, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT s.id, s.client_id, c.name, p.name, s.status, s.gross_cents, s.discount_cents, s.net_cents, s.confirmed_at
		 FROM sales s
		 JOIN clients c ON c.clinic_id = s.clinic_id AND c.id = s.client_id
		 JOIN professionals p ON p.clinic_id = s.clinic_id AND p.id = s.professional_id
		 WHERE s.clinic_id = $1 AND s.client_id = $2
		 ORDER BY s.confirmed_at DESC, s.id DESC
		 LIMIT $3`,
		clinicID, clientID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SaleSummary
	for rows.Next() {
		var sm SaleSummary
		if err := rows.Scan(&sm.ID, &sm.ClientID, &sm.ClientName, &sm.ProfessionalName, &sm.Status, &sm.GrossCents, &sm.DiscountCents, &sm.NetCents, &sm.ConfirmedAt); err != nil {
			return nil, err
		}
		out = append(out, sm)
	}
	return out, rows.Err()
}

// Indicators computes exact accrual (billed), cash (received), and as-of receivable balances.
func (s Store) Indicators(ctx context.Context, clinicID int64, timezone, month string, asOf time.Time) (Indicators, error) {
	loc := dashboard.LoadLocation(timezone)
	if asOf.IsZero() {
		asOf = s.now()
	}
	asOfUTC := asOf.UTC()
	var mStart time.Time
	var err error
	if strings.TrimSpace(month) == "" {
		localNow := asOf.In(loc)
		mStart = time.Date(localNow.Year(), localNow.Month(), 1, 0, 0, 0, 0, loc)
		month = mStart.Format("2006-01")
	} else {
		mStart, err = time.ParseInLocation("2006-01", month, loc)
		if err != nil {
			return Indicators{}, fault.New(fault.CodeInvalidForm, "billing.indicators", 400, err)
		}
	}
	startUTC := mStart.UTC()
	endUTC := mStart.AddDate(0, 1, 0).UTC()
	asOfLocalDate := asOf.In(loc).Format("2006-01-02")

	ind := Indicators{Month: month}
	err = s.db.QueryRowContext(
		ctx,
		`WITH sale_net AS (
		   SELECT s.id, s.client_id,
		          s.net_cents - COALESCE((
		            SELECT SUM(a.amount_cents)
		            FROM financial_adjustments a
		            WHERE a.clinic_id = s.clinic_id AND a.sale_id = s.id AND a.kind = 'return' AND a.effective_at <= $4
		          ), 0) AS effective_net
		   FROM sales s
		   WHERE s.clinic_id = $1 AND s.status = 'confirmed' AND s.confirmed_at >= $2 AND s.confirmed_at < $3 AND s.confirmed_at <= $4
		 )
		 SELECT COALESCE(SUM(effective_net), 0),
		        COUNT(*) FILTER (WHERE effective_net > 0),
		        COUNT(DISTINCT client_id) FILTER (WHERE effective_net > 0)
		 FROM sale_net`,
		clinicID, startUTC, endUTC, asOfUTC,
	).Scan(&ind.BilledCents, &ind.ValidSalesCount, &ind.DistinctBuyers)
	if err != nil {
		return Indicators{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.indicators", 503, err)
	}
	if ind.ValidSalesCount > 0 {
		ind.HasAverageTicket = true
		ind.AverageTicketCents = ind.BilledCents / int64(ind.ValidSalesCount)
	}

	var paidMonth, refundMonth int64
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUM(amount_cents), 0) FROM payments WHERE clinic_id=$1 AND received_at >= $2 AND received_at < $3 AND received_at <= $4`,
		clinicID, startUTC, endUTC, asOfUTC,
	).Scan(&paidMonth); err != nil {
		return Indicators{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.indicators", 503, err)
	}
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUM(amount_cents), 0) FROM financial_adjustments WHERE clinic_id=$1 AND kind='refund' AND effective_at >= $2 AND effective_at < $3 AND effective_at <= $4`,
		clinicID, startUTC, endUTC, asOfUTC,
	).Scan(&refundMonth); err != nil {
		return Indicators{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.indicators", 503, err)
	}
	ind.ReceivedCents = paidMonth - refundMonth

	var totalNet, totalReturns, totalPaid, totalRefunds int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(net_cents), 0) FROM sales WHERE clinic_id=$1 AND status='confirmed' AND confirmed_at <= $2`, clinicID, asOfUTC).Scan(&totalNet); err != nil {
		return Indicators{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.indicators", 503, err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_cents), 0) FROM financial_adjustments WHERE clinic_id=$1 AND kind='return' AND effective_at <= $2`, clinicID, asOfUTC).Scan(&totalReturns); err != nil {
		return Indicators{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.indicators", 503, err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_cents), 0) FROM payments WHERE clinic_id=$1 AND received_at <= $2`, clinicID, asOfUTC).Scan(&totalPaid); err != nil {
		return Indicators{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.indicators", 503, err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount_cents), 0) FROM financial_adjustments WHERE clinic_id=$1 AND kind='refund' AND effective_at <= $2`, clinicID, asOfUTC).Scan(&totalRefunds); err != nil {
		return Indicators{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.indicators", 503, err)
	}
	ind.ReceivableCents = (totalNet - totalReturns) - (totalPaid - totalRefunds)

	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUM(amount_cents - paid_cents - cancelled_cents), 0) FROM installments WHERE clinic_id=$1 AND due_on < $2`,
		clinicID, asOfLocalDate,
	).Scan(&ind.OverdueCents); err != nil {
		return Indicators{}, fault.New(fault.CodeDatabaseQueryFailed, "billing.indicators", 503, err)
	}
	return ind, nil
}
