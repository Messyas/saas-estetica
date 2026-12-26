package asaas

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"estetica/internal/payments"
	"estetica/internal/platform/fault"
)

func TestCreateLinkPixAndCardAndSandboxRouting(t *testing.T) {
	var gotToken string
	var gotBody createLinkRequest
	sandboxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/paymentLinks" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		gotToken = r.Header.Get("access_token")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"id":"lnk_123","url":"https://sandbox.asaas.com/c/lnk_123"}`))
	}))
	defer sandboxSrv.Close()

	client := NewClient("https://unused-prod.example", sandboxSrv.URL, sandboxSrv.Client())
	out, err := client.CreateLink(context.Background(), payments.CreateLinkInput{
		APIKey:         "$aact_sandbox_secret",
		Sandbox:        true,
		OrderNSU:       "cl1-ord1",
		Description:    "Peeling Químico",
		AmountCents:    25050,
		AllowedMethods: []string{payments.MethodPix, payments.MethodCreditCard},
		RedirectURL:    "https://app.example/payments/return/1",
	})
	if err != nil {
		t.Fatalf("CreateLink: %v", err)
	}
	if out.CheckoutURL != "https://sandbox.asaas.com/c/lnk_123" || out.Slug != "lnk_123" {
		t.Fatalf("unexpected output: %+v", out)
	}
	if gotToken != "$aact_sandbox_secret" {
		t.Fatal("expected access_token header")
	}
	if gotBody.BillingType != "UNDEFINED" || gotBody.Value != 250.5 || gotBody.ChargeType != "DETACHED" {
		t.Fatalf("unexpected body: %+v", gotBody)
	}
}

func TestCreateLinkPixOnly(t *testing.T) {
	var gotBody createLinkRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"id":"lnk_pix","url":"https://asaas.com/c/lnk_pix"}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "", srv.Client())
	_, err := client.CreateLink(context.Background(), payments.CreateLinkInput{
		APIKey:         "$aact_prod_secret",
		OrderNSU:       "cl1-pix",
		Description:    "Sinal",
		AmountCents:    5000,
		AllowedMethods: []string{payments.MethodPix},
	})
	if err != nil {
		t.Fatalf("CreateLink: %v", err)
	}
	if gotBody.BillingType != "PIX" {
		t.Fatalf("expected PIX billingType, got %q", gotBody.BillingType)
	}
}

func TestCheckPaymentAndSecretRedaction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/payments" {
			_, _ = w.Write([]byte(`{"data":[{"status":"CONFIRMED","value":250.50,"billingType":"CREDIT_CARD"}]}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("invalid key $aact_never_leak"))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, "", srv.Client())
	out, err := client.CheckPayment(context.Background(), payments.CheckPaymentInput{
		APIKey: "$aact_prod", Slug: "lnk_123", OrderNSU: "cl1-ord1",
	})
	if err != nil || !out.Paid || out.AmountCents != 25050 || out.CaptureMethod != payments.MethodCreditCard {
		t.Fatalf("unexpected check output: %+v err=%v", out, err)
	}

	_, err = client.CreateLink(context.Background(), payments.CreateLinkInput{
		APIKey: "$aact_never_leak", OrderNSU: "x", Description: "d", AmountCents: 100, AllowedMethods: []string{payments.MethodPix},
	})
	var fe *fault.Error
	if !errors.As(err, &fe) || fe.Code != fault.CodePaymentProviderRejected {
		t.Fatalf("expected PAYMENT_PROVIDER_REJECTED, got %v", err)
	}
	if strings.Contains(err.Error(), "$aact_never_leak") {
		t.Fatalf("error leaked secret: %v", err)
	}
}

