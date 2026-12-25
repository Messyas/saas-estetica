// Package infinitepay implements payments.Gateway for InfinitePay Checkout Integrado.
package infinitepay

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"estetica/internal/payments"
	"estetica/internal/platform/fault"
)

const DefaultBaseURL = "https://api.checkout.infinitepay.io"

const maxResponseBytes = 64 << 10

// Client calls InfinitePay's hosted checkout API over HTTPS.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// NewClient constructs an InfinitePay client with safe defaults.
func NewClient(baseURL string, httpClient *http.Client) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		HTTP:    httpClient,
	}
}

type linkItem struct {
	Description string `json:"description"`
	Amount      int64  `json:"amount"`
	Quantity    int    `json:"quantity"`
}

type linkOptions struct {
	PaymentMethodsEnabled []string `json:"payment_methods_enabled,omitempty"`
	SinglePayment         bool     `json:"single_payment"`
}

type createLinkRequest struct {
	Handle      string      `json:"handle"`
	OrderNSU    string      `json:"order_nsu"`
	Items       []linkItem  `json:"items"`
	RedirectURL string      `json:"redirect_url,omitempty"`
	WebhookURL  string      `json:"webhook_url,omitempty"`
	Options     linkOptions `json:"options"`
}

type createLinkResponse struct {
	URL  string `json:"url"`
	Slug string `json:"slug"`
}

type checkPaymentRequest struct {
	Handle         string `json:"handle"`
	OrderNSU       string `json:"order_nsu"`
	TransactionNSU string `json:"transaction_nsu,omitempty"`
	Slug           string `json:"slug,omitempty"`
}

type checkPaymentResponse struct {
	Paid          bool   `json:"paid"`
	Amount        int64  `json:"amount"`
	PaidAmount    int64  `json:"paid_amount"`
	CaptureMethod string `json:"capture_method"`
}

// CreateLink creates an InfinitePay hosted checkout URL supporting Pix and/or credit card.
func (c *Client) CreateLink(ctx context.Context, in payments.CreateLinkInput) (payments.CreateLinkOutput, error) {
	const op = "infinitepay.create_link"
	methods, ok := payments.NormalizeAllowedMethods(in.AllowedMethods)
	if !ok {
		return payments.CreateLinkOutput{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	payload := createLinkRequest{
		Handle:   in.Handle,
		OrderNSU: in.OrderNSU,
		Items: []linkItem{{
			Description: in.Description,
			Amount:      in.AmountCents,
			Quantity:    1,
		}},
		RedirectURL: in.RedirectURL,
		WebhookURL:  in.WebhookURL,
		Options: linkOptions{
			PaymentMethodsEnabled: methods,
			SinglePayment:         true,
		},
	}
	var resp createLinkResponse
	if err := c.postJSON(ctx, op, "/links", in.APIKey, payload, &resp); err != nil {
		return payments.CreateLinkOutput{}, err
	}
	if strings.TrimSpace(resp.URL) == "" {
		return payments.CreateLinkOutput{}, fault.New(fault.CodePaymentProviderUnavailable, op, 502, nil)
	}
	return payments.CreateLinkOutput{
		CheckoutURL: strings.TrimSpace(resp.URL),
		Slug:        strings.TrimSpace(resp.Slug),
	}, nil
}

// CheckPayment verifies payment settlement authoritatively with InfinitePay's /payment_check endpoint.
func (c *Client) CheckPayment(ctx context.Context, in payments.CheckPaymentInput) (payments.CheckPaymentOutput, error) {
	const op = "infinitepay.check_payment"
	payload := checkPaymentRequest{
		Handle:         in.Handle,
		OrderNSU:       in.OrderNSU,
		TransactionNSU: in.TransactionNSU,
		Slug:           in.Slug,
	}
	var resp checkPaymentResponse
	if err := c.postJSON(ctx, op, "/payment_check", in.APIKey, payload, &resp); err != nil {
		return payments.CheckPaymentOutput{}, err
	}
	amt := resp.PaidAmount
	if amt <= 0 {
		amt = resp.Amount
	}
	method := strings.ToLower(strings.TrimSpace(resp.CaptureMethod))
	if method != payments.MethodCreditCard {
		method = payments.MethodPix
	}
	return payments.CheckPaymentOutput{
		Paid:          resp.Paid,
		AmountCents:   amt,
		CaptureMethod: method,
	}, nil
}

func (c *Client) postJSON(ctx context.Context, op, path, apiKey string, reqBody, out any) error {
	raw, err := json.Marshal(reqBody)
	if err != nil {
		return fault.New(fault.CodeInvalidForm, op, 400, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(raw))
	if err != nil {
		return fault.New(fault.CodePaymentProviderUnavailable, op, 502, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if strings.TrimSpace(apiKey) != "" {
		req.Header.Set("X-Api-Key", strings.TrimSpace(apiKey))
	}

	res, err := c.HTTP.Do(req)
	if err != nil {
		return fault.New(fault.CodePaymentProviderUnavailable, op, 502, err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes))
	if err != nil {
		return fault.New(fault.CodePaymentProviderUnavailable, op, 502, err)
	}
	if res.StatusCode >= 400 && res.StatusCode < 500 {
		// Never embed raw provider body or headers in error values.
		return fault.New(fault.CodePaymentProviderRejected, op, 502, nil)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fault.New(fault.CodePaymentProviderUnavailable, op, 502, nil)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fault.New(fault.CodePaymentProviderUnavailable, op, 502, nil)
	}
	return nil
}

