// Package billing owns sales, installments, payments, adjustments, packages, and BRL accounting.
package billing

import (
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
	ClientID         int64
	ProfessionalID   int64
	AppointmentID    int64
	SourceCampaignID int64
	Items            []SaleItemInput
	DiscountCents    int64
	Installments     int
	FirstDueOn       string // YYYY-MM-DD
	ConfirmedAt      time.Time
	Notes            string
	IdempotencyKey   string
}

type SaleSummary struct {
	ID               int64
	ClientID         int64
	ClientName       string
	ProfessionalName string
	Status           string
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
	case "pix", "cash", "card", "transfer", "other":
		return true
	default:
		return false
	}
}
