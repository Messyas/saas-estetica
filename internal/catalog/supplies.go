package catalog

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"estetica/internal/platform/fault"
	"github.com/lib/pq"
)

const (
	SupplyMovementIn      = "in"
	SupplyMovementConsume = "consume"
	SupplyMovementLoss    = "loss"
	SupplyMovementAdjust  = "adjust"
)

type SupplyItem struct {
	ID                int64
	ClinicID          int64
	Name              string
	Unit              string
	MinQuantity       int
	Active            bool
	TotalRemaining    int // non-expired remaining units
	ExpiringSoonCount int // lots expiring in <= 30 days
	ExpiredCount      int // lots expired with remaining > 0
	LowStock          bool
	Lots              []SupplyLot
}

type SupplyItemInput struct {
	Name        string
	Unit        string
	MinQuantity int
}

type SupplyLot struct {
	ID                int64
	ClinicID          int64
	SupplyID          int64
	SupplyName        string
	SupplyUnit        string
	LotCode           string
	ExpiresOn         string // YYYY-MM-DD or empty
	InitialQuantity   int
	RemainingQuantity int
	UnitCostCents     int64
	Expired           bool
	ExpiringSoon      bool
	ReceivedAt        time.Time
	Notes             string
}

type SupplyLotInput struct {
	LotCode         string
	ExpiresOn       string // YYYY-MM-DD optional
	InitialQuantity int
	UnitCostCents   int64
	Notes           string
}

type ConsumeSupplyInput struct {
	LotID          int64
	Quantity       int
	Kind           string // "consume" | "loss"
	AppointmentID  int64  // optional
	Reason         string
	IdempotencyKey string
	TodayLocal     string // YYYY-MM-DD in clinic timezone
}

type SupplyMovement struct {
	ID            int64
	SupplyID      int64
	SupplyName    string
	SupplyUnit    string
	LotID         int64
	LotCode       string
	ExpiresOn     string
	AppointmentID int64
	Kind          string
	QuantityDelta int
	Reason        string
	CreatedAt     time.Time
}

func (s Store) CreateSupply(ctx context.Context, clinicID, actorID int64, in SupplyItemInput) (int64, error) {
	const op = "catalog.create_supply"
	name := strings.TrimSpace(in.Name)
	unit := strings.TrimSpace(in.Unit)
	if name == "" || len(name) > 120 {
		return 0, fault.New(fault.CodeNameRequired, op, 400, nil)
	}
	if unit == "" || len(unit) > 24 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if in.MinQuantity < 0 || in.MinQuantity > 1000000 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	var id int64
	err := s.db.QueryRowContext(
		ctx,
		`INSERT INTO supply_items(clinic_id, name, unit, min_quantity, active)
		 VALUES($1,$2,$3,$4,true)
		 RETURNING id`,
		clinicID, name, unit, in.MinQuantity,
	).Scan(&id)
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'supply.created','supply_item',$3)`, clinicID, actor, id)
	return id, nil
}

func (s Store) ToggleSupply(ctx context.Context, clinicID, actorID, id int64) error {
	const op = "catalog.toggle_supply"
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE supply_items SET active = NOT active, updated_at = now() WHERE clinic_id=$1 AND id=$2`,
		clinicID, id,
	)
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
	_, _ = s.db.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'supply.toggled','supply_item',$3)`, clinicID, actor, id)
	return nil
}

func (s Store) AddSupplyLot(ctx context.Context, clinicID, actorID, supplyID int64, in SupplyLotInput) (int64, error) {
	const op = "catalog.add_supply_lot"
	code := strings.TrimSpace(in.LotCode)
	if code == "" || len(code) > 64 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if in.InitialQuantity <= 0 || in.InitialQuantity > 1000000 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if in.UnitCostCents < 0 {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	notes := strings.TrimSpace(in.Notes)
	if len(notes) > 500 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	var exp sql.NullString
	expRaw := strings.TrimSpace(in.ExpiresOn)
	if expRaw != "" {
		if _, err := time.Parse("2006-01-02", expRaw); err != nil {
			return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
		}
		exp = sql.NullString{String: expRaw, Valid: true}
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var active bool
	err = tx.QueryRowContext(ctx, `SELECT active FROM supply_items WHERE clinic_id=$1 AND id=$2`, clinicID, supplyID).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !active) {
		return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var lotID int64
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO supply_lots(clinic_id, supply_id, lot_code, expires_on, initial_quantity, remaining_quantity, unit_cost_cents, notes)
		 VALUES($1,$2,$3,$4,$5,$5,$6,$7)
		 RETURNING id`,
		clinicID, supplyID, code, exp, in.InitialQuantity, in.UnitCostCents, notes,
	).Scan(&lotID)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return 0, fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
		}
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO supply_movements(clinic_id, supply_id, lot_id, kind, quantity_delta, reason, actor_account_id)
		 VALUES($1,$2,$3,'in',$4,$5,$6)`,
		clinicID, supplyID, lotID, in.InitialQuantity, "Entrada de lote", actor,
	); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1,$2,'supply_lot.added','supply_lot',$3)`,
		clinicID, actor, lotID,
	); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return lotID, nil
}

