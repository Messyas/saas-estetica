// Package billing owns sales, installments, payments, adjustments, packages, and BRL accounting.
package billing

import (
	"math/big"
	"strconv"
	"strings"
	"time"

	"estetica/internal/platform/fault"
)

const (
	StatusDraft     = "draft"
	StatusConfirmed = "confirmed"
)

type SaleItemInput struct {
	CatalogItemID int64
	Quantity      int
}

type CreateSaleInput struct {
	ClientID           int64
	ProfessionalID     int64
	AppointmentID      int64
	SourceCampaignID   int64
	Items              []SaleItemInput
	DiscountCents      int64
	DiscountPercentBps int // 0..10000 (100% = 10000); mutually exclusive with DiscountCents
	Installments       int
	FirstDueOn         string // YYYY-MM-DD
	SettleImmediately  bool   // true = "Pago agora" (requires Installments == 1 and valid PaymentMethod)
	PaymentMethod      string
	ConfirmedAt        time.Time
	Notes              string
	IdempotencyKey     string
}

type SaleSummary struct {
	ID               int64
	ClientID         int64
	ClientName       string
	ProfessionalName string
	Status           string
	PaymentStatus    string // "paid", "partial", "overdue", "open"
	PaymentMethod    string
	GrossCents       int64
	DiscountCents    int64
	NetCents         int64
	ConfirmedAt      time.Time
}

type SaleItem struct {
	ID             int64
	CatalogItemID  int64
	ItemKind       string
	ItemName       string
	Quantity       int
	UnitPriceCents int64
	SessionCount   int
	LineTotalCents int64
}

type Installment struct {
	ID             int64
	SequenceNo     int
	DueOn          string
	AmountCents    int64
	PaidCents      int64
	CancelledCents int64
}

func (i Installment) OpenCents() int64 {
	return i.AmountCents - i.PaidCents - i.CancelledCents
}

type Payment struct {
	ID            int64
	InstallmentID int64
	AmountCents   int64
	Method        string
	ReceivedAt    time.Time
}

type Adjustment struct {
	ID          int64
	Kind        string // "return" or "refund"
	AmountCents int64
	EffectiveAt time.Time
	Reason      string
}

type Entitlement struct {
	ID                int64
	SaleID            int64
	ClientID          int64
	PackageName       string
	TotalSessions     int
	RemainingSessions int
}

type SaleDetail struct {
	ID               int64
	ClinicID         int64
	ClientID         int64
	ClientName       string
	ProfessionalID   int64
	ProfessionalName string
	AppointmentID    int64
	Status           string
	GrossCents       int64
	DiscountCents    int64
	NetCents         int64
	ConfirmedAt      time.Time
	Notes            string
	Items            []SaleItem
	Installments     []Installment
	Payments         []Payment
	Adjustments      []Adjustment
	Entitlements     []Entitlement
}

type Filter struct {
	Month          string // YYYY-MM optional
	ProfessionalID int64
	Limit          int
	Dir            string
	Cursor         string
}

type Page struct {
	Items      []SaleSummary
	Limit      int
	HasPrev    bool
	HasNext    bool
	PrevCursor string
	NextCursor string
}

type Indicators struct {
	Month              string
	BilledCents        int64
	ReceivedCents      int64
	ReceivableCents    int64
	OverdueCents       int64
	ValidSalesCount    int
	DistinctBuyers     int
	AverageTicketCents int64
	HasAverageTicket   bool
}

// SplitInstallments splits netCents across count installments using exact integer division.
// Any rounding remainder is added to the final installment so the sum equals netCents exactly.
func SplitInstallments(netCents int64, count int) ([]int64, error) {
	const op = "billing.split_installments"
	if count < 1 || count > 24 {
		return nil, fault.New(fault.CodeInvalidInstallments, op, 400, nil)
	}
	if netCents < 0 {
		return nil, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	if netCents == 0 {
		return nil, nil
	}
	if netCents < int64(count) {
		return nil, fault.New(fault.CodeInvalidInstallments, op, 400, nil)
	}
	base := netCents / int64(count)
	rem := netCents - base*int64(count)
	out := make([]int64, count)
	for i := range out {
		out[i] = base
	}
	out[count-1] += rem
	return out, nil
}

func validMethod(method string) bool {
	switch method {
	case "pix", "cash", "card", "credit_card", "debit_card", "transfer", "other":
		return true
	default:
		return false
	}
}

// ParsePercentBps parses a percentage string (0 to 100, up to 2 decimal places) into integer basis points.
func ParsePercentBps(raw string) (int, error) {
	const op = "billing.parse_percent"
	s := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	s = strings.ReplaceAll(s, ",", ".")
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	wholeStr := parts[0]
	if wholeStr == "" {
		wholeStr = "0"
	}
	whole, err := strconv.Atoi(wholeStr)
	if err != nil || whole < 0 || whole > 100 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	frac := 0
	if len(parts) == 2 && parts[1] != "" {
		if len(parts[1]) > 2 {
			return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
		}
		fStr := parts[1]
		if len(fStr) == 1 {
			fStr += "0"
		}
		frac, err = strconv.Atoi(fStr)
		if err != nil || frac < 0 || frac > 99 {
			return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
		}
	}
	bps := whole*100 + frac
	if bps < 0 || bps > 10000 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	return bps, nil
}

// DiscountFromBps computes round-half-up discount cents from grossCents and basis points without floats.
func DiscountFromBps(grossCents int64, bps int) (int64, error) {
	const op = "billing.discount_from_bps"
	if grossCents < 0 || bps < 0 || bps > 10000 {
		return 0, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	if grossCents == 0 || bps == 0 {
		return 0, nil
	}
	num := new(big.Int).Mul(big.NewInt(grossCents), big.NewInt(int64(bps)))
	num.Add(num, big.NewInt(5000))
	num.Quo(num, big.NewInt(10000))
	if !num.IsInt64() {
		return 0, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	d := num.Int64()
	if d > grossCents {
		d = grossCents
	}
	return d, nil
}
