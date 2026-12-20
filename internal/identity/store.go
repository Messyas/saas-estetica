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
	Clinic, Email         string
	Verified, MFA, Linked bool
}

func (s Store) Account(ctx context.Context, token []byte) (v AccountSummary, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT clinic,email,email_verified,factor IS NOT NULL,google_sub IS NOT NULL FROM accounts JOIN sessions ON accounts.id=sessions.account WHERE token=$1 AND NOT pending AND expires>now()`, token).Scan(&v.Clinic, &v.Email, &v.Verified, &v.MFA, &v.Linked)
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
	err = t.tx.QueryRowContext(t.ctx, `INSERT INTO sessions(token,account,expires,pending)
SELECT $1,id,now()+CASE WHEN factor IS NULL THEN interval '8 hours' ELSE interval '5 minutes' END,factor IS NOT NULL FROM accounts WHERE id=$2 AND revision=$3 FOR SHARE RETURNING pending`, token, id, rev).Scan(&pending)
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
