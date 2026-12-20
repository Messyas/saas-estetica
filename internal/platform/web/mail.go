package web

import (
	"crypto/rand"
	"database/sql"
	"net/http"
	"net/smtp"
	"os"
	"strings"
)

func mailbox() string {
	if os.Getenv("APP_ENV") != "local" {
		return ""
	}
	return os.Getenv("MAILPIT_ADDR")
}
func (a *app) mail(w http.ResponseWriter, r *http.Request) {
	addr := mailbox()
	if addr == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method == "GET" {
		render(w, 200, view{Recover: true})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.ParseForm() != nil {
		invalid(w)
		return
	}
	ctx := r.Context()
	get := r.PostForm.Get
	switch r.URL.Path {
	case "/recuperar/confirmar":
		p := get("new")
		if !validPassword(p, "") || p != get("confirm") {
			http.Error(w, "Confira a senha e a confirmação.", 400)
			return
		}
		tx, e := a.db.BeginTx(ctx, nil)
		if e != nil {
			fail(w)
			return
		}
		defer tx.Rollback()
		var id, rev int64
		var email string
		e = tx.QueryRow(`SELECT a.id,a.email,a.revision FROM accounts a JOIN mail_codes m ON a.id=m.account AND a.revision=m.revision WHERE m.purpose='reset' AND m.value=$1 AND m.expires>now() AND a.email_verified FOR UPDATE OF a`, digest(strings.TrimSpace(get("ticket")))).Scan(&id, &email, &rev)
		if e != nil || !validPassword(p, email) {
			invalid(w)
			return
		}
		select {
		case a.slots <- true:
			defer func() { <-a.slots }()
		default:
			fail(w)
			return
		}
		salt := make([]byte, 16)
		rand.Read(salt)
		_, e = tx.Exec("UPDATE accounts SET salt=$1,hash=$2,revision=revision+1 WHERE id=$3", salt, derive(p, salt), id)
		if e == nil {
			_, e = tx.Exec("DELETE FROM sessions WHERE account=$1", id)
		}
		if e == nil {
			_, e = tx.Exec("DELETE FROM mail_codes WHERE account=$1", id)
		}
		if e != nil || tx.Commit() != nil {
			fail(w)
			return
		}
		http.Redirect(w, r, "/login", 303)
		return
	case "/email/confirmar":
		var id int64
		e := a.db.QueryRowContext(ctx, `WITH used AS (DELETE FROM mail_codes WHERE purpose='verify' AND value=$1 AND expires>now() AND account IN (SELECT account FROM sessions WHERE token=$2 AND NOT pending AND expires>now()) RETURNING account,revision)
UPDATE accounts a SET email_verified=true FROM used WHERE a.id=used.account AND a.revision=used.revision RETURNING a.id`, digest(strings.TrimSpace(get("ticket"))), token(r)).Scan(&id)
		if e != nil {
			invalid(w)
			return
		}
		http.Redirect(w, r, "/conta", 303)
		return
	}
	purpose := "reset"
	email := normalize(get("email"))
	if r.URL.Path == "/email/enviar" {
		purpose = "verify"
		if a.db.QueryRowContext(ctx, "SELECT email FROM accounts JOIN sessions ON id=account WHERE token=$1 AND expires>now() AND NOT pending", token(r)).Scan(&email) != nil {
			invalid(w)
			return
		}
	}
	if !a.allow(w, r, "mail:"+email) {
		return
	}
	ticket := rand.Text()
	var id int64
	e := a.db.QueryRowContext(ctx, `INSERT INTO mail_codes(account,purpose,value,expires,revision)
SELECT id,$1,$2,now()+interval '15 minutes',revision FROM accounts WHERE email=$3 AND (email_verified OR $1='verify')
ON CONFLICT(account,purpose) DO UPDATE SET value=excluded.value,expires=excluded.expires,revision=excluded.revision RETURNING account`, purpose, digest(ticket), email).Scan(&id)
	if e != nil && e != sql.ErrNoRows {
		fail(w)
		return
	}
	if e == nil {
		subject := "Confirmar e-mail"
		if purpose == "reset" {
			subject = "Alterar senha"
		}
		msg := []byte("From: Estudio <local@studio.test>\r\nTo: " + email + "\r\nSubject: " + subject + "\r\n\r\nCodigo valido por 15 minutos: " + ticket + "\r\n")
		go func() { _ = smtp.SendMail(addr, nil, "local@studio.test", []string{email}, msg) }()
	}
	if purpose == "verify" {
		http.Redirect(w, r, "/conta", 303)
		return
	}
	render(w, 200, view{Recover: true, Error: "Se o e-mail estiver confirmado, consulte a caixa de testes. O código vale 15 minutos."})
}
