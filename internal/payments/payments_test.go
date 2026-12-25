package payments_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/billing"
	"estetica/internal/catalog"
	"estetica/internal/clients"
	"estetica/internal/identity"
	"estetica/internal/payments"
	"estetica/internal/platform/database"
	"estetica/internal/platform/fault"
	_ "github.com/lib/pq"
)

type spyGateway struct {
	mu          sync.Mutex
	createCalls atomic.Int32
	checkCalls  atomic.Int32
	paidOrders  map[string]payments.CheckPaymentOutput
	lastCreate  payments.CreateLinkInput
}

func newSpyGateway() *spyGateway {
	return &spyGateway{paidOrders: map[string]payments.CheckPaymentOutput{}}
}

func (g *spyGateway) CreateLink(_ context.Context, in payments.CreateLinkInput) (payments.CreateLinkOutput, error) {
	g.createCalls.Add(1)
	g.mu.Lock()
	g.lastCreate = in
	g.mu.Unlock()
	return payments.CreateLinkOutput{
		CheckoutURL: "https://checkout.example/" + in.OrderNSU,
		Slug:        "slug-" + in.OrderNSU,
	}, nil
}

func (g *spyGateway) CheckPayment(_ context.Context, in payments.CheckPaymentInput) (payments.CheckPaymentOutput, error) {
	g.checkCalls.Add(1)
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.paidOrders[in.OrderNSU], nil
}

func (g *spyGateway) setPaid(orderNSU string, out payments.CheckPaymentOutput) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.paidOrders[orderNSU] = out
}

func (g *spyGateway) webhookToken() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	parts := strings.Split(g.lastCreate.WebhookURL, "/")
	if len(parts) == 0 {
		return ""
	}
	return parts[len(parts)-1]
}

func TestSecretEncryptionRoundTripAndRedaction(t *testing.T) {
	rawKey := make([]byte, 32)
	if _, err := rand.Read(rawKey); err != nil {
		t.Fatal(err)
	}
	key, err := payments.ParseKey(hex.EncodeToString(rawKey))
	if err != nil {
		t.Fatalf("ParseKey: %v", err)
	}
	secret := "inchk_live_very_secret_value"
	ct, err := payments.SealSecret(key, secret)
	if err != nil {
		t.Fatalf("SealSecret: %v", err)
	}
	if strings.Contains(string(ct), secret) {
		t.Fatalf("ciphertext leaked plaintext secret")
	}
	got, err := payments.OpenSecret(key, ct)
	if err != nil {
		t.Fatalf("OpenSecret: %v", err)
	}
	if got != secret {
		t.Fatalf("got %q, want %q", got, secret)
	}

	wrongKey := make([]byte, 32)
	if _, err := rand.Read(wrongKey); err != nil {
		t.Fatal(err)
	}
	_, err = payments.OpenSecret(wrongKey, ct)
	if err == nil {
		t.Fatal("expected error with wrong key")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error leaked secret: %v", err)
	}
	var fe *fault.Error
	if !errors.As(err, &fe) || fe.Code != fault.CodePaymentSecretDecryptFailed {
		t.Fatalf("unexpected error code: %v", err)
	}
}

func TestNormalizeHandleAndMethods(t *testing.T) {
	h, ok := payments.NormalizeHandle("  $Minha-Clinica.01 ")
	if !ok || h != "Minha-Clinica.01" {
		t.Fatalf("NormalizeHandle = (%q, %v)", h, ok)
	}
	if _, ok := payments.NormalizeHandle("a"); ok {
		t.Fatal("expected single char handle to fail")
	}
	methods, ok := payments.NormalizeAllowedMethods(nil)
	if !ok || !slices.Equal(methods, []string{"pix", "credit_card"}) {
		t.Fatalf("default methods = (%v, %v)", methods, ok)
	}
	if _, ok := payments.NormalizeAllowedMethods([]string{"boleto"}); ok {
		t.Fatal("expected unsupported method to fail")
	}
}

