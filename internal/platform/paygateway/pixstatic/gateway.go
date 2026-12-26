// Package pixstatic implements payments.Gateway for EMV static Pix QR codes without an external PSP.
package pixstatic

import (
	"context"

	"estetica/internal/payments"
)

// Gateway generates static EMV BRCode payloads locally. Confirmation remains manual.
type Gateway struct{}

// NewGateway returns a static Pix BRCode generator.
func NewGateway() Gateway { return Gateway{} }

// CreateLink builds a Banco Central EMV BRCode payload and returns the local return page URL.
func (Gateway) CreateLink(_ context.Context, in payments.CreateLinkInput) (payments.CreateLinkOutput, error) {
	emv, err := payments.BuildBRCode(in.Handle, in.MerchantName, in.MerchantCity, in.OrderNSU, in.AmountCents)
	if err != nil {
		return payments.CreateLinkOutput{}, err
	}
	return payments.CreateLinkOutput{
		CheckoutURL: in.RedirectURL,
		PixEMV:      emv,
	}, nil
}

// CheckPayment always reports unpaid because static Pix has no automated PSP status endpoint.
func (Gateway) CheckPayment(_ context.Context, _ payments.CheckPaymentInput) (payments.CheckPaymentOutput, error) {
	return payments.CheckPaymentOutput{Paid: false}, nil
}

