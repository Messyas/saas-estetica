package identity

import (
	"context"
	"database/sql"
)

func (s Store) CleanupOAuth(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM oauth_flow WHERE expires<=now()")
	return err
}
func (s Store) CreateOAuth(ctx context.Context, state, binding []byte, verifier, nonce string, link []byte) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO oauth_flow VALUES($1,$2,$3,$4,$5,now()+interval '5 minutes')", state, binding, verifier, nonce, link)
	return err
}
func (s Store) LinkGoogle(ctx context.Context, sub, email string, link []byte) (sql.Result, error) {
	return s.db.ExecContext(ctx, `UPDATE accounts SET google_sub=$1,email_verified=true WHERE email=$2 AND google_sub IS NULL AND id IN (SELECT account FROM sessions WHERE token=$3 AND NOT pending AND expires>now())`, sub, email, link)
}
func (s Store) ConsumeOAuth(ctx context.Context, state, binding []byte) (nonce, verifier string, link []byte, err error) {
	err = s.db.QueryRowContext(ctx, "DELETE FROM oauth_flow WHERE state=$1 AND binding=$2 AND expires>now() RETURNING nonce,verifier,link", state, binding).Scan(&nonce, &verifier, &link)
	return
}
func (s Store) GoogleAccount(ctx context.Context, sub, email string) (uid, rev int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT id,revision FROM accounts WHERE google_sub=$1 AND email=$2", sub, email).Scan(&uid, &rev)
	return
}
