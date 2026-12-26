package billing

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"estetica/internal/dashboard"
	"estetica/internal/platform/fault"
)

const (
	ProposalStatusSent      = "sent"
	ProposalStatusApproved  = "approved"
	ProposalStatusConverted = "converted"
	ProposalStatusCancelled = "cancelled"
)

type Proposal struct {
	ID               int64
	ClinicID         int64
	ClientID         int64
	ClientName       string
	ClientPhone      string
	ProfessionalID   int64
	ProfessionalName string
	Title            string
	Notes            string
	PublicToken      string
	Status           string
	GrossCents       int64
	DiscountCents    int64
	NetCents         int64
	Installments     int
	ValidUntil       string // YYYY-MM-DD or empty
	Expired          bool
	ApprovedAt       *time.Time
	ApprovedByName   string
	ConvertedSaleID  int64
	CreatedAt        time.Time
}

type ProposalItem struct {
	ID             int64
	CatalogItemID  int64
	ItemKind       string
	ItemName       string
	Quantity       int
	UnitPriceCents int64
	LineTotalCents int64
}

type ProposalDetail struct {
	Proposal
	Items []ProposalItem
}

// PublicProposal exposes only non-sensitive treatment plan metadata for the client approval link.
type PublicProposal struct {
	ClinicName     string
	Timezone       string
	Title          string
	Notes          string
	Status         string
	GrossCents     int64
	DiscountCents  int64
	NetCents       int64
	Installments   int
	ValidUntil     string
	Expired        bool
	ApprovedAt     *time.Time
	ApprovedByName string
	Items          []ProposalItem
}

type CreateProposalInput struct {
	ClientID       int64
	ProfessionalID int64
	Title          string
	Notes          string
	Items          []SaleItemInput
	DiscountCents  int64
	Installments   int
	ValidUntil     string // YYYY-MM-DD optional
}

func newPublicToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func isValidPublicToken(raw string) bool {
	if len(raw) != 64 {
		return false
	}
	_, err := hex.DecodeString(raw)
	return err == nil
}

