package infinitepay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"estetica/internal/payments"
	"estetica/internal/platform/fault"
)

func TestCreateLinkPixAndCard(t *testing.T) {
	var gotKey string
	var gotBody createLinkRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/links" || r.Method != http.MethodPost {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		gotKey = r.Header.Get("X-Api-Key")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"url":"https://checkout.infinitepay.io/abc123","slug":"abc123"}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, srv.Client())
	out, err := client.CreateLink(context.Background(), payments.CreateLinkInput{
		Handle:         "clinica-demo",
		APIKey:         "inchk_super_secret",
		OrderNSU:       "cl1-order1",
		Description:    "Limpeza de pele",
		AmountCents:    15000,
		AllowedMethods: []string{payments.MethodPix, payments.MethodCreditCard},
		RedirectURL:    "https://app.example/payments/return/1",
		WebhookURL:     "https://app.example/webhooks/payments/infinitepay/1/tok",
	})
	if err != nil {
		t.Fatalf("CreateLink failed: %v", err)
	}
	if out.CheckoutURL != "https://checkout.infinitepay.io/abc123" || out.Slug != "abc123" {
		t.Fatalf("unexpected output: %+v", out)
	}
	if gotKey != "inchk_super_secret" {
		t.Fatalf("expected X-Api-Key header to be forwarded")
	}
	if !gotBody.Options.SinglePayment {
		t.Fatalf("expected single_payment=true")
	}
	if !slices.Equal(gotBody.Options.PaymentMethodsEnabled, []string{"pix", "credit_card"}) {
		t.Fatalf("unexpected methods: %+v", gotBody.Options.PaymentMethodsEnabled)
	}
	if len(gotBody.Items) != 1 || gotBody.Items[0].Amount != 15000 {
		t.Fatalf("unexpected items: %+v", gotBody.Items)
	}
}

func TestCreateLinkPixOnly(t *testing.T) {
	var gotBody createLinkRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"url":"https://checkout.infinitepay.io/pixonly"}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, srv.Client())
	_, err := client.CreateLink(context.Background(), payments.CreateLinkInput{
		Handle:         "clinica-demo",
		OrderNSU:       "cl1-order2",
		Description:    "Sinal",
		AmountCents:    5000,
		AllowedMethods: []string{payments.MethodPix},
	})
	if err != nil {
		t.Fatalf("CreateLink failed: %v", err)
	}
	if !slices.Equal(gotBody.Options.PaymentMethodsEnabled, []string{"pix"}) {
		t.Fatalf("expected pix only, got: %+v", gotBody.Options.PaymentMethodsEnabled)
	}
}

func TestCheckPayment(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/payment_check" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"paid":true,"paid_amount":15000,"capture_method":"credit_card"}`))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, srv.Client())
	out, err := client.CheckPayment(context.Background(), payments.CheckPaymentInput{
		Handle:         "clinica-demo",
		APIKey:         "inchk_secret",
		OrderNSU:       "cl1-order1",
		TransactionNSU: "tx-1",
		Slug:           "abc123",
	})
	if err != nil {
		t.Fatalf("CheckPayment failed: %v", err)
	}
	if !out.Paid || out.AmountCents != 15000 || out.CaptureMethod != payments.MethodCreditCard {
		t.Fatalf("unexpected check output: %+v", out)
	}
}

func TestProviderErrorsRedactSecrets(t *testing.T) {
	secret := "inchk_never_leak_this"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("bad key " + secret))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, srv.Client())
	_, err := client.CreateLink(context.Background(), payments.CreateLinkInput{
		Handle:         "clinica-demo",
		APIKey:         secret,
		OrderNSU:       "cl1-err",
		Description:    "Teste",
		AmountCents:    1000,
		AllowedMethods: []string{payments.MethodPix},
	})
	if err == nil {
		t.Fatal("expected error for 401")
	}
	var fe *fault.Error
	if !errors.As(err, &fe) || fe.Code != fault.CodePaymentProviderRejected {
		t.Fatalf("expected PAYMENT_PROVIDER_REJECTED, got: %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked secret: %v", err)
	}
}

