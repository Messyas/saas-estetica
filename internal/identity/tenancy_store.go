package identity

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/mail"

	"estetica/internal/platform/fault"
	"github.com/lib/pq"
)

func recordAudit(ctx context.Context, tx *sql.Tx, clinicID sql.NullInt64, actorID sql.NullInt64, action, resourceType string, resourceID int64) error {
	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id) VALUES($1, $2, $3, $4, $5)`,
		clinicID, actorID, action, resourceType, resourceID,
	)
	return err
}

func (s Store) AccountByEmail(ctx context.Context, email string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, "SELECT id FROM accounts WHERE email=$1", Normalize(email)).Scan(&id)
	return id, err
}

func (s Store) CreateMember(ctx context.Context, clinicID, actorAccountID int64, email, password string, roles Roles) (int64, error) {
	const op = "identity.create_member"
	email = Normalize(email)
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return 0, fault.New(fault.CodeInvalidEmail, op, 400, err)
	}
	if !ValidPassword(password, email) {
		return 0, fault.New(fault.CodePasswordPolicyViolation, op, 400, nil)
	}
	if !roles.Valid() {
		return 0, fault.New(fault.CodeInvalidRole, op, 400, nil)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var clinicName string
	err = tx.QueryRowContext(ctx, "SELECT name FROM clinics WHERE id=$1 AND active", clinicID).Scan(&clinicName)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return 0, fault.New(fault.CodeAccountCreateFailed, op, 500, err)
	}
	var accountID int64
	err = tx.QueryRowContext(
		ctx,
		"INSERT INTO accounts(clinic,email,salt,hash) VALUES($1,$2,$3,$4) RETURNING id",
		clinicName, email, salt, Derive(password, salt),
	).Scan(&accountID)
	if err != nil {
		var pg *pq.Error
		if errors.As(err, &pg) && pg.Code == "23505" {
			return 0, fault.New(fault.CodeAccountAlreadyExists, op, 409, err)
		}
		return 0, fault.New(fault.CodeAccountCreateFailed, op, 503, err)
	}

	_, err = tx.ExecContext(
		ctx,
		`INSERT INTO memberships(clinic_id, account_id, role_owner, role_operator, role_finance, role_clinical, active)
VALUES($1, $2, $3, $4, $5, $6, true)`,
		clinicID, accountID, roles.Owner, roles.Operator, roles.Finance, roles.Clinical,
	)
	if err != nil {
		return 0, fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorAccountID > 0 {
		actor = sql.NullInt64{Int64: actorAccountID, Valid: true}
	}
	if err := recordAudit(ctx, tx, sql.NullInt64{Int64: clinicID, Valid: true}, actor, "member.created", "membership", accountID); err != nil {
		return 0, fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return accountID, nil
}

func (s Store) AddExistingMember(ctx context.Context, clinicID, accountID, actorAccountID int64, roles Roles) error {
	const op = "identity.add_member"
	if !roles.Valid() {
		return fault.New(fault.CodeInvalidRole, op, 400, nil)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var lockedID int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM clinics WHERE id=$1 AND active FOR UPDATE", clinicID).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	_, err = tx.ExecContext(
		ctx,
		`INSERT INTO memberships(clinic_id, account_id, role_owner, role_operator, role_finance, role_clinical, active)
VALUES($1, $2, $3, $4, $5, $6, true)
ON CONFLICT (clinic_id, account_id) DO UPDATE SET
  role_owner = excluded.role_owner,
  role_operator = excluded.role_operator,
  role_finance = excluded.role_finance,
  role_clinical = excluded.role_clinical,
  active = true`,
		clinicID, accountID, roles.Owner, roles.Operator, roles.Finance, roles.Clinical,
	)
	if err != nil {
		return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorAccountID > 0 {
		actor = sql.NullInt64{Int64: actorAccountID, Valid: true}
	}
	if err := recordAudit(ctx, tx, sql.NullInt64{Int64: clinicID, Valid: true}, actor, "member.added", "membership", accountID); err != nil {
		return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) ListMembers(ctx context.Context, clinicID int64) ([]Member, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT m.id, m.account_id, m.clinic_id, a.email, m.role_owner, m.role_operator, m.role_finance, m.role_clinical, m.active
FROM memberships m
JOIN accounts a ON a.id = m.account_id
WHERE m.clinic_id = $1
ORDER BY m.id ASC`,
		clinicID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var members []Member
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.MembershipID, &m.AccountID, &m.ClinicID, &m.Email, &m.Roles.Owner, &m.Roles.Operator, &m.Roles.Finance, &m.Roles.Clinical, &m.Active); err != nil {
			return nil, err
		}
		members = append(members, m)
	}
	return members, rows.Err()
}

