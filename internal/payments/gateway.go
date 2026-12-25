package payments

import "context"

// CreateLinkInput defines the minimal contract required to create a hosted checkout link.
type CreateLinkInput struct {
	Handle         string
	APIKey         string
	OrderNSU       string
	Description    string
	AmountCents    int64
	AllowedMethods []string
	RedirectURL    string
	WebhookURL     string
}

// CreateLinkOutput contains the hosted checkout URL and optional provider slug.
type CreateLinkOutput struct {
	CheckoutURL string
	Slug        string
}

// CheckPaymentInput defines the fields used to verify a payment directly with the provider.
type CheckPaymentInput struct {
	Handle         string
	APIKey         string
	OrderNSU       string
	TransactionNSU string
	Slug           string
}

// CheckPaymentOutput reports the authoritative settlement status returned by the provider.
type CheckPaymentOutput struct {
	Paid          bool
	AmountCents   int64
	CaptureMethod string // "pix" or "credit_card"
}

// Gateway is implemented by provider adapters (e.g. InfinitePay, local fake).
type Gateway interface {
	CreateLink(ctx context.Context, in CreateLinkInput) (CreateLinkOutput, error)
	CheckPayment(ctx context.Context, in CheckPaymentInput) (CheckPaymentOutput, error)
}

