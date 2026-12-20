package identity

import (
	"context"
)

func (t *Tx) ConsumeRecovery(id int64, code []byte) (ok bool, err error) {
	err = t.tx.QueryRowContext(t.ctx, "DELETE FROM recovery WHERE account=$1 AND value=$2 RETURNING true", id, code).Scan(&ok)
	return
}
func (t *Tx) ConsumeStep(id, step int64) (ok bool, err error) {
	err = t.tx.QueryRowContext(t.ctx, "UPDATE accounts SET last_step=$2 WHERE id=$1 AND last_step<$2 RETURNING true", id, step).Scan(&ok)
	return
}
func (s Store) SessionAccount(ctx context.Context, key []byte, pending bool) (id int64, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT account FROM sessions WHERE token=$1 AND expires>now() AND pending=$2", key, pending).Scan(&id)
	return
}
func (t *Tx) LockSession(key []byte, id int64, pending bool) (salt, hash []byte, email string, secret, setup []byte, err error) {
	err = t.tx.QueryRowContext(t.ctx, `SELECT salt,hash,email,factor,CASE WHEN setup_until>now() THEN setup END FROM accounts JOIN sessions ON account=id WHERE token=$1 AND account=$2 AND expires>now() AND pending=$3 FOR UPDATE`, key, id, pending).Scan(&salt, &hash, &email, &secret, &setup)
	return
}
func (t *Tx) ResetAttempts(key []byte) error {
	_, err := t.tx.ExecContext(t.ctx, "DELETE FROM attempts WHERE key=$1", key)
	return err
}
func (t *Tx) CompleteMFA(replacement, previous []byte) error {
	_, err := t.tx.ExecContext(t.ctx, "UPDATE sessions SET pending=false,token=$1,expires=now()+interval '8 hours' WHERE token=$2", replacement, previous)
	return err
}
func (t *Tx) StoreSetup(sealed, key []byte) error {
	_, err := t.tx.ExecContext(t.ctx, "UPDATE sessions SET setup=$1,setup_until=now()+interval '5 minutes' WHERE token=$2", sealed, key)
	return err
}
func (t *Tx) EnableMFA(setup []byte, id int64) error {
	_, err := t.tx.ExecContext(t.ctx, "UPDATE accounts SET factor=$1 WHERE id=$2", setup, id)
	return err
}
func (t *Tx) AddRecovery(id int64, code []byte) error {
	_, err := t.tx.ExecContext(t.ctx, "INSERT INTO recovery VALUES($1,$2)", id, code)
	return err
}
func (t *Tx) DisableMFA(id int64) error {
	_, err := t.tx.ExecContext(t.ctx, "UPDATE accounts SET factor=NULL,last_step=-1 WHERE id=$1", id)
	return err
}
func (t *Tx) ClearRecovery(id int64) error {
	_, err := t.tx.ExecContext(t.ctx, "DELETE FROM recovery WHERE account=$1", id)
	return err
}
func (t *Tx) ChangePassword(salt, hash []byte, id int64) error {
	_, err := t.tx.ExecContext(t.ctx, "UPDATE accounts SET salt=$1,hash=$2 WHERE id=$3", salt, hash, id)
	return err
}
func (t *Tx) UnlinkGoogle(id int64) error {
	_, err := t.tx.ExecContext(t.ctx, "UPDATE accounts SET google_sub=NULL WHERE id=$1", id)
	return err
}
func (t *Tx) IncrementRevision(id int64) error {
	_, err := t.tx.ExecContext(t.ctx, "UPDATE accounts SET revision=revision+1 WHERE id=$1", id)
	return err
}
func (t *Tx) RevokeAccountSessions(id int64) error {
	_, err := t.tx.ExecContext(t.ctx, "DELETE FROM sessions WHERE account=$1", id)
	return err
}