func (s Store) ListAccountClinics(ctx context.Context, accountID int64) ([]ClinicMembership, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT c.id, c.name, c.timezone, c.currency, m.role_owner, m.role_operator, m.role_finance, m.role_clinical, m.active
FROM memberships m
JOIN clinics c ON c.id = m.clinic_id
WHERE m.account_id = $1 AND m.active AND c.active
ORDER BY m.clinic_id ASC`,
		accountID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var clinics []ClinicMembership
	for rows.Next() {
		var c ClinicMembership
		if err := rows.Scan(&c.ClinicID, &c.ClinicName, &c.Timezone, &c.Currency, &c.Roles.Owner, &c.Roles.Operator, &c.Roles.Finance, &c.Roles.Clinical, &c.Active); err != nil {
			return nil, err
		}
		clinics = append(clinics, c)
	}
	return clinics, rows.Err()
}

func (s Store) SwitchSessionClinic(ctx context.Context, token []byte, clinicID int64) error {
	var updated int64
	err := s.db.QueryRowContext(
		ctx,
		`UPDATE sessions s
SET clinic_id = $2
FROM memberships m
JOIN clinics c ON c.id = m.clinic_id
WHERE s.token = $1
  AND NOT s.pending
  AND s.expires > now()
  AND m.account_id = s.account
  AND m.clinic_id = $2
  AND m.active
  AND c.active
RETURNING s.clinic_id`,
		token, clinicID,
	).Scan(&updated)
	return err
}

func (s Store) UpdateMemberRoles(ctx context.Context, clinicID, memberAccountID, actorAccountID int64, roles Roles) error {
	const op = "identity.update_member_roles"
	if !roles.Valid() {
		return fault.New(fault.CodeInvalidRole, op, 400, nil)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	// Serialize owner transitions within the clinic to prevent removing the last active owner.
	var lockedID int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM clinics WHERE id=$1 FOR UPDATE", clinicID).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var currentlyOwner, currentlyActive bool
	err = tx.QueryRowContext(
		ctx,
		"SELECT role_owner, active FROM memberships WHERE clinic_id=$1 AND account_id=$2 FOR UPDATE",
		clinicID, memberAccountID,
	).Scan(&currentlyOwner, &currentlyActive)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	if currentlyOwner && currentlyActive && !roles.Owner {
		var owners int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM memberships WHERE clinic_id=$1 AND active AND role_owner", clinicID).Scan(&owners); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if owners <= 1 {
			return fault.New(fault.CodeLastOwnerProtected, op, 409, nil)
		}
	}

	_, err = tx.ExecContext(
		ctx,
		"UPDATE memberships SET role_owner=$3, role_operator=$4, role_finance=$5, role_clinical=$6 WHERE clinic_id=$1 AND account_id=$2",
		clinicID, memberAccountID, roles.Owner, roles.Operator, roles.Finance, roles.Clinical,
	)
	if err != nil {
		return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	var actor sql.NullInt64
	if actorAccountID > 0 {
		actor = sql.NullInt64{Int64: actorAccountID, Valid: true}
	}
	if err := recordAudit(ctx, tx, sql.NullInt64{Int64: clinicID, Valid: true}, actor, "member.roles_updated", "membership", memberAccountID); err != nil {
		return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) SetMemberActive(ctx context.Context, clinicID, memberAccountID, actorAccountID int64, active bool) error {
	const op = "identity.set_member_active"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	// Serialize owner transitions within the clinic to prevent deactivating the last active owner.
	var lockedID int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM clinics WHERE id=$1 FOR UPDATE", clinicID).Scan(&lockedID)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var currentlyOwner, currentlyActive bool
	err = tx.QueryRowContext(
		ctx,
		"SELECT role_owner, active FROM memberships WHERE clinic_id=$1 AND account_id=$2 FOR UPDATE",
		clinicID, memberAccountID,
	).Scan(&currentlyOwner, &currentlyActive)
	if errors.Is(err, sql.ErrNoRows) {
		return fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	if !active && currentlyOwner && currentlyActive {
		var owners int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM memberships WHERE clinic_id=$1 AND active AND role_owner", clinicID).Scan(&owners); err != nil {
			return fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		if owners <= 1 {
			return fault.New(fault.CodeLastOwnerProtected, op, 409, nil)
		}
	}

	if _, err := tx.ExecContext(ctx, "UPDATE memberships SET active=$3 WHERE clinic_id=$1 AND account_id=$2", clinicID, memberAccountID, active); err != nil {
		return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	if !active {
		if _, err := tx.ExecContext(ctx, "UPDATE sessions SET clinic_id=NULL WHERE account=$1 AND clinic_id=$2", memberAccountID, clinicID); err != nil {
			return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
		}
	}
	action := "member.enabled"
	if !active {
		action = "member.disabled"
	}
	var actor sql.NullInt64
	if actorAccountID > 0 {
		actor = sql.NullInt64{Int64: actorAccountID, Valid: true}
	}
	if err := recordAudit(ctx, tx, sql.NullInt64{Int64: clinicID, Valid: true}, actor, action, "membership", memberAccountID); err != nil {
		return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) GrantPlatformRole(ctx context.Context, accountID int64, admin, financeRead bool) error {
	const op = "identity.grant_platform_role"
	if financeRead && !admin {
		return fault.New(fault.CodeInvalidRole, op, 400, nil)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(
		ctx,
		`INSERT INTO platform_roles(account_id, platform_admin, platform_finance_read, active, updated_at)
VALUES($1, $2, $3, true, now())
ON CONFLICT (account_id) DO UPDATE SET
  platform_admin = excluded.platform_admin,
  platform_finance_read = excluded.platform_finance_read,
  active = true,
  updated_at = now()`,
		accountID, admin, financeRead,
	)
	if err != nil {
		return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	if err := recordAudit(ctx, tx, sql.NullInt64{}, sql.NullInt64{}, "platform_role.granted", "account", accountID); err != nil {
		return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}

func (s Store) RevokePlatformRole(ctx context.Context, accountID int64) error {
	const op = "identity.revoke_platform_role"
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.ExecContext(
		ctx,
		`UPDATE platform_roles
SET platform_admin = false, platform_finance_read = false, active = false, updated_at = now()
WHERE account_id = $1`,
		accountID,
	)
	if err != nil {
		return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	if err := recordAudit(ctx, tx, sql.NullInt64{}, sql.NullInt64{}, "platform_role.revoked", "account", accountID); err != nil {
		return fault.New(fault.CodeSecurityUpdateFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return nil
}
