// Package clients owns clinic client records, validation, duplicate detection, and keyset listing.
package clients

import (
	"net/mail"
	"strings"
	"time"

	"estetica/internal/platform/fault"
)

type Summary struct {
	ID               int64
	Name             string
	PhoneE164        string
	Email            string
	PreferredChannel string
	Active           bool
	CreatedAt        time.Time
}

type Detail struct {
	ID                    int64
	ClinicID              int64
	Name                  string
	PhoneE164             string
	Email                 string
	PreferredChannel      string
	MarketingConsent      bool
	MarketingOptOut       bool
	OwnerProfessionalID   int64
	OwnerProfessionalName string
	ReturnDueOn           string
	Notes                 string
	Active                bool
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

type Input struct {
	Name                string
	Phone               string
	Email               string
	PreferredChannel    string
	MarketingConsent    bool
	MarketingOptOut     bool
	OwnerProfessionalID int64
	ReturnDueOn         string
	Notes               string
}

type Filter struct {
	Status         string // "active", "archived", "all"
	Sort           string // "recent", "name"
	Limit          int
	Dir            string // "", "after", "before"
	Cursor         string
	Query          string
	ProfessionalID int64
}

type Page struct {
	Items      []Summary
	Limit      int
	Sort       string
	HasPrev    bool
	HasNext    bool
	PrevCursor string
	NextCursor string
}

// NormalizePhone extracts international digits (8 to 15). Empty string is allowed for optional fields.
func NormalizePhone(raw string) (string, error) {
	const op = "clients.normalize_phone"
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' || r == '-' || r == ' ' || r == '(' || r == ')' || r == '.':
			continue
		default:
			return "", fault.New(fault.CodeInvalidPhone, op, 400, nil)
		}
	}
	digits := b.String()
	if len(digits) < 8 || len(digits) > 15 {
		return "", fault.New(fault.CodeInvalidPhone, op, 400, nil)
	}
	return digits, nil
}

func validateInput(in Input) (Input, error) {
	const op = "clients.validate"
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 160 {
		return Input{}, fault.New(fault.CodeNameRequired, op, 400, nil)
	}
	phone, err := NormalizePhone(in.Phone)
	if err != nil {
		return Input{}, err
	}
	in.Phone = phone

	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if in.Email != "" {
		addr, err := mail.ParseAddress(in.Email)
		if err != nil || addr.Address != in.Email {
			return Input{}, fault.New(fault.CodeInvalidEmail, op, 400, err)
		}
	}
	in.PreferredChannel = strings.TrimSpace(in.PreferredChannel)
	if in.PreferredChannel == "" {
		in.PreferredChannel = "whatsapp"
	}
	if in.PreferredChannel != "whatsapp" && in.PreferredChannel != "email" && in.PreferredChannel != "none" {
		return Input{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	in.ReturnDueOn = strings.TrimSpace(in.ReturnDueOn)
	if in.ReturnDueOn != "" {
		if _, err := time.Parse("2006-01-02", in.ReturnDueOn); err != nil {
			return Input{}, fault.New(fault.CodeInvalidForm, op, 400, err)
		}
	}
	if len(in.Notes) > 2000 {
		return Input{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	return in, nil
}
