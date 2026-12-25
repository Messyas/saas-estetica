// Package fake provides a deterministic in-memory payments.Gateway for local development and tests.
package fake

import (
	"context"
	"strings"
	"sync"

	"estetica/internal/payments"
)

type order struct {
	amountCents   int64
	paid          bool
	captureMethod string
}

// Gateway simulates hosted checkout links and payment verification locally without external network calls.
type Gateway struct {
	mu     sync.Mutex
	appURL string
	orders map[string]order
}

// NewGateway creates a thread-safe fake payment gateway.
func NewGateway(appURL string) *Gateway {
	return &Gateway{
		appURL: strings.TrimRight(strings.TrimSpace(appURL), "/"),
		orders: make(map[string]order),
	}
}

// CreateLink records the order and returns a local simulator URL.
func (g *Gateway) CreateLink(_ context.Context, in payments.CreateLinkInput) (payments.CreateLinkOutput, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.orders[in.OrderNSU] = order{amountCents: in.AmountCents}
	return payments.CreateLinkOutput{
		CheckoutURL: g.appURL + "/dev/fake-checkout/" + in.OrderNSU,
		Slug:        "fake-" + in.OrderNSU,
	}, nil
}

// MarkPaid transitions a simulated order to paid using pix or credit_card.
func (g *Gateway) MarkPaid(orderNSU, captureMethod string, amountCents int64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	method := strings.TrimSpace(captureMethod)
	if method != payments.MethodCreditCard {
		method = payments.MethodPix
	}
	o := g.orders[orderNSU]
	if amountCents > 0 {
		o.amountCents = amountCents
	}
	o.paid = true
	o.captureMethod = method
	g.orders[orderNSU] = o
}

// CheckPayment returns the simulated settlement status for orderNSU.
func (g *Gateway) CheckPayment(_ context.Context, in payments.CheckPaymentInput) (payments.CheckPaymentOutput, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	o, ok := g.orders[in.OrderNSU]
	if !ok || !o.paid {
		return payments.CheckPaymentOutput{Paid: false}, nil
	}
	return payments.CheckPaymentOutput{
		Paid:          true,
		AmountCents:   o.amountCents,
		CaptureMethod: o.captureMethod,
	}, nil
}

