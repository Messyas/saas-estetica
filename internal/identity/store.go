// Package identity owns account, session and authentication persistence.
// SQL is explicit and typed; HTTP and template packages are not dependencies.
package identity

import (
	"context"
	"database/sql"
)

type Store struct{ db *sql.DB }

func NewStore(db *sql.DB) Store { return Store{db: db} }

type Tx struct {
	tx  *sql.Tx
	ctx context.Context
}

func (s Store) Begin(ctx context.Context) (*Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &Tx{tx: tx, ctx: ctx}, nil
}
func (t *Tx) Commit() error   { return t.tx.Commit() }
func (t *Tx) Rollback() error { return t.tx.Rollback() }

type AccountSummary struct {
	AccountID             int64
	ClinicID              int64
	Clinic                string
	Timezone              string
	Email                 string
	Verified, MFA, Linked bool
	MembershipActive      bool
	Roles                 Roles
	Platform              PlatformRoles
}

func (s Store) Account(ctx context.Context, token []byte) (v AccountSummary, err error) {
	err = s.db.QueryRowContext(
		ctx,
		`SELECT a.id,
		        COALESCE(c.id, 0),
		        COALESCE(c.name, ''),
		        COALESCE(c.timezone, ''),
		        a.email,
		        a.email_verified,
		        a.factor IS NOT NULL,
		        a.google_sub IS NOT NULL,
		        (m.id IS NOT NULL AND c.id IS NOT NULL),
		        COALESCE(m.role_owner, false),
		        COALESCE(m.role_operator, false),
		        COALESCE(m.role_finance, false),
		        COALESCE(m.role_clinical, false),
		        COALESCE(pr.platform_admin, false),
		        COALESCE(pr.platform_finance_read, false)
		 FROM accounts a
		 JOIN sessions s ON a.id = s.account
		 LEFT JOIN memberships m ON m.account_id = a.id AND m.clinic_id = s.clinic_id AND m.active
		 LEFT JOIN clinics c ON c.id = m.clinic_id AND c.active
		 LEFT JOIN platform_roles pr ON pr.account_id = a.id AND pr.active
		 WHERE s.token = $1 AND NOT s.pending AND s.expires > now()`,
		token,
	).Scan(
		&v.AccountID,
		&v.ClinicID,
		&v.Clinic,
		&v.Timezone,
		&v.Email,
		&v.Verified,
		&v.MFA,
		&v.Linked,
		&v.MembershipActive,
		&v.Roles.Owner,
		&v.Roles.Operator,
		&v.Roles.Finance,
		&v.Roles.Clinical,
		&v.Platform.Admin,
		&v.Platform.FinanceRead,
	)
	return
}
func (s Store) Revoke(ctx context.Context, token []byte) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token=$1", token)
	return err
}
func (s Store) Credentials(ctx context.Context, email string) (id, rev int64, salt, hash []byte, err error) {
	salt, hash = make([]byte, 16), make([]byte, 32)
	err = s.db.QueryRowContext(ctx, "SELECT id,salt,hash,revision FROM accounts WHERE email=$1", email).Scan(&id, &salt, &hash, &rev)
	return
}
func (s Store) ResetAttempts(ctx context.Context, key []byte) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM attempts WHERE key=$1 OR until_at<=now()", key)
	return err
}
func (t *Tx) IssueSession(token []byte, id, rev int64) (pending bool, err error) {
	err = t.tx.QueryRowContext(t.ctx, `INSERT INTO sessions(token,account,expires,pending,clinic_id)
SELECT $1,
       a.id,
       now()+CASE WHEN a.factor IS NULL THEN interval '8 hours' ELSE interval '5 minutes' END,
       a.factor IS NOT NULL,
       (SELECT m.clinic_id
        FROM memberships m
        JOIN clinics c ON c.id = m.clinic_id
        WHERE m.account_id = a.id AND m.active AND c.active
        ORDER BY m.clinic_id ASC
        LIMIT 1)
FROM accounts a
WHERE a.id=$2 AND a.revision=$3
FOR SHARE
RETURNING pending`, token, id, rev).Scan(&pending)
	return
}
func (t *Tx) RevokePrevious(token []byte) error {
	_, err := t.tx.ExecContext(t.ctx, "DELETE FROM sessions WHERE token=$1 OR expires<=now()", token)
	return err
}
func (s Store) IncrementAttempts(ctx context.Context, key []byte) (n int, err error) {
	err = s.db.QueryRowContext(ctx, `INSERT INTO attempts VALUES($1,1,now()+interval '10 minutes') ON CONFLICT(key) DO UPDATE SET n=CASE WHEN attempts.until_at<=now() THEN 1 ELSE attempts.n+1 END,until_at=CASE WHEN attempts.until_at<=now() THEN excluded.until_at ELSE attempts.until_at END RETURNING n`, key).Scan(&n)
	return
}