// CreateProposal saves an itemized commercial proposal with a unique opaque client approval link.
func (s Store) CreateProposal(ctx context.Context, clinicID, actorID int64, in CreateProposalInput) (int64, error) {
	const op = "billing.create_proposal"
	title := strings.TrimSpace(in.Title)
	if title == "" || len(title) > 160 {
		return 0, fault.New(fault.CodeNameRequired, op, 400, nil)
	}
	notes := strings.TrimSpace(in.Notes)
	if len(notes) > 1000 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if in.ClientID <= 0 || in.ProfessionalID <= 0 || len(in.Items) == 0 {
		return 0, fault.New(fault.CodeInactiveReference, op, 400, nil)
	}
	if in.DiscountCents < 0 {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	if in.Installments == 0 {
		in.Installments = 1
	}
	if in.Installments < 1 || in.Installments > 24 {
		return 0, fault.New(fault.CodeInvalidInstallments, op, 400, nil)
	}
	var validUntil sql.NullString
	vu := strings.TrimSpace(in.ValidUntil)
	if vu != "" {
		if _, err := time.Parse("2006-01-02", vu); err != nil {
			return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
		}
		validUntil = sql.NullString{String: vu, Valid: true}
	}
	token, err := newPublicToken()
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var clientActive bool
	if err := tx.QueryRowContext(ctx, `SELECT active FROM clients WHERE clinic_id=$1 AND id=$2`, clinicID, in.ClientID).Scan(&clientActive); errors.Is(err, sql.ErrNoRows) || (err == nil && !clientActive) {
		return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
	} else if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var profActive bool
	if err := tx.QueryRowContext(ctx, `SELECT active FROM professionals WHERE clinic_id=$1 AND id=$2`, clinicID, in.ProfessionalID).Scan(&profActive); errors.Is(err, sql.ErrNoRows) || (err == nil && !profActive) {
		return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
	} else if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	type frozenLine struct {
		itemID  int64
		kind    string
		name    string
		qty     int
		unit    int64
		lineTot int64
	}
	lines := make([]frozenLine, 0, len(in.Items))
	var gross int64
	for _, it := range in.Items {
		if it.CatalogItemID <= 0 || it.Quantity <= 0 || it.Quantity > 1000 {
			return 0, fault.New(fault.CodeInvalidCatalogItem, op, 400, nil)
		}
		var kind, name string
		var price int64
		var active bool
		err := tx.QueryRowContext(
			ctx,
			`SELECT kind, name, price_cents, active FROM catalog_items WHERE clinic_id=$1 AND id=$2`,
			clinicID, it.CatalogItemID,
		).Scan(&kind, &name, &price, &active)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && !active) {
			return 0, fault.New(fault.CodeInactiveReference, op, 409, nil)
		}
		if err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		lineTotal := price * int64(it.Quantity)
		gross += lineTotal
		lines = append(lines, frozenLine{
			itemID:  it.CatalogItemID,
			kind:    kind,
			name:    name,
			qty:     it.Quantity,
			unit:    price,
			lineTot: lineTotal,
		})
	}
	if in.DiscountCents > gross {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	net := gross - in.DiscountCents
	if net > 0 && net < int64(in.Installments) {
		return 0, fault.New(fault.CodeInvalidInstallments, op, 400, nil)
	}

	now := s.now().UTC()
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	var id int64
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO proposals(clinic_id, client_id, professional_id, title, notes, public_token, status, gross_cents, discount_cents, net_cents, installments, valid_until, created_by_account_id, created_at, updated_at)
		 VALUES($1,$2,$3,$4,$5,$6,'sent',$7,$8,$9,$10,$11,$12,$13,$13)
		 RETURNING id`,
		clinicID, in.ClientID, in.ProfessionalID, title, notes, token, gross, in.DiscountCents, net, in.Installments, validUntil, actor, now,
	).Scan(&id)
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	for _, ln := range lines {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO proposal_items(clinic_id, proposal_id, catalog_item_id, item_kind, item_name, quantity, unit_price_cents, line_total_cents)
			 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
			clinicID, id, ln.itemID, ln.kind, ln.name, ln.qty, ln.unit, ln.lineTot,
		); err != nil {
			return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1,$2,'proposal.created','proposal',$3)`,
		clinicID, actor, id,
	); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return id, nil
}