type payFixture struct {
	db               *sql.DB
	pay              payments.Store
	bill             billing.Store
	appt             appointments.Store
	gw               *spyGateway
	clinicA, clinicB int64
	actorA, actorB   int64
	profA, clientA   int64
	svcA             int64
	now              time.Time
}

func openPayFixture(t *testing.T, schema string) payFixture {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable PostgreSQL is unavailable")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	ctx := context.Background()
	if _, err := admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE"); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.ExecContext(ctx, "DROP SCHEMA IF EXISTS "+schema+" CASCADE") })

	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 5, 10, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	idStore := identity.NewStore(db)
	if err := idStore.Create(ctx, "Clinica A", "pay-a@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	if err := idStore.Create(ctx, "Clinica B", "pay-b@example.test", "uma-frase-longa-unica"); err != nil {
		t.Fatal(err)
	}
	actorA, err := idStore.AccountByEmail(ctx, "pay-a@example.test")
	if err != nil {
		t.Fatal(err)
	}
	actorB, err := idStore.AccountByEmail(ctx, "pay-b@example.test")
	if err != nil {
		t.Fatal(err)
	}
	clA, err := idStore.ListAccountClinics(ctx, actorA)
	if err != nil || len(clA) == 0 {
		t.Fatalf("list clinic A: %v", err)
	}
	clB, err := idStore.ListAccountClinics(ctx, actorB)
	if err != nil || len(clB) == 0 {
		t.Fatalf("list clinic B: %v", err)
	}
	clinicA, clinicB := clA[0].ClinicID, clB[0].ClinicID
	catStore := catalog.NewStore(db)
	profA, err := catStore.CreateProfessional(ctx, clinicA, actorA, "Dra. Ana", 0)
	if err != nil {
		t.Fatal(err)
	}
	svcA, err := catStore.CreateItem(ctx, clinicA, actorA, catalog.ItemInput{
		Kind: catalog.KindService, Name: "Limpeza", PriceCents: 20000, DurationMinutes: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	cliStore := clients.NewStore(db)
	clientA, err := cliStore.Create(ctx, clinicA, actorA, clients.Input{
		Name: "Lia", Phone: "+5592999990001", PreferredChannel: "whatsapp", MarketingConsent: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	keyBytes := make([]byte, 32)
	if _, err := rand.Read(keyBytes); err != nil {
		t.Fatal(err)
	}
	gw := newSpyGateway()
	billStore := billing.NewStore(db, clock)
	apptStore := appointments.NewStore(db, clock)
	payStore := payments.NewStore(payments.Config{
		DB:           db,
		Billing:      billStore,
		Appointments: apptStore,
		Key:          keyBytes,
		Gateways: map[string]payments.Gateway{
			payments.ProviderInfinitePay: gw,
		},
		AppURL:    "https://app.example",
		AllowFake: false,
		Now:       clock,
	})
	if _, err := payStore.UpsertProviderConfig(ctx, clinicA, actorA, payments.ProviderInfinitePay, "$clinica-a", "inchk_secret_a", []string{payments.MethodPix, payments.MethodCreditCard}, true); err != nil {
		t.Fatal(err)
	}

	return payFixture{
		db: db, pay: payStore, bill: billStore, appt: apptStore, gw: gw,
		clinicA: clinicA, clinicB: clinicB, actorA: actorA, actorB: actorB,
		profA: profA, clientA: clientA, svcA: svcA, now: now,
	}
}

func TestInstallmentChargeIdempotencyWebhookAndConflict(t *testing.T) {
	f := openPayFixture(t, "payments_installment_test")
	ctx := context.Background()

	saleID, err := f.bill.CreateAndConfirmSale(ctx, f.clinicA, f.actorA, billing.CreateSaleInput{
		ClientID:       f.clientA,
		ProfessionalID: f.profA,
		Items:          []billing.SaleItemInput{{CatalogItemID: f.svcA, Quantity: 1}},
		Installments:   1,
		FirstDueOn:     "2026-05-20",
		ConfirmedAt:    f.now,
		IdempotencyKey: "sale-key-0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	det, err := f.bill.GetDetail(ctx, f.clinicA, saleID)
	if err != nil {
		t.Fatal(err)
	}
	instID := det.Installments[0].ID

	// Create charge + idempotent replay (must not call gateway twice).
	c1, err := f.pay.CreateInstallmentCharge(ctx, f.clinicA, f.actorA, payments.CreateInstallmentChargeInput{
		InstallmentID:  instID,
		IdempotencyKey: "charge-key-0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	cReplay, err := f.pay.CreateInstallmentCharge(ctx, f.clinicA, f.actorA, payments.CreateInstallmentChargeInput{
		InstallmentID:  instID,
		IdempotencyKey: "charge-key-0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cReplay.ID != c1.ID || f.gw.createCalls.Load() != 1 {
		t.Fatalf("expected single gateway call and same charge id; got %d vs %d, calls=%d", cReplay.ID, c1.ID, f.gw.createCalls.Load())
	}

	// Mismatched payload with same idempotency_key returns 409 IDEMPOTENCY_CONFLICT.
	_, err = f.pay.CreateInstallmentCharge(ctx, f.clinicA, f.actorA, payments.CreateInstallmentChargeInput{
		InstallmentID:  instID,
		AmountCents:    5000,
		IdempotencyKey: "charge-key-0001",
	})
	var fe *fault.Error
	if !errors.As(err, &fe) || fe.Code != fault.CodeIdempotencyConflict {
		t.Fatalf("expected IDEMPOTENCY_CONFLICT, got %v", err)
	}

	// Second active pending charge on the same installment is rejected.
	_, err = f.pay.CreateInstallmentCharge(ctx, f.clinicA, f.actorA, payments.CreateInstallmentChargeInput{
		InstallmentID:  instID,
		IdempotencyKey: "charge-key-0002",
	})
	if !errors.As(err, &fe) || fe.Code != fault.CodePaymentChargeAlreadyActive {
		t.Fatalf("expected PAYMENT_CHARGE_ALREADY_ACTIVE, got %v", err)
	}

	// Cross-clinic isolation: clinic B cannot cancel clinic A's charge.
	if _, err := f.pay.CancelCharge(ctx, f.clinicB, f.actorB, c1.ID); !errors.As(err, &fe) || fe.Code != fault.CodeInvalidTransition {
		t.Fatalf("expected clinic B cancel to fail, got %v", err)
	}

	// Invalid webhook token must return 404 BEFORE calling CheckPayment.
	_, err = f.pay.VerifyAndSettle(ctx, c1.ID, "bad-token", true, 0, "tx-1", "")
	if !errors.As(err, &fe) || fe.Code != fault.CodeResourceNotFound {
		t.Fatalf("expected RESOURCE_NOT_FOUND for bad token, got %v", err)
	}
	if f.gw.checkCalls.Load() != 0 {
		t.Fatalf("CheckPayment must not run on invalid webhook token")
	}

	// Forged webhook where CheckPayment returns paid=false must NOT settle.
	validTok := f.gw.webhookToken()
	unchanged, err := f.pay.VerifyAndSettle(ctx, c1.ID, validTok, true, 0, "tx-forged", "")
	if err != nil {
		t.Fatal(err)
	}
	if unchanged.Status != payments.StatusPending {
		t.Fatalf("expected pending after paid=false, got %s", unchanged.Status)
	}

	// Concurrent verified webhooks settle exactly ONE billing payment.
	f.gw.setPaid(c1.OrderNSU, payments.CheckPaymentOutput{
		Paid: true, AmountCents: 20000, CaptureMethod: payments.MethodCreditCard,
	})
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.pay.VerifyAndSettle(ctx, c1.ID, validTok, true, 0, "tx-real", "slug-real")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent VerifyAndSettle failed: %v", err)
		}
	}

	updated, err := f.bill.GetDetail(ctx, f.clinicA, saleID)
	if err != nil {
		t.Fatal(err)
	}
	if len(updated.Payments) != 1 || updated.Payments[0].Method != payments.MethodCreditCard || updated.Installments[0].OpenCents() != 0 {
		t.Fatalf("expected exactly 1 credit_card payment settling installment, got %+v / open=%d", updated.Payments, updated.Installments[0].OpenCents())
	}
}

func TestManualPaymentBeforeWebhookMarksConflict(t *testing.T) {
	f := openPayFixture(t, "payments_conflict_test")
	ctx := context.Background()

	saleID, err := f.bill.CreateAndConfirmSale(ctx, f.clinicA, f.actorA, billing.CreateSaleInput{
		ClientID:       f.clientA,
		ProfessionalID: f.profA,
		Items:          []billing.SaleItemInput{{CatalogItemID: f.svcA, Quantity: 1}},
		Installments:   1,
		FirstDueOn:     "2026-05-20",
		ConfirmedAt:    f.now,
		IdempotencyKey: "sale-conflict-0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	det, _ := f.bill.GetDetail(ctx, f.clinicA, saleID)
	instID := det.Installments[0].ID

	c, err := f.pay.CreateInstallmentCharge(ctx, f.clinicA, f.actorA, payments.CreateInstallmentChargeInput{
		InstallmentID:  instID,
		IdempotencyKey: "charge-conflict-0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Operator settles manually before webhook arrives.
	if _, err := f.bill.RecordPayment(ctx, f.clinicA, f.actorA, instID, 20000, "cash", f.now, "manual-pay-1"); err != nil {
		t.Fatal(err)
	}
	// Now webhook reports the online link was also paid.
	f.gw.setPaid(c.OrderNSU, payments.CheckPaymentOutput{
		Paid: true, AmountCents: 20000, CaptureMethod: payments.MethodPix,
	})
	settled, err := f.pay.VerifyAndSettle(ctx, c.ID, f.gw.webhookToken(), true, 0, "tx-dup", "")
	if err != nil {
		t.Fatalf("expected graceful conflict status, got error: %v", err)
	}
	if settled.Status != payments.StatusConflict {
		t.Fatalf("expected conflict status, got %s", settled.Status)
	}
	after, _ := f.bill.GetDetail(ctx, f.clinicA, saleID)
	if len(after.Payments) != 1 {
		t.Fatalf("expected only 1 billing payment, got %d", len(after.Payments))
	}
}

func TestAppointmentDepositAutoConfirmsOnWebhook(t *testing.T) {
	f := openPayFixture(t, "payments_deposit_test")
	ctx := context.Background()

	apptID, err := f.appt.Book(ctx, f.clinicA, f.actorA, appointments.BookInput{
		ClientID:       f.clientA,
		ProfessionalID: f.profA,
		ServiceID:      f.svcA,
		StartAt:        f.now.Add(24 * time.Hour),
		EndAt:          f.now.Add(25 * time.Hour),
		IdempotencyKey: "appt-dep-0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.pay.CreateAppointmentDepositCharge(ctx, f.clinicA, f.actorA, payments.CreateAppointmentDepositInput{
		AppointmentID:  apptID,
		AmountCents:    5000,
		IdempotencyKey: "dep-charge-0001",
	})
	if err != nil {
		t.Fatal(err)
	}
	f.gw.setPaid(c.OrderNSU, payments.CheckPaymentOutput{
		Paid: true, AmountCents: 5000, CaptureMethod: payments.MethodPix,
	})
	paid, err := f.pay.VerifyAndSettle(ctx, c.ID, f.gw.webhookToken(), true, 0, "tx-dep", "")
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != payments.StatusPaid || paid.CaptureMethod != payments.MethodPix {
		t.Fatalf("unexpected deposit status: %+v", paid)
	}
	ap, _, err := f.appt.GetDetail(ctx, f.clinicA, apptID)
	if err != nil {
		t.Fatal(err)
	}
	if ap.Status != appointments.StatusConfirmed {
		t.Fatalf("expected appointment auto-confirmed, got %s", ap.Status)
	}
}
