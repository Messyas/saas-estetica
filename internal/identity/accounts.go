package identity

import (
	"context"
	"crypto/rand"
	"errors"
	"estetica/internal/platform/fault"
	"github.com/lib/pq"
	"net/mail"
	"strings"
)

func (s Store) Create(ctx context.Context, clinic, email, p string) error {
	email = Normalize(email)
	a, e := mail.ParseAddress(email)
	if e != nil || a.Address != email {
		return fault.New(fault.CodeInvalidEmail, "account.create", 400, e)
	}
	if strings.TrimSpace(clinic) == "" {
		return fault.New(fault.CodeClinicRequired, "account.create", 400, nil)
	}
	if !ValidPassword(p, email) {
		return fault.New(fault.CodePasswordPolicyViolation, "account.create", 400, nil)
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	_, e = s.db.ExecContext(ctx, "INSERT INTO accounts(clinic,email,salt,hash) VALUES($1,$2,$3,$4)", clinic, email, salt, Derive(p, salt))
	if e != nil {
		var pg *pq.Error
		if errors.As(e, &pg) && pg.Code == "23505" {
			return fault.New(fault.CodeAccountAlreadyExists, "account.create", 409, e)
		}
		return fault.New(fault.CodeAccountCreateFailed, "account.create", 503, e)
	}
	return nil
}