// ListProposals lists recent proposals for a clinic (bounded to <= 100 rows).
func (s Store) ListProposals(ctx context.Context, clinicID int64, tz, statusFilter string, limit int) ([]Proposal, error) {
	const op = "billing.list_proposals"
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	statusFilter = strings.TrimSpace(statusFilter)
	args := []any{clinicID}
	where := "p.clinic_id = $1"
	switch statusFilter {
	case ProposalStatusSent, ProposalStatusApproved, ProposalStatusConverted, ProposalStatusCancelled:
		args = append(args, statusFilter)
		where += fmt.Sprintf(" AND p.status = $%d", len(args))
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(
		ctx,
		fmt.Sprintf(
			`SELECT p.id, p.clinic_id, p.client_id, c.name, c.phone_e164, p.professional_id, pr.name,
			        p.title, p.notes, p.public_token, p.status, p.gross_cents, p.discount_cents, p.net_cents,
			        p.installments, COALESCE(to_char(p.valid_until, 'YYYY-MM-DD'), ''), p.approved_at,
			        p.approved_by_name, COALESCE(p.converted_sale_id, 0), p.created_at
			 FROM proposals p
			 JOIN clients c ON c.clinic_id = p.clinic_id AND c.id = p.client_id
			 JOIN professionals pr ON pr.clinic_id = p.clinic_id AND pr.id = p.professional_id
			 WHERE %s
			 ORDER BY p.created_at DESC, p.id DESC
			 LIMIT $%d`,
			where, len(args),
		),
		args...,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	todayLocal := s.now().In(dashboard.LoadLocation(tz)).Format("2006-01-02")
	var out []Proposal
	for rows.Next() {
		var p Proposal
		var approvedAt sql.NullTime
		if err := rows.Scan(
			&p.ID, &p.ClinicID, &p.ClientID, &p.ClientName, &p.ClientPhone, &p.ProfessionalID, &p.ProfessionalName,
			&p.Title, &p.Notes, &p.PublicToken, &p.Status, &p.GrossCents, &p.DiscountCents, &p.NetCents,
			&p.Installments, &p.ValidUntil, &approvedAt, &p.ApprovedByName, &p.ConvertedSaleID, &p.CreatedAt,
		); err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if approvedAt.Valid {
			t := approvedAt.Time
			p.ApprovedAt = &t
		}
		if p.ValidUntil != "" && p.ValidUntil < todayLocal && (p.Status == ProposalStatusSent || p.Status == ProposalStatusApproved) {
			p.Expired = true
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProposal loads a single proposal with its frozen items scoped to clinicID.
func (s Store) GetProposal(ctx context.Context, clinicID int64, tz string, proposalID int64) (ProposalDetail, error) {
	const op = "billing.get_proposal"
	var d ProposalDetail
	var approvedAt sql.NullTime
	err := s.db.QueryRowContext(
		ctx,
		`SELECT p.id, p.clinic_id, p.client_id, c.name, c.phone_e164, p.professional_id, pr.name,
		        p.title, p.notes, p.public_token, p.status, p.gross_cents, p.discount_cents, p.net_cents,
		        p.installments, COALESCE(to_char(p.valid_until, 'YYYY-MM-DD'), ''), p.approved_at,
		        p.approved_by_name, COALESCE(p.converted_sale_id, 0), p.created_at
		 FROM proposals p
		 JOIN clients c ON c.clinic_id = p.clinic_id AND c.id = p.client_id
		 JOIN professionals pr ON pr.clinic_id = p.clinic_id AND pr.id = p.professional_id
		 WHERE p.clinic_id = $1 AND p.id = $2`,
		clinicID, proposalID,
	).Scan(
		&d.ID, &d.ClinicID, &d.ClientID, &d.ClientName, &d.ClientPhone, &d.ProfessionalID, &d.ProfessionalName,
		&d.Title, &d.Notes, &d.PublicToken, &d.Status, &d.GrossCents, &d.DiscountCents, &d.NetCents,
		&d.Installments, &d.ValidUntil, &approvedAt, &d.ApprovedByName, &d.ConvertedSaleID, &d.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ProposalDetail{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return ProposalDetail{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if approvedAt.Valid {
		t := approvedAt.Time
		d.ApprovedAt = &t
	}
	todayLocal := s.now().In(dashboard.LoadLocation(tz)).Format("2006-01-02")
	if d.ValidUntil != "" && d.ValidUntil < todayLocal && (d.Status == ProposalStatusSent || d.Status == ProposalStatusApproved) {
		d.Expired = true
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, catalog_item_id, item_kind, item_name, quantity, unit_price_cents, line_total_cents
		 FROM proposal_items
		 WHERE clinic_id=$1 AND proposal_id=$2
		 ORDER BY id ASC`,
		clinicID, proposalID,
	)
	if err != nil {
		return ProposalDetail{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	for rows.Next() {
		var it ProposalItem
		if err := rows.Scan(&it.ID, &it.CatalogItemID, &it.ItemKind, &it.ItemName, &it.Quantity, &it.UnitPriceCents, &it.LineTotalCents); err != nil {
			return ProposalDetail{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		d.Items = append(d.Items, it)
	}
	return d, rows.Err()
}

// CancelProposal cancels a sent or approved proposal. Converted proposals cannot be cancelled.
func (s Store) CancelProposal(ctx context.Context, clinicID, actorID, proposalID int64) error {
	const op = "billing.cancel_proposal"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM proposals WHERE clinic_id=$1 AND id=$2 FOR UPDATE`, clinicID, proposalID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if status == ProposalStatusConverted {
		return fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}
	if status == ProposalStatusCancelled {
		return nil
	}
	now := s.now().UTC()
	if _, err := tx.ExecContext(ctx, `UPDATE proposals SET status='cancelled', updated_at=$3 WHERE clinic_id=$1 AND id=$2`, clinicID, proposalID, now); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1,$2,'proposal.cancelled','proposal',$3)`, clinicID, actor, proposalID); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return tx.Commit()
}

// GetPublicProposalByToken loads a non-PII proposal view for client approval.
func (s Store) GetPublicProposalByToken(ctx context.Context, token string) (PublicProposal, error) {
	const op = "billing.public_proposal"
	token = strings.TrimSpace(token)
	if !isValidPublicToken(token) {
		return PublicProposal{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	var clinicID, proposalID int64
	var out PublicProposal
	var approvedAt sql.NullTime
	err := s.db.QueryRowContext(
		ctx,
		`SELECT p.clinic_id, p.id, c.name, c.timezone, p.title, p.notes, p.status,
		        p.gross_cents, p.discount_cents, p.net_cents, p.installments,
		        COALESCE(to_char(p.valid_until, 'YYYY-MM-DD'), ''), p.approved_at, p.approved_by_name
		 FROM proposals p
		 JOIN clinics c ON c.id = p.clinic_id AND c.active
		 WHERE p.public_token = $1`,
		token,
	).Scan(
		&clinicID, &proposalID, &out.ClinicName, &out.Timezone, &out.Title, &out.Notes, &out.Status,
		&out.GrossCents, &out.DiscountCents, &out.NetCents, &out.Installments,
		&out.ValidUntil, &approvedAt, &out.ApprovedByName,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return PublicProposal{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return PublicProposal{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if approvedAt.Valid {
		t := approvedAt.Time
		out.ApprovedAt = &t
	}
	todayLocal := s.now().In(dashboard.LoadLocation(out.Timezone)).Format("2006-01-02")
	if out.ValidUntil != "" && out.ValidUntil < todayLocal && (out.Status == ProposalStatusSent || out.Status == ProposalStatusApproved) {
		out.Expired = true
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, catalog_item_id, item_kind, item_name, quantity, unit_price_cents, line_total_cents
		 FROM proposal_items
		 WHERE clinic_id=$1 AND proposal_id=$2
		 ORDER BY id ASC`,
		clinicID, proposalID,
	)
	if err != nil {
		return PublicProposal{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	for rows.Next() {
		var it ProposalItem
		if err := rows.Scan(&it.ID, &it.CatalogItemID, &it.ItemKind, &it.ItemName, &it.Quantity, &it.UnitPriceCents, &it.LineTotalCents); err != nil {
			return PublicProposal{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		out.Items = append(out.Items, it)
	}
	return out, rows.Err()
}

// ApprovePublicProposal records client approval idempotently for a valid non-expired proposal.
func (s Store) ApprovePublicProposal(ctx context.Context, token, approverName string) error {
	const op = "billing.approve_public_proposal"
	token = strings.TrimSpace(token)
	if !isValidPublicToken(token) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	name := strings.TrimSpace(approverName)
	if len(name) < 2 || len(name) > 120 {
		return fault.New(fault.CodeNameRequired, op, 400, nil)
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var clinicID, proposalID int64
	var status, tz, validUntil string
	err = tx.QueryRowContext(
		ctx,
		`SELECT p.clinic_id, p.id, p.status, c.timezone, COALESCE(to_char(p.valid_until, 'YYYY-MM-DD'), '')
		 FROM proposals p
		 JOIN clinics c ON c.id = p.clinic_id AND c.active
		 WHERE p.public_token = $1
		 FOR UPDATE OF p`,
		token,
	).Scan(&clinicID, &proposalID, &status, &tz, &validUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if status == ProposalStatusApproved {
		return nil
	}
	if status != ProposalStatusSent {
		return fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}
	todayLocal := s.now().In(dashboard.LoadLocation(tz)).Format("2006-01-02")
	if validUntil != "" && validUntil < todayLocal {
		return fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}
	now := s.now().UTC()
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE proposals SET status='approved', approved_at=$3, approved_by_name=$4, updated_at=$3 WHERE clinic_id=$1 AND id=$2`,
		clinicID, proposalID, now, name,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, action, resource_type, resource_id) VALUES($1,'proposal.approved','proposal',$2)`,
		clinicID, proposalID,
	); err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return tx.Commit()
}

// ConvertProposalToSale converts a sent or approved proposal into a confirmed sale idempotently.
// Returning (saleID, firstInstallmentID, err) lets callers immediately generate an online charge link.
func (s Store) ConvertProposalToSale(ctx context.Context, clinicID, actorID, proposalID int64, firstDueOn string) (int64, int64, error) {
	const op = "billing.convert_proposal"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	var status, title string
	var clientID, profID, discountCents, existingSaleID int64
	var installments int
	err = tx.QueryRowContext(
		ctx,
		`SELECT status, title, client_id, professional_id, discount_cents, installments, COALESCE(converted_sale_id, 0)
		 FROM proposals
		 WHERE clinic_id=$1 AND id=$2
		 FOR UPDATE`,
		clinicID, proposalID,
	).Scan(&status, &title, &clientID, &profID, &discountCents, &installments, &existingSaleID)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return 0, 0, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		_ = tx.Rollback()
		return 0, 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if status == ProposalStatusCancelled {
		_ = tx.Rollback()
		return 0, 0, fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}
	if status == ProposalStatusConverted && existingSaleID > 0 {
		_ = tx.Rollback()
		var instID int64
		_ = s.db.QueryRowContext(
			ctx,
			`SELECT id FROM installments WHERE clinic_id=$1 AND sale_id=$2 ORDER BY sequence_no ASC LIMIT 1`,
			clinicID, existingSaleID,
		).Scan(&instID)
		return existingSaleID, instID, nil
	}

	rows, err := tx.QueryContext(
		ctx,
		`SELECT catalog_item_id, quantity FROM proposal_items WHERE clinic_id=$1 AND proposal_id=$2 ORDER BY id ASC`,
		clinicID, proposalID,
	)
	if err != nil {
		_ = tx.Rollback()
		return 0, 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var items []SaleItemInput
	for rows.Next() {
		var it SaleItemInput
		if err := rows.Scan(&it.CatalogItemID, &it.Quantity); err != nil {
			rows.Close()
			_ = tx.Rollback()
			return 0, 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		_ = tx.Rollback()
		return 0, 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}

	idem := fmt.Sprintf("proposal:%d", proposalID)
	saleID, err := s.CreateAndConfirmSale(ctx, clinicID, actorID, CreateSaleInput{
		ClientID:       clientID,
		ProfessionalID: profID,
		Items:          items,
		DiscountCents:  discountCents,
		Installments:   installments,
		FirstDueOn:     strings.TrimSpace(firstDueOn),
		Notes:          "Orçamento: " + title,
		IdempotencyKey: idem,
	})
	if err != nil {
		return 0, 0, err
	}

	utx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return saleID, 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = utx.Rollback() }()
	now := s.now().UTC()
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := utx.ExecContext(
		ctx,
		`UPDATE proposals
		 SET status='converted', converted_sale_id=$3, updated_at=$4
		 WHERE clinic_id=$1 AND id=$2 AND converted_sale_id IS NULL`,
		clinicID, proposalID, saleID, now,
	); err != nil {
		return saleID, 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if _, err := utx.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1,$2,'proposal.converted','proposal',$3)`,
		clinicID, actor, proposalID,
	); err != nil {
		return saleID, 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := utx.Commit(); err != nil {
		return saleID, 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}

	var firstInstID int64
	_ = s.db.QueryRowContext(
		ctx,
		`SELECT id FROM installments WHERE clinic_id=$1 AND sale_id=$2 ORDER BY sequence_no ASC LIMIT 1`,
		clinicID, saleID,
	).Scan(&firstInstID)
	return saleID, firstInstID, nil
}
