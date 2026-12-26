package payments

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	ProviderInfinitePay = "infinitepay"
	ProviderAsaas       = "asaas"
	ProviderPixStatic   = "pix_static"
	ProviderFake        = "fake"

	MethodPix        = "pix"
	MethodCreditCard = "credit_card"

	StatusPending   = "pending"
	StatusPaid      = "paid"
	StatusExpired   = "expired"
	StatusCancelled = "cancelled"
	StatusConflict  = "conflict"
	StatusFailed    = "failed"

	DefaultChargeTTL = 72 * time.Hour
)

var handlePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{2,64}$`)

// ProviderConfig holds the non-secret view of a clinic's payment provider settings.
type ProviderConfig struct {
	ID             int64
	ClinicID       int64
	Provider       string
	Active         bool
	AccountHandle  string
	SecretHint     string
	HasSecret      bool
	MerchantName   string
	MerchantCity   string
	Sandbox        bool
	AllowedMethods []string
	UpdatedAt      time.Time
}

// SupportsCard reports whether credit_card is enabled for the provider config.
func (c ProviderConfig) SupportsCard() bool {
	return slices.Contains(c.AllowedMethods, MethodCreditCard)
}

// Charge represents a hosted payment link for either an installment or an appointment deposit.
type Charge struct {
	ID                     int64
	ClinicID               int64
	SaleID                 int64
	InstallmentID          int64
	AppointmentID          int64
	Provider               string
	OrderNSU               string
	Description            string
	AmountCents            int64
	Status                 string
	CheckoutURL            string
	PixEMV                 string
	ProviderSlug           string
	ProviderTransactionNSU string
	CaptureMethod          string
	BillingPaymentID       int64
	ExpiresAt              time.Time
	PaidAt                 time.Time
	LastCheckedAt          time.Time
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// PublicChargeStatus exposes only non-PII status fields for post-checkout return pages.
type PublicChargeStatus struct {
	ID            int64
	ClinicName    string
	Provider      string
	Status        string
	AmountCents   int64
	CaptureMethod string
	PixEMV        string
	PaidAt        time.Time
}

// CreateInstallmentChargeInput requests a payment link for an open sale installment.
type CreateInstallmentChargeInput struct {
	InstallmentID  int64
	AmountCents    int64 // 0 defaults to full open balance
	Description    string
	IdempotencyKey string
}

// CreateAppointmentDepositInput requests a deposit payment link for an appointment.
type CreateAppointmentDepositInput struct {
	AppointmentID  int64
	AmountCents    int64
	Description    string
	IdempotencyKey string
}

// ValidProvider checks supported provider identifiers.
func ValidProvider(provider string) bool {
	switch provider {
	case ProviderInfinitePay, ProviderAsaas, ProviderPixStatic, ProviderFake:
		return true
	default:
		return false
	}
}

// NormalizeProviderHandle validates the account identifier according to provider rules.
func NormalizeProviderHandle(provider, raw string) (string, bool) {
	switch provider {
	case ProviderPixStatic:
		k := strings.TrimSpace(raw)
		if k == "" || len(k) > 77 {
			return "", false
		}
		for _, r := range k {
			if r < 0x20 || r > 0x7E {
				return "", false
			}
		}
		return k, true
	case ProviderAsaas:
		k := strings.TrimSpace(raw)
		if k == "" {
			return "asaas", true
		}
		return k, len(k) <= 64
	default:
		return NormalizeHandle(raw)
	}
}

// NormalizeHandle strips leading '$' and whitespace and validates the InfiniteTag format.
func NormalizeHandle(raw string) (string, bool) {
	h := strings.TrimSpace(raw)
	h = strings.TrimPrefix(h, "$")
	h = strings.TrimSpace(h)
	return h, handlePattern.MatchString(h)
}

// NormalizeAllowedMethods validates and deduplicates payment methods.
func NormalizeAllowedMethods(methods []string) ([]string, bool) {
	if len(methods) == 0 {
		return []string{MethodPix, MethodCreditCard}, true
	}
	hasPix := false
	hasCard := false
	for _, m := range methods {
		switch strings.TrimSpace(m) {
		case MethodPix:
			hasPix = true
		case MethodCreditCard:
			hasCard = true
		default:
			return nil, false
		}
	}
	if !hasPix && !hasCard {
		return nil, false
	}
	out := make([]string, 0, 2)
	if hasPix {
		out = append(out, MethodPix)
	}
	if hasCard {
		out = append(out, MethodCreditCard)
	}
	return out, true
}

func secretHint(secret string) string {
	s := strings.TrimSpace(secret)
	if len(s) < 4 {
		return ""
	}
	return s[len(s)-4:]
}

func hashToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

func hashInstallmentCharge(installmentID, amountCents int64, description string) string {
	h := sha256.New()
	fmt.Fprintf(h, "inst_charge|%d|%d|%s", installmentID, amountCents, strings.TrimSpace(description))
	return hex.EncodeToString(h.Sum(nil))
}

func hashDepositCharge(appointmentID, amountCents int64, description string) string {
	h := sha256.New()
	fmt.Fprintf(h, "appt_deposit|%d|%d|%s", appointmentID, amountCents, strings.TrimSpace(description))
	return hex.EncodeToString(h.Sum(nil))
}
