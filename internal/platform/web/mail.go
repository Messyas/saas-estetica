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

	"estetica/internal/identity"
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
		if !identity.ValidPassword(p, "") || p != get("confirm") {
			reject(w, fault.CodePasswordPolicyViolation, "mail.reset_password", 400)
			return
		}
		tx, e := a.store.Begin(ctx)
		if e != nil {
			unavailable(w, fault.CodeTransactionBeginFailed, "mail.reset_password", e)
			return
		}
		defer rollback(w, tx, "mail.reset_password")
		id, email, _, e := tx.LockReset(identity.Digest(strings.TrimSpace(get("ticket"))))
		if e != nil {
			queryFailure(w, e, fault.CodeMailCodeInvalid, "mail.validate_reset", 401)
			return
		}
		if !identity.ValidPassword(p, email) {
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
		e = tx.ResetPassword(salt, identity.Derive(p, salt), id)
		if e == nil {
			e = tx.RevokeAccountSessions(id)
		}
		if e == nil {
			e = tx.ClearMailCodes(id)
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
		_, e := a.store.ConfirmEmail(ctx, identity.Digest(strings.TrimSpace(get("ticket"))), token(r))
		if e != nil {
			queryFailure(w, e, fault.CodeMailCodeInvalid, "mail.confirm_email", 401)
			return
		}
		http.Redirect(w, r, "/account", 303)
		return
	}
	purpose := "reset"
	email := identity.Normalize(get("email"))
	if r.URL.Path == "/email/send" {
		purpose = "verify"
		var err error
		email, err = a.store.SessionEmail(ctx, token(r))
		if err != nil {
			queryFailure(w, err, fault.CodeInvalidSession, "mail.request_verification", 401)
			return
		}
	}
	if !a.allow(w, r, "mail:"+email) {
		return
	}
	ticket := rand.Text()
	_, e := a.store.CreateMailCode(ctx, purpose, identity.Digest(ticket), email)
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
