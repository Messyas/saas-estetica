package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"errors"
	"golang.org/x/crypto/argon2"
	"net/http"
	"net/mail"
	"strings"
)

func Migrate(db *sql.DB) error {
	_, e := db.Exec(`CREATE TABLE IF NOT EXISTS accounts(id bigserial PRIMARY KEY,clinic text NOT NULL,email text UNIQUE NOT NULL,salt bytea NOT NULL,hash bytea NOT NULL);
CREATE TABLE IF NOT EXISTS sessions(token bytea PRIMARY KEY,account bigint REFERENCES accounts ON DELETE CASCADE,expires timestamptz NOT NULL);
CREATE TABLE IF NOT EXISTS attempts(key bytea PRIMARY KEY,n int NOT NULL,until_at timestamptz NOT NULL);`)
	return e
}
func derive(pass string, salt []byte) []byte {
	return argon2.IDKey([]byte(pass), salt, 2, 19456, 1, 32)
}
func normalize(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
func Create(db *sql.DB, clinic, email, p string) error {
	email = normalize(email)
	a, e := mail.ParseAddress(email)
	if e != nil || a.Address != email || len([]rune(p)) < 15 || len(p) > 256 || strings.TrimSpace(clinic) == "" {
		return errors.New("verifique clínica, e-mail e senha")
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	_, e = db.Exec("INSERT INTO accounts(clinic,email,salt,hash) VALUES($1,$2,$3,$4)", clinic, email, salt, derive(p, salt))
	return e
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
		http.Error(w, "Dados inválidos", 400)
		return
	}
	email, p := normalize(r.PostForm.Get("email")), r.PostForm.Get("password")
	ctx := r.Context()
	var n int
	err := a.db.QueryRowContext(ctx, `INSERT INTO attempts VALUES($1,1,now()+interval '10 minutes') ON CONFLICT(key) DO UPDATE SET n=CASE WHEN attempts.until_at<=now() THEN 1 ELSE attempts.n+1 END,until_at=CASE WHEN attempts.until_at<=now() THEN excluded.until_at ELSE attempts.until_at END RETURNING n`, digest(email)).Scan(&n)
	if err != nil {
		fail(w)
		return
	}
	if n > 5 {
		rejected.Add(1)
		render(w, 429, view{Error: "Muitas tentativas. Aguarde dez minutos."})
		return
	}
	select {
	case a.slots <- true:
		defer func() { <-a.slots }()
	default:
		fail(w)
		return
	}
	var id int64
	salt, hash := make([]byte, 16), make([]byte, 32)
	err = a.db.QueryRowContext(ctx, "SELECT id,salt,hash FROM accounts WHERE email=$1", email).Scan(&id, &salt, &hash)
	if err != nil && err != sql.ErrNoRows {
		fail(w)
		return
	}
	if subtle.ConstantTimeCompare(derive(p, salt), hash) != 1 || err != nil {
		rejected.Add(1)
		render(w, 401, view{Error: "E-mail ou senha inválidos."})
		return
	}
	v := rand.Text()
	_, err = a.db.ExecContext(ctx, "INSERT INTO sessions VALUES($1,$2,now()+interval '8 hours')", digest(v), id)
	if err != nil {
		fail(w)
		return
	}
	a.db.ExecContext(ctx, "DELETE FROM attempts WHERE key=$1 OR until_at<=now()", digest(email))
	a.db.ExecContext(ctx, "DELETE FROM sessions WHERE expires<=now() OR token=$1", token(r))
	a.cookie(w, v, 28800)
	http.Redirect(w, r, "/", 303)
}
