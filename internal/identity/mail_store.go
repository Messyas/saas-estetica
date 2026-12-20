package identity

import (
	"context"
)

func (t *Tx) LockReset(ticket []byte) (id int64, email string, rev int64, err error) {
	err = t.tx.QueryRowContext(t.ctx, `SELECT a.id,a.email,a.revision FROM accounts a JOIN mail_codes m ON a.id=m.account AND a.revision=m.revision WHERE m.purpose='reset' AND m.value=$1 AND m.expires>now() AND a.email_verified FOR UPDATE OF a`, ticket).Scan(&id, &email, &rev)
	return
}
func (s Store) ConfirmEmail(ctx context.Context, ticket, token []byte) (id int64, err error) {
	err = s.db.QueryRowContext(ctx, `WITH used AS (DELETE FROM mail_codes WHERE purpose='verify' AND value=$1 AND expires>now() AND account IN (SELECT account FROM sessions WHERE token=$2 AND NOT pending AND expires>now()) RETURNING account,revision)
UPDATE accounts a SET email_verified=true FROM used WHERE a.id=used.account AND a.revision=used.revision RETURNING a.id`, ticket, token).Scan(&id)
	return
}
func (s Store) SessionEmail(ctx context.Context, token []byte) (email string, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT email FROM accounts JOIN sessions ON id=account WHERE token=$1 AND expires>now() AND NOT pending", token).Scan(&email)
	return
}
func (s Store) CreateMailCode(ctx context.Context, purpose string, ticket []byte, email string) (id int64, err error) {
	err = s.db.QueryRowContext(ctx, `INSERT INTO mail_codes(account,purpose,value,expires,revision)
SELECT id,$1,$2,now()+interval '15 minutes',revision FROM accounts WHERE email=$3 AND (email_verified OR $1='verify')
ON CONFLICT(account,purpose) DO UPDATE SET value=excluded.value,expires=excluded.expires,revision=excluded.revision RETURNING account`, purpose, ticket, email).Scan(&id)
	return
}
func (t *Tx) ResetPassword(salt, hash []byte, id int64) error {
	_, err := t.tx.ExecContext(t.ctx, "UPDATE accounts SET salt=$1,hash=$2,revision=revision+1 WHERE id=$3", salt, hash, id)
	return err
}
func (t *Tx) ClearMailCodes(id int64) error {
	_, err := t.tx.ExecContext(t.ctx, "DELETE FROM mail_codes WHERE account=$1", id)
	return err
}
