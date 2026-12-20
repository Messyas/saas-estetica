package web

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"time"

	"estetica/internal/platform/fault"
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
		reject(w, fault.CodeMailNotConfigured, "mail.config", 404)
		return
	}
	if r.Method == "GET" {
		render(w, 200, view{Recover: true})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if r.ParseForm() != nil {
		reject(w, fault.CodeInvalidForm, "mail.parse_form", 401)
		return
	}
	ctx := r.Context()
	get := r.PostForm.Get
	switch r.URL.Path {
	case "/recover/confirm":
		p := get("new")
		if !validPassword(p, "") || p != get("confirm") {
			reject(w, fault.CodePasswordPolicyViolation, "mail.reset_password", 400)
			return
		}
		tx, e := a.db.BeginTx(ctx, nil)
		if e != nil {
			unavailable(w, fault.CodeTransactionBeginFailed, "mail.reset_password", e)
			return
		}
		defer rollback(w, tx, "mail.reset_password")
		var id, rev int64
		var email string
		e = tx.QueryRow(`SELECT a.id,a.email,a.revision FROM accounts a JOIN mail_codes m ON a.id=m.account AND a.revision=m.revision WHERE m.purpose='reset' AND m.value=$1 AND m.expires>now() AND a.email_verified FOR UPDATE OF a`, digest(strings.TrimSpace(get("ticket")))).Scan(&id, &email, &rev)
		if e != nil {
			queryFailure(w, e, fault.CodeMailCodeInvalid, "mail.validate_reset", 401)
			return
		}
		if !validPassword(p, email) {
			reject(w, fault.CodePasswordPolicyViolation, "mail.reset_password", 401)
			return
		}
		select {
		case a.slots <- true:
			defer func() { <-a.slots }()
		default:
			unavailable(w, fault.CodeAuthCapacityExceeded, "mail.reset_password", nil)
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
		if e != nil {
			unavailable(w, fault.CodePasswordResetFailed, "mail.reset_password", e)
			return
		}
		if e = tx.Commit(); e != nil {
			unavailable(w, fault.CodeTransactionCommitFailed, "mail.reset_password", e)
			return
		}
		http.Redirect(w, r, "/login", 303)
		return
	case "/email/confirm":
		var id int64
		e := a.db.QueryRowContext(ctx, `WITH used AS (DELETE FROM mail_codes WHERE purpose='verify' AND value=$1 AND expires>now() AND account IN (SELECT account FROM sessions WHERE token=$2 AND NOT pending AND expires>now()) RETURNING account,revision)
UPDATE accounts a SET email_verified=true FROM used WHERE a.id=used.account AND a.revision=used.revision RETURNING a.id`, digest(strings.TrimSpace(get("ticket"))), token(r)).Scan(&id)
		if e != nil {
			queryFailure(w, e, fault.CodeMailCodeInvalid, "mail.confirm_email", 401)
			return
		}
		http.Redirect(w, r, "/account", 303)
		return
	}
	purpose := "reset"
	email := normalize(get("email"))
	if r.URL.Path == "/email/send" {
		purpose = "verify"
		if err := a.db.QueryRowContext(ctx, "SELECT email FROM accounts JOIN sessions ON id=account WHERE token=$1 AND expires>now() AND NOT pending", token(r)).Scan(&email); err != nil {
			queryFailure(w, err, fault.CodeInvalidSession, "mail.request_verification", 401)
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
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		unavailable(w, fault.CodeMailCodeStoreFailed, "mail.create_code", e)
		return
	}
	if e == nil {
		subject := mailVerifySubject
		if purpose == "reset" {
			subject = mailResetSubject
		}
		msg := []byte("From: Estudio <local@studio.test>\r\nTo: " + email + "\r\nSubject: " + subject + "\r\n\r\n" + mailCodePrefix + ticket + "\r\n")
		requestID := w.Header().Get("X-Request-ID")
		// Keep the public recovery response independent of account existence or SMTP status.
		go func() {
			if err := sendLocalMail(addr, email, msg); err != nil {
				logger := a.logger
				if logger == nil {
					return
				}
				issue := fault.New(fault.CodeMailDeliveryFailed, "mail.deliver", 503, err)
				logger.LogAttrs(context.Background(), slog.LevelError, "mail_delivery_failed", append(issue.Attrs(), slog.String("request_id", requestID))...)
			}
		}()
	}
	if purpose == "verify" {
		http.Redirect(w, r, "/account", 303)
		return
	}
	render(w, 200, view{Recover: true, Error: mailRequestMessage})
}

// sendLocalMail is restricted to the configured local development mailbox.
func sendLocalMail(addr, email string, message []byte) error {
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err = conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer client.Close()
	if err = client.Mail("local@studio.test"); err != nil {
		return err
	}
	if err = client.Rcpt(email); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err = writer.Write(message); err != nil {
		return err
	}
	if err = writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}
