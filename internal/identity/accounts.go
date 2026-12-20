package identity

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/mail"
	"strings"

	"estetica/internal/platform/fault"
	"github.com/lib/pq"
)

func (s Store) Create(ctx context.Context, clinic, email, p string) error {
	email = Normalize(email)
	clinic = strings.TrimSpace(clinic)
	a, e := mail.ParseAddress(email)
	if e != nil || a.Address != email {
		return fault.New(fault.CodeInvalidEmail, "account.create", 400, e)
	}
	if clinic == "" {
		return fault.New(fault.CodeClinicRequired, "account.create", 400, nil)
	}
	if !ValidPassword(p, email) {
		return fault.New(fault.CodePasswordPolicyViolation, "account.create", 400, nil)
	}
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return fault.New(fault.CodeTransactionBeginFailed, "account.create", 503, e)
	}
	defer func() { _ = tx.Rollback() }()

	salt := make([]byte, 16)
	if _, e = rand.Read(salt); e != nil {
		return fault.New(fault.CodeAccountCreateFailed, "account.create", 500, e)
	}
	var accountID int64
	e = tx.QueryRowContext(ctx, "INSERT INTO accounts(clinic,email,salt,hash) VALUES($1,$2,$3,$4) RETURNING id", clinic, email, salt, Derive(p, salt)).Scan(&accountID)
	if e != nil {
		var pg *pq.Error
		if errors.As(e, &pg) && pg.Code == "23505" {
			return fault.New(fault.CodeAccountAlreadyExists, "account.create", 409, e)
		}
		return fault.New(fault.CodeAccountCreateFailed, "account.create", 503, e)
	}
	// Always create a distinct clinic entity; never merge accounts by clinic text.
	var clinicID int64
	if e = tx.QueryRowContext(ctx, "INSERT INTO clinics(name) VALUES($1) RETURNING id", clinic).Scan(&clinicID); e != nil {
		return fault.New(fault.CodeAccountCreateFailed, "account.create", 503, e)
	}
	if _, e = tx.ExecContext(ctx, "INSERT INTO memberships(clinic_id,account_id,role_owner,role_operator,role_finance,active) VALUES($1,$2,true,true,true,true)", clinicID, accountID); e != nil {
		return fault.New(fault.CodeAccountCreateFailed, "account.create", 503, e)
	}
	if e = recordAudit(ctx, tx, sql.NullInt64{Int64: clinicID, Valid: true}, sql.NullInt64{Int64: accountID, Valid: true}, "account.created", "account", accountID); e != nil {
		return fault.New(fault.CodeAccountCreateFailed, "account.create", 503, e)
	}
	if e = tx.Commit(); e != nil {
		return fault.New(fault.CodeTransactionCommitFailed, "account.create", 503, e)
	}
	return nil
}