// ConsumeSupplyLot deducts quantity from a specific lot atomically with idempotency and expiry enforcement.
func (s Store) ConsumeSupplyLot(ctx context.Context, clinicID, actorID int64, in ConsumeSupplyInput) error {
	const op = "catalog.consume_supply_lot"
	if in.LotID <= 0 || in.Quantity <= 0 || in.Quantity > 100000 {
		return fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = SupplyMovementConsume
	}
	if kind != SupplyMovementConsume && kind != SupplyMovementLoss {
		return fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	reason := strings.TrimSpace(in.Reason)
	if len(reason) > 300 {
		return fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	todayLocal := strings.TrimSpace(in.TodayLocal)
	if todayLocal == "" {
		todayLocal = time.Now().UTC().Format("2006-01-02")
	}
	idemKey := strings.TrimSpace(in.IdempotencyKey)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	if idemKey != "" {
		var existingID int64
		err := tx.QueryRowContext(
			ctx,
			`SELECT id FROM supply_movements WHERE clinic_id=$1 AND idempotency_key=$2`,
			clinicID, idemKey,
		).Scan(&existingID)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}

	var supplyID int64
	var remaining int
	var expiresOn string
	var supplyActive bool
	err = tx.QueryRowContext(
		ctx,
		`SELECT l.supply_id, l.remaining_quantity, COALESCE(to_char(l.expires_on, 'YYYY-MM-DD'), ''), si.active
		 FROM supply_lots l
		 JOIN supply_items si ON si.clinic_id = l.clinic_id AND si.id = l.supply_id
		 WHERE l.clinic_id = $1 AND l.id = $2
		 FOR UPDATE OF l`,
		clinicID, in.LotID,
	).Scan(&supplyID, &remaining, &expiresOn, &supplyActive)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if !supplyActive {
		return fault.New(fault.CodeInactiveReference, op, 409, nil)
	}
	if kind == SupplyMovementConsume && expiresOn != "" && expiresOn < todayLocal {
		return fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}
	if remaining < in.Quantity {
		return fault.New(fault.CodeInsufficientCredits, op, 409, nil)
	}

	var apptID sql.NullInt64
	if in.AppointmentID > 0 {
		var ok bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM appointments WHERE clinic_id=$1 AND id=$2)`, clinicID, in.AppointmentID).Scan(&ok); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if !ok {
			return fault.New(fault.CodeInactiveReference, op, 404, nil)
		}
		apptID = sql.NullInt64{Int64: in.AppointmentID, Valid: true}
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE supply_lots SET remaining_quantity = remaining_quantity - $3 WHERE clinic_id=$1 AND id=$2`,
		clinicID, in.LotID, in.Quantity,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	var movID int64
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO supply_movements(clinic_id, supply_id, lot_id, appointment_id, kind, quantity_delta, reason, idempotency_key, actor_account_id)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)
		 RETURNING id`,
		clinicID, supplyID, in.LotID, apptID, kind, -in.Quantity, reason, idemKey, actor,
	).Scan(&movID)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" && idemKey != "" {
			return nil
		}
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1,$2,'supply.consumed','supply_movement',$3)`,
		clinicID, actor, movID,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return tx.Commit()
}

// ListSupplies returns supplies with active remaining lots and low-stock / expiry indicators.
func (s Store) ListSupplies(ctx context.Context, clinicID int64, todayLocal string, activeOnly bool) ([]SupplyItem, error) {
	const op = "catalog.list_supplies"
	if todayLocal == "" {
		todayLocal = time.Now().UTC().Format("2006-01-02")
	}
	soonLimit := todayLocal
	if d, err := time.Parse("2006-01-02", todayLocal); err == nil {
		soonLimit = d.AddDate(0, 0, 30).Format("2006-01-02")
	}
	query := `SELECT id, clinic_id, name, unit, min_quantity, active FROM supply_items WHERE clinic_id=$1`
	if activeOnly {
		query += ` AND active=true`
	}
	query += ` ORDER BY name ASC, id ASC`
	rows, err := s.db.QueryContext(ctx, query, clinicID)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var items []SupplyItem
	idxByID := map[int64]int{}
	for rows.Next() {
		var si SupplyItem
		if err := rows.Scan(&si.ID, &si.ClinicID, &si.Name, &si.Unit, &si.MinQuantity, &si.Active); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		idxByID[si.ID] = len(items)
		items = append(items, si)
	}
	if err := rows.Err(); err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if len(items) == 0 {
		return items, nil
	}

	lRows, err := s.db.QueryContext(
		ctx,
		`SELECT id, clinic_id, supply_id, lot_code, COALESCE(to_char(expires_on, 'YYYY-MM-DD'), ''),
		        initial_quantity, remaining_quantity, unit_cost_cents, received_at, notes
		 FROM supply_lots
		 WHERE clinic_id=$1 AND remaining_quantity > 0
		 ORDER BY expires_on ASC NULLS LAST, id ASC`,
		clinicID,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer lRows.Close()
	for lRows.Next() {
		var lot SupplyLot
		if err := lRows.Scan(&lot.ID, &lot.ClinicID, &lot.SupplyID, &lot.LotCode, &lot.ExpiresOn,
			&lot.InitialQuantity, &lot.RemainingQuantity, &lot.UnitCostCents, &lot.ReceivedAt, &lot.Notes); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		idx, ok := idxByID[lot.SupplyID]
		if !ok {
			continue
		}
		lot.SupplyName = items[idx].Name
		lot.SupplyUnit = items[idx].Unit
		if lot.ExpiresOn != "" && lot.ExpiresOn < todayLocal {
			lot.Expired = true
			items[idx].ExpiredCount++
		} else {
			items[idx].TotalRemaining += lot.RemainingQuantity
			if lot.ExpiresOn != "" && lot.ExpiresOn <= soonLimit {
				lot.ExpiringSoon = true
				items[idx].ExpiringSoonCount++
			}
		}
		items[idx].Lots = append(items[idx].Lots, lot)
	}
	if err := lRows.Err(); err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	for i := range items {
		if items[i].Active && items[i].MinQuantity > 0 && items[i].TotalRemaining <= items[i].MinQuantity {
			items[i].LowStock = true
		}
	}
	return items, nil
}

// ListAvailableLots returns non-expired remaining lots ordered FEFO (earliest expiry first).
func (s Store) ListAvailableLots(ctx context.Context, clinicID int64, todayLocal string) ([]SupplyLot, error) {
	const op = "catalog.list_available_lots"
	if todayLocal == "" {
		todayLocal = time.Now().UTC().Format("2006-01-02")
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT l.id, l.clinic_id, l.supply_id, si.name, si.unit, l.lot_code,
		        COALESCE(to_char(l.expires_on, 'YYYY-MM-DD'), ''), l.initial_quantity, l.remaining_quantity,
		        l.unit_cost_cents, l.received_at, l.notes
		 FROM supply_lots l
		 JOIN supply_items si ON si.clinic_id = l.clinic_id AND si.id = l.supply_id
		 WHERE l.clinic_id=$1 AND si.active=true AND l.remaining_quantity > 0
		   AND (l.expires_on IS NULL OR l.expires_on >= $2)
		 ORDER BY si.name ASC, l.expires_on ASC NULLS LAST, l.id ASC`,
		clinicID, todayLocal,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var out []SupplyLot
	for rows.Next() {
		var lot SupplyLot
		if err := rows.Scan(&lot.ID, &lot.ClinicID, &lot.SupplyID, &lot.SupplyName, &lot.SupplyUnit,
			&lot.LotCode, &lot.ExpiresOn, &lot.InitialQuantity, &lot.RemainingQuantity,
			&lot.UnitCostCents, &lot.ReceivedAt, &lot.Notes); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		out = append(out, lot)
	}
	return out, rows.Err()
}

// ListSupplyMovementsByAppointment lists supplies consumed during a specific appointment.
func (s Store) ListSupplyMovementsByAppointment(ctx context.Context, clinicID, appointmentID int64) ([]SupplyMovement, error) {
	const op = "catalog.list_appointment_supplies"
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT m.id, m.supply_id, si.name, si.unit, m.lot_id, l.lot_code,
		        COALESCE(to_char(l.expires_on, 'YYYY-MM-DD'), ''), COALESCE(m.appointment_id, 0),
		        m.kind, m.quantity_delta, m.reason, m.created_at
		 FROM supply_movements m
		 JOIN supply_items si ON si.clinic_id = m.clinic_id AND si.id = m.supply_id
		 JOIN supply_lots l ON l.clinic_id = m.clinic_id AND l.id = m.lot_id
		 WHERE m.clinic_id=$1 AND m.appointment_id=$2
		 ORDER BY m.id DESC`,
		clinicID, appointmentID,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var out []SupplyMovement
	for rows.Next() {
		var mv SupplyMovement
		if err := rows.Scan(&mv.ID, &mv.SupplyID, &mv.SupplyName, &mv.SupplyUnit, &mv.LotID, &mv.LotCode,
			&mv.ExpiresOn, &mv.AppointmentID, &mv.Kind, &mv.QuantityDelta, &mv.Reason, &mv.CreatedAt); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		out = append(out, mv)
	}
	return out, rows.Err()
}

// ListRecentSupplyMovements returns recent inventory movements for the clinic.
func (s Store) ListRecentSupplyMovements(ctx context.Context, clinicID int64, limit int) ([]SupplyMovement, error) {
	const op = "catalog.list_recent_supply_movements"
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT m.id, m.supply_id, si.name, si.unit, m.lot_id, l.lot_code,
		        COALESCE(to_char(l.expires_on, 'YYYY-MM-DD'), ''), COALESCE(m.appointment_id, 0),
		        m.kind, m.quantity_delta, m.reason, m.created_at
		 FROM supply_movements m
		 JOIN supply_items si ON si.clinic_id = m.clinic_id AND si.id = m.supply_id
		 JOIN supply_lots l ON l.clinic_id = m.clinic_id AND l.id = m.lot_id
		 WHERE m.clinic_id=$1
		 ORDER BY m.created_at DESC, m.id DESC
		 LIMIT $2`,
		clinicID, limit,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var out []SupplyMovement
	for rows.Next() {
		var mv SupplyMovement
		if err := rows.Scan(&mv.ID, &mv.SupplyID, &mv.SupplyName, &mv.SupplyUnit, &mv.LotID, &mv.LotCode,
			&mv.ExpiresOn, &mv.AppointmentID, &mv.Kind, &mv.QuantityDelta, &mv.Reason, &mv.CreatedAt); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		out = append(out, mv)
	}
	return out, rows.Err()
}

