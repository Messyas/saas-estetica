// Package asaas implements payments.Gateway for Asaas REST API v3 payment links.
package asaas

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"estetica/internal/payments"
	"estetica/internal/platform/fault"
)

const (
	ProdBaseURL    = "https://api.asaas.com/v3"
	SandboxBaseURL = "https://api-sandbox.asaas.com/v3"

	maxResponseBytes = 64 << 10
)

// Client calls Asaas v3 API over HTTPS for payment links and settlement checks.
type Client struct {
	ProdURL    string
	SandboxURL string
	HTTP       *http.Client
}

// NewClient constructs an Asaas REST v3 client with safe defaults.
func NewClient(prodURL, sandboxURL string, httpClient *http.Client) *Client {
	if strings.TrimSpace(prodURL) == "" {
		prodURL = ProdBaseURL
	}
	if strings.TrimSpace(sandboxURL) == "" {
		sandboxURL = SandboxBaseURL
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Client{
		ProdURL:    strings.TrimRight(strings.TrimSpace(prodURL), "/"),
		SandboxURL: strings.TrimRight(strings.TrimSpace(sandboxURL), "/"),
		HTTP:       httpClient,
	}
}

func (c *Client) baseURL(sandbox bool) string {
	if sandbox {
		return c.SandboxURL
	}
	return c.ProdURL
}

type paymentLinkCallback struct {
	SuccessURL   string `json:"successUrl,omitempty"`
	AutoRedirect bool   `json:"autoRedirect"`
}

type createLinkRequest struct {
	Name              string               `json:"name"`
	Description       string               `json:"description,omitempty"`
	Value             float64              `json:"value"`
	BillingType       string               `json:"billingType"`
	ChargeType        string               `json:"chargeType"`
	ExternalReference string               `json:"externalReference"`
	Callback          *paymentLinkCallback `json:"callback,omitempty"`
}

type createLinkResponse struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

type listPaymentsResponse struct {
	Data []struct {
		Status      string  `json:"status"`
		Value       float64 `json:"value"`
		BillingType string  `json:"billingType"`
	} `json:"data"`
}

// CreateLink creates a detached Asaas payment link supporting Pix only or Pix + Credit Card.
func (c *Client) CreateLink(ctx context.Context, in payments.CreateLinkInput) (payments.CreateLinkOutput, error) {
	const op = "asaas.create_link"
	if strings.TrimSpace(in.APIKey) == "" {
		return payments.CreateLinkOutput{}, fault.New(fault.CodePaymentProviderRejected, op, 400, nil)
	}
	billingType := "PIX"
	if slices.Contains(in.AllowedMethods, payments.MethodCreditCard) {
		billingType = "UNDEFINED"
	}
	reqBody := createLinkRequest{
		Name:              in.Description,
		Description:       in.Description,
		Value:             float64(in.AmountCents) / 100.0,
		BillingType:       billingType,
		ChargeType:        "DETACHED",
		ExternalReference: in.OrderNSU,
	}
	if strings.TrimSpace(in.RedirectURL) != "" {
		reqBody.Callback = &paymentLinkCallback{
			SuccessURL:   strings.TrimSpace(in.RedirectURL),
			AutoRedirect: true,
		}
	}
	raw, err := json.Marshal(reqBody)
	if err != nil {
		return payments.CreateLinkOutput{}, fault.New(fault.CodeInvalidForm, op, 400, err)
	}
	var resp createLinkResponse
	if err := c.doJSON(ctx, op, http.MethodPost, c.baseURL(in.Sandbox)+"/paymentLinks", in.APIKey, bytes.NewReader(raw), &resp); err != nil {
		return payments.CreateLinkOutput{}, err
	}
	if strings.TrimSpace(resp.URL) == "" {
		return payments.CreateLinkOutput{}, fault.New(fault.CodePaymentProviderUnavailable, op, 502, nil)
	}
	return payments.CreateLinkOutput{
		CheckoutURL: strings.TrimSpace(resp.URL),
		Slug:        strings.TrimSpace(resp.ID),
	}, nil
}

// CheckPayment verifies payment settlement by querying Asaas /payments for the paymentLink or externalReference.
func (c *Client) CheckPayment(ctx context.Context, in payments.CheckPaymentInput) (payments.CheckPaymentOutput, error) {
	const op = "asaas.check_payment"
	if strings.TrimSpace(in.APIKey) == "" {
		return payments.CheckPaymentOutput{}, fault.New(fault.CodePaymentProviderRejected, op, 400, nil)
	}
	q := url.Values{}
	if strings.TrimSpace(in.Slug) != "" {
		q.Set("paymentLink", strings.TrimSpace(in.Slug))
	} else {
		q.Set("externalReference", strings.TrimSpace(in.OrderNSU))
	}
	var resp listPaymentsResponse
	if err := c.doJSON(ctx, op, http.MethodGet, c.baseURL(in.Sandbox)+"/payments?"+q.Encode(), in.APIKey, nil, &resp); err != nil {
		return payments.CheckPaymentOutput{}, err
	}
	for _, p := range resp.Data {
		switch strings.ToUpper(strings.TrimSpace(p.Status)) {
		case "RECEIVED", "CONFIRMED", "RECEIVED_IN_CASH":
			method := payments.MethodPix
			if strings.ToUpper(strings.TrimSpace(p.BillingType)) == "CREDIT_CARD" {
				method = payments.MethodCreditCard
			}
			return payments.CheckPaymentOutput{
				Paid:          true,
				AmountCents:   int64(p.Value*100 + 0.5),
				CaptureMethod: method,
			}, nil
		}
	}
	return payments.CheckPaymentOutput{Paid: false}, nil
}

func (c *Client) doJSON(ctx context.Context, op, method, targetURL, apiKey string, body io.Reader, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return fault.New(fault.CodePaymentProviderUnavailable, op, 502, err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("access_token", strings.TrimSpace(apiKey))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fault.New(fault.CodePaymentProviderUnavailable, op, 502, err)
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes))
	if err != nil {
		return fault.New(fault.CodePaymentProviderUnavailable, op, 502, err)
	}
	if res.StatusCode >= 400 && res.StatusCode < 500 {
		// Never expose API key or raw provider error payloads.
		return fault.New(fault.CodePaymentProviderRejected, op, 502, nil)
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fault.New(fault.CodePaymentProviderUnavailable, op, 502, nil)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fault.New(fault.CodePaymentProviderUnavailable, op, 502, nil)
	}
	return nil
}

