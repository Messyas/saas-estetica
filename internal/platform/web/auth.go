package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"net/mail"
	"strings"

	"estetica/internal/platform/fault"

	"github.com/lib/pq"
	"golang.org/x/crypto/argon2"
)

func Migrate(db *sql.DB) error {
	_, e := db.Exec(`CREATE TABLE IF NOT EXISTS accounts(id bigserial PRIMARY KEY,clinic text NOT NULL,email text UNIQUE NOT NULL,salt bytea NOT NULL,hash bytea NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(token bytea PRIMARY KEY,account bigint REFERENCES accounts ON DELETE CASCADE,expires timestamptz NOT NULL);
CREATE TABLE IF NOT EXISTS attempts(key bytea PRIMARY KEY,n int NOT NULL,until_at timestamptz NOT NULL);
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS email_verified boolean NOT NULL DEFAULT false;
CREATE TABLE IF NOT EXISTS mail_codes(account bigint REFERENCES accounts ON DELETE CASCADE,purpose text,value bytea UNIQUE NOT NULL,expires timestamptz NOT NULL,revision bigint NOT NULL,PRIMARY KEY(account,purpose));
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS factor bytea, ADD COLUMN IF NOT EXISTS last_step bigint DEFAULT -1, ADD COLUMN IF NOT EXISTS google_sub text UNIQUE, ADD COLUMN IF NOT EXISTS revision bigint NOT NULL DEFAULT 0;
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS pending boolean NOT NULL DEFAULT false, ADD COLUMN IF NOT EXISTS setup bytea, ADD COLUMN IF NOT EXISTS setup_until timestamptz;
CREATE TABLE IF NOT EXISTS recovery(account bigint REFERENCES accounts ON DELETE CASCADE, value bytea PRIMARY KEY);
CREATE TABLE IF NOT EXISTS oauth_flow(state bytea PRIMARY KEY, binding bytea NOT NULL, verifier text NOT NULL, nonce text NOT NULL, link bytea, expires timestamptz NOT NULL);`)
	if e != nil {
		return fault.New(fault.CodeSchemaMigrationFailed, "database.migrate", 503, e)
	}
	return nil
}
func derive(pass string, salt []byte) []byte {
	return argon2.IDKey([]byte(pass), salt, 2, 19456, 1, 32)
}
func normalize(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
func Create(db *sql.DB, clinic, email, p string) error {
	email = normalize(email)
	a, e := mail.ParseAddress(email)
	if e != nil || a.Address != email {
		return fault.New(fault.CodeInvalidEmail, "account.create", 400, e)
	}
	if strings.TrimSpace(clinic) == "" {
		return fault.New(fault.CodeClinicRequired, "account.create", 400, nil)
	}
	if !validPassword(p, email) {
		return fault.New(fault.CodePasswordPolicyViolation, "account.create", 400, nil)
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	_, e = db.Exec("INSERT INTO accounts(clinic,email,salt,hash) VALUES($1,$2,$3,$4)", clinic, email, salt, derive(p, salt))
	if e != nil {
		var pg *pq.Error
		if errors.As(e, &pg) && pg.Code == "23505" {
			return fault.New(fault.CodeAccountAlreadyExists, "account.create", 409, e)
		}
		return fault.New(fault.CodeAccountCreateFailed, "account.create", 503, e)
	}
	return nil
}
func digest(s string) []byte { d := sha256.Sum256([]byte(s)); return d[:] }
func token(r *http.Request) []byte {
	c, e := r.Cookie("studio")
	if e != nil {
		return nil
	}
	return digest(c.Value)
}
func (a *app) cookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "studio", Value: value, MaxAge: age, Path: "/", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteLaxMode})
}
func (a *app) login(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.ParseForm() != nil {
		reject(w, fault.CodeInvalidForm, "auth.login", 400)
		return
	}
	email, p := normalize(r.PostForm.Get("email")), r.PostForm.Get("password")
	ctx := r.Context()
	if !a.allow(w, r, "login:"+email) {
		return
	}
	select {
	case a.slots <- true:
		defer func() { <-a.slots }()
	default:
		unavailable(w, fault.CodeAuthCapacityExceeded, "auth.login", nil)
		return
	}
	var id, rev int64
	salt, hash := make([]byte, 16), make([]byte, 32)
	err := a.db.QueryRowContext(ctx, "SELECT id,salt,hash,revision FROM accounts WHERE email=$1", email).Scan(&id, &salt, &hash, &rev)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		unavailable(w, fault.CodeDatabaseQueryFailed, "auth.lookup_account", err)
		return
	}
	if subtle.ConstantTimeCompare(derive(p, salt), hash) != 1 || err != nil {
		rejected.Add(1)
		renderError(w, fault.New(fault.CodeInvalidCredentials, "auth.login", 401, nil), view{Google: googleConfig() != nil, Mail: mailbox() != ""})
		return
	}
	if _, err := a.db.ExecContext(ctx, "DELETE FROM attempts WHERE key=$1 OR until_at<=now()", digest("login:"+email)); err != nil {
		unavailable(w, fault.CodeRateLimitResetFailed, "auth.login", err)
		return
	}
	a.issue(w, r, id, rev)
}
func (a *app) issue(w http.ResponseWriter, r *http.Request, id, rev int64) {
	v := rand.Text()
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		unavailable(w, fault.CodeTransactionBeginFailed, "auth.issue_session", err)
		return
	}
	defer rollback(w, tx, "auth.issue_session")
	var pending bool
	err = tx.QueryRowContext(r.Context(), `INSERT INTO sessions(token,account,expires,pending)
SELECT $1,id,now()+CASE WHEN factor IS NULL THEN interval '8 hours' ELSE interval '5 minutes' END,factor IS NOT NULL FROM accounts WHERE id=$2 AND revision=$3 FOR SHARE RETURNING pending`, digest(v), id, rev).Scan(&pending)
	if err != nil {
		queryFailure(w, err, fault.CodeInvalidSession, "auth.issue_session", 401)
		return
	}
	if _, err = tx.ExecContext(r.Context(), "DELETE FROM sessions WHERE token=$1 OR expires<=now()", token(r)); err != nil {
		unavailable(w, fault.CodeSessionRevokeFailed, "auth.rotate_session", err)
		return
	}
	if err = tx.Commit(); err != nil {
		unavailable(w, fault.CodeTransactionCommitFailed, "auth.issue_session", err)
		return
	}
	if pending {
		a.cookie(w, v, 300)
		http.Redirect(w, r, "/second-factor", 303)
		return
	}
	a.cookie(w, v, 28800)
	http.Redirect(w, r, "/", 303)
}
func (a *app) allow(w http.ResponseWriter, r *http.Request, key string) bool {
	ctx := r.Context()
	var n int
	err := a.db.QueryRowContext(ctx, `INSERT INTO attempts VALUES($1,1,now()+interval '10 minutes') ON CONFLICT(key) DO UPDATE SET n=CASE WHEN attempts.until_at<=now() THEN 1 ELSE attempts.n+1 END,until_at=CASE WHEN attempts.until_at<=now() THEN excluded.until_at ELSE attempts.until_at END RETURNING n`, digest(key)).Scan(&n)
	if err != nil {
		unavailable(w, fault.CodeRateLimitUpdateFailed, "auth.rate_limit", err)
		return false
	}
	if n > 5 {
		reject(w, fault.CodeRateLimitExceeded, "auth.rate_limit", 429)
		return false
	}
	return true
}
