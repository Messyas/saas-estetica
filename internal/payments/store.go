package payments

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"estetica/internal/appointments"
	"estetica/internal/billing"
	"estetica/internal/platform/fault"
	"github.com/lib/pq"
)

// Store orchestrates payment provider configuration, charge creation, and verified settlement.
type Store struct {
	db           *sql.DB
	billing      billing.Store
	appointments appointments.Store
	key          []byte
	gateways     map[string]Gateway
	appURL       string
	allowFake    bool
	now          func() time.Time
}

// Config configures a payments.Store.
type Config struct {
	DB           *sql.DB
	Billing      billing.Store
	Appointments appointments.Store
	Key          []byte
	Gateways     map[string]Gateway
	AppURL       string
	AllowFake    bool
	Now          func() time.Time
}

// NewStore builds a concrete payments Store.
func NewStore(cfg Config) Store {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	gws := cfg.Gateways
	if gws == nil {
		gws = map[string]Gateway{}
	}
	return Store{
		db:           cfg.DB,
		billing:      cfg.Billing,
		appointments: cfg.Appointments,
		key:          cfg.Key,
		gateways:     gws,
		appURL:       strings.TrimRight(strings.TrimSpace(cfg.AppURL), "/"),
		allowFake:    cfg.AllowFake,
		now:          now,
	}
}

// KeyConfigured reports whether a valid 32-byte encryption key is loaded.
func (s Store) KeyConfigured() bool {
	return len(s.key) == keyBytes
}

// AllowFake reports whether the local fake provider is enabled in this environment.
func (s Store) AllowFake() bool {
	return s.allowFake
}

func isUniqueViolation(err error, constraint string) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "23505" && (constraint == "" || pqErr.Constraint == constraint)
}

func randomHex(byteLen int) (string, error) {
	b := make([]byte, byteLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// ProviderSettingsInput configures a clinic's payment provider.
type ProviderSettingsInput struct {
	Provider       string
	Handle         string
	APIKey         string
	MerchantName   string
	MerchantCity   string
	Sandbox        bool
	AllowedMethods []string
	Active         bool
}

// UpsertProviderConfig saves or updates a clinic's payment provider settings.
// When apiKey is empty on an existing provider row, the stored secret ciphertext is preserved.
func (s Store) UpsertProviderConfig(ctx context.Context, clinicID, actorID int64, provider, rawHandle, apiKey string, allowedMethods []string, active bool) (ProviderConfig, error) {
	return s.UpsertProviderSettings(ctx, clinicID, actorID, ProviderSettingsInput{
		Provider:       provider,
		Handle:         rawHandle,
		APIKey:         apiKey,
		AllowedMethods: allowedMethods,
		Active:         active,
	})
}

// UpsertProviderSettings saves or updates a clinic's payment provider settings including Pix/Asaas options.
func (s Store) UpsertProviderSettings(ctx context.Context, clinicID, actorID int64, in ProviderSettingsInput) (ProviderConfig, error) {
	const op = "payments.upsert_provider"
	provider := strings.TrimSpace(in.Provider)
	if !ValidProvider(provider) || (provider == ProviderFake && !s.allowFake) {
		return ProviderConfig{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	handle, ok := NormalizeProviderHandle(provider, in.Handle)
	if !ok {
		return ProviderConfig{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	allowedMethods := in.AllowedMethods
	if provider == ProviderPixStatic {
		allowedMethods = []string{MethodPix}
	}
	methods, ok := NormalizeAllowedMethods(allowedMethods)
	if !ok {
		return ProviderConfig{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	apiKey := strings.TrimSpace(in.APIKey)
	if len(apiKey) > 512 {
		return ProviderConfig{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	merchantName := strings.TrimSpace(in.MerchantName)
	merchantCity := strings.TrimSpace(in.MerchantCity)
	if len(merchantName) > 60 || len(merchantCity) > 40 {
		return ProviderConfig{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	active := in.Active
	sandbox := in.Sandbox && provider == ProviderAsaas

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ProviderConfig{}, fault.New(fault.CodeTransactionBeginFailed, op, 503, err)
	}
	defer func() { _ = tx.Rollback() }()

	var existingCipher []byte
	var existingHint string
	err = tx.QueryRowContext(
		ctx,
		`SELECT secret_ciphertext, secret_hint FROM clinic_payment_providers WHERE clinic_id=$1 AND provider=$2 FOR UPDATE`,
		clinicID, provider,
	).Scan(&existingCipher, &existingHint)
	exists := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return ProviderConfig{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	var cipherBytes []byte
	hint := existingHint
	if apiKey != "" {
		sealed, err := SealSecret(s.key, apiKey)
		if err != nil {
			return ProviderConfig{}, err
		}
		cipherBytes = sealed
		hint = secretHint(apiKey)
	} else if exists {
		cipherBytes = existingCipher
	} else {
		cipherBytes = []byte{}
		hint = ""
	}

	now := s.now().UTC()
	if active {
		// Ensure a single active provider per clinic for predictable checkout behavior.
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE clinic_payment_providers SET active=false, updated_at=$3 WHERE clinic_id=$1 AND provider<>$2 AND active=true`,
			clinicID, provider, now,
		); err != nil {
			return ProviderConfig{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
	}

	var out ProviderConfig
	var outMethods pq.StringArray
	err = tx.QueryRowContext(
		ctx,
		`INSERT INTO clinic_payment_providers(clinic_id, provider, active, account_handle, secret_ciphertext, secret_hint, merchant_name, merchant_city, sandbox, allowed_methods, created_at, updated_at)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11)
		 ON CONFLICT (clinic_id, provider) DO UPDATE
		 SET active = EXCLUDED.active,
		     account_handle = EXCLUDED.account_handle,
		     secret_ciphertext = EXCLUDED.secret_ciphertext,
		     secret_hint = EXCLUDED.secret_hint,
		     merchant_name = EXCLUDED.merchant_name,
		     merchant_city = EXCLUDED.merchant_city,
		     sandbox = EXCLUDED.sandbox,
		     allowed_methods = EXCLUDED.allowed_methods,
		     updated_at = EXCLUDED.updated_at
		 RETURNING id, clinic_id, provider, active, account_handle, secret_hint, (octet_length(secret_ciphertext) > 0), merchant_name, merchant_city, sandbox, allowed_methods, updated_at`,
		clinicID, provider, active, handle, cipherBytes, hint, merchantName, merchantCity, sandbox, pq.Array(methods), now,
	).Scan(&out.ID, &out.ClinicID, &out.Provider, &out.Active, &out.AccountHandle, &out.SecretHint, &out.HasSecret, &out.MerchantName, &out.MerchantCity, &out.Sandbox, &outMethods, &out.UpdatedAt)
	if err != nil {
		return ProviderConfig{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	out.AllowedMethods = []string(outMethods)

	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1,$2,'payment_provider.updated','payment_provider',$3)`,
		clinicID, actor, out.ID,
	); err != nil {
		return ProviderConfig{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if err := tx.Commit(); err != nil {
		return ProviderConfig{}, fault.New(fault.CodeTransactionCommitFailed, op, 503, err)
	}
	return out, nil
}

// GetActiveProviderConfig returns the active provider configuration for a clinic without exposing secrets.
func (s Store) GetActiveProviderConfig(ctx context.Context, clinicID int64) (ProviderConfig, bool, error) {
	const op = "payments.get_active_provider"
	var out ProviderConfig
	var methods pq.StringArray
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, clinic_id, provider, active, account_handle, secret_hint, (octet_length(secret_ciphertext) > 0), merchant_name, merchant_city, sandbox, allowed_methods, updated_at
		 FROM clinic_payment_providers
		 WHERE clinic_id=$1 AND active=true
		 ORDER BY updated_at DESC, id DESC
		 LIMIT 1`,
		clinicID,
	).Scan(&out.ID, &out.ClinicID, &out.Provider, &out.Active, &out.AccountHandle, &out.SecretHint, &out.HasSecret, &out.MerchantName, &out.MerchantCity, &out.Sandbox, &methods, &out.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ProviderConfig{}, false, nil
	}
	if err != nil {
		return ProviderConfig{}, false, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	out.AllowedMethods = []string(methods)
	return out, true, nil
}

type providerCredentials struct {
	provider       string
	handle         string
	apiKey         string
	merchantName   string
	merchantCity   string
	sandbox        bool
	allowedMethods []string
}

func (s Store) loadActiveCredentials(ctx context.Context, clinicID int64, providerFilter string) (providerCredentials, error) {
	const op = "payments.load_credentials"
	var out providerCredentials
	var cipherBytes []byte
	var methods pq.StringArray
	var err error
	if providerFilter != "" {
		err = s.db.QueryRowContext(
			ctx,
			`SELECT provider, account_handle, secret_ciphertext, merchant_name, merchant_city, sandbox, allowed_methods
			 FROM clinic_payment_providers
			 WHERE clinic_id=$1 AND provider=$2`,
			clinicID, providerFilter,
		).Scan(&out.provider, &out.handle, &cipherBytes, &out.merchantName, &out.merchantCity, &out.sandbox, &methods)
	} else {
		err = s.db.QueryRowContext(
			ctx,
			`SELECT provider, account_handle, secret_ciphertext, merchant_name, merchant_city, sandbox, allowed_methods
			 FROM clinic_payment_providers
			 WHERE clinic_id=$1 AND active=true
			 ORDER BY updated_at DESC, id DESC
			 LIMIT 1`,
			clinicID,
		).Scan(&out.provider, &out.handle, &cipherBytes, &out.merchantName, &out.merchantCity, &out.sandbox, &methods)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return providerCredentials{}, fault.New(fault.CodePaymentProviderNotConfigured, op, 409, nil)
	}
	if err != nil {
		return providerCredentials{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if len(cipherBytes) > 0 {
		secret, err := OpenSecret(s.key, cipherBytes)
		if err != nil {
			return providerCredentials{}, err
		}
		out.apiKey = secret
	}
	out.allowedMethods = []string(methods)
	return out, nil
}

func (s Store) resolveGateway(provider string) (Gateway, error) {
	const op = "payments.resolve_gateway"
	if provider == ProviderFake && !s.allowFake {
		return nil, fault.New(fault.CodePaymentProviderUnavailable, op, 503, nil)
	}
	gw, ok := s.gateways[provider]
	if !ok || gw == nil {
		return nil, fault.New(fault.CodePaymentProviderUnavailable, op, 503, nil)
	}
	return gw, nil
}

const chargeColumns = `id, clinic_id, COALESCE(sale_id, 0), COALESCE(installment_id, 0), COALESCE(appointment_id, 0),
	provider, order_nsu, description, amount_cents, status, checkout_url, pix_emv, provider_slug, provider_transaction_nsu,
	capture_method, COALESCE(billing_payment_id, 0), expires_at, paid_at, last_checked_at, created_at, updated_at`

func scanCharge(row interface{ Scan(...any) error }) (Charge, error) {
	var c Charge
	var paidAt, lastChecked sql.NullTime
	err := row.Scan(
		&c.ID, &c.ClinicID, &c.SaleID, &c.InstallmentID, &c.AppointmentID,
		&c.Provider, &c.OrderNSU, &c.Description, &c.AmountCents, &c.Status, &c.CheckoutURL, &c.PixEMV,
		&c.ProviderSlug, &c.ProviderTransactionNSU, &c.CaptureMethod, &c.BillingPaymentID,
		&c.ExpiresAt, &paidAt, &lastChecked, &c.CreatedAt, &c.UpdatedAt,
	)
	if paidAt.Valid {
		c.PaidAt = paidAt.Time
	}
	if lastChecked.Valid {
		c.LastCheckedAt = lastChecked.Time
	}
	return c, err
}

func (s Store) lookupIdempotentCharge(ctx context.Context, clinicID int64, idemKey, reqHash, op string) (Charge, bool, error) {
	if idemKey == "" {
		return Charge{}, false, nil
	}
	var existingHash string
	var chargeID int64
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, request_hash FROM payment_charges WHERE clinic_id=$1 AND idempotency_key=$2`,
		clinicID, idemKey,
	).Scan(&chargeID, &existingHash)
	if errors.Is(err, sql.ErrNoRows) {
		return Charge{}, false, nil
	}
	if err != nil {
		return Charge{}, false, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if existingHash != "" && existingHash != reqHash {
		return Charge{}, false, fault.New(fault.CodeIdempotencyConflict, op, 409, nil)
	}
	c, err := s.getChargeByID(ctx, chargeID, clinicID)
	if err != nil {
		return Charge{}, false, err
	}
	return c, true, nil
}

func (s Store) getChargeByID(ctx context.Context, chargeID, clinicID int64) (Charge, error) {
	const op = "payments.get_charge"
	var row *sql.Row
	if clinicID > 0 {
		row = s.db.QueryRowContext(ctx, `SELECT `+chargeColumns+` FROM payment_charges WHERE id=$1 AND clinic_id=$2`, chargeID, clinicID)
	} else {
		row = s.db.QueryRowContext(ctx, `SELECT `+chargeColumns+` FROM payment_charges WHERE id=$1`, chargeID)
	}
	c, err := scanCharge(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Charge{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return c, nil
}

// CreateInstallmentCharge creates a hosted payment link for an open sale installment.
func (s Store) CreateInstallmentCharge(ctx context.Context, clinicID, actorID int64, in CreateInstallmentChargeInput) (Charge, error) {
	const op = "payments.create_installment_charge"
	if in.InstallmentID <= 0 || in.AmountCents < 0 {
		return Charge{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	idemKey := strings.TrimSpace(in.IdempotencyKey)
	if idemKey == "" {
		return Charge{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > 120 {
		return Charge{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	reqHash := hashInstallmentCharge(in.InstallmentID, in.AmountCents, desc)
	if existing, found, err := s.lookupIdempotentCharge(ctx, clinicID, idemKey, reqHash, op); err != nil {
		return Charge{}, err
	} else if found {
		return existing, nil
	}

	var saleID, total, paid, cancelled int64
	var seqNo int
	var saleStatus string
	err := s.db.QueryRowContext(
		ctx,
		`SELECT i.sale_id, i.sequence_no, i.amount_cents, i.paid_cents, i.cancelled_cents, s.status
		 FROM installments i
		 JOIN sales s ON s.clinic_id = i.clinic_id AND s.id = i.sale_id
		 WHERE i.clinic_id=$1 AND i.id=$2`,
		clinicID, in.InstallmentID,
	).Scan(&saleID, &seqNo, &total, &paid, &cancelled, &saleStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return Charge{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if saleStatus != billing.StatusConfirmed {
		return Charge{}, fault.New(fault.CodeSaleNotConfirmed, op, 409, nil)
	}
	open := total - paid - cancelled
	if open <= 0 {
		return Charge{}, fault.New(fault.CodePaymentExceedsBalance, op, 409, nil)
	}
	amount := in.AmountCents
	if amount == 0 {
		amount = open
	}
	if amount > open {
		return Charge{}, fault.New(fault.CodePaymentExceedsBalance, op, 409, nil)
	}
	if desc == "" {
		desc = fmt.Sprintf("Venda #%d - Parcela %d", saleID, seqNo)
	}

	creds, err := s.loadActiveCredentials(ctx, clinicID, "")
	if err != nil {
		return Charge{}, err
	}
	gw, err := s.resolveGateway(creds.provider)
	if err != nil {
		return Charge{}, err
	}

	return s.createChargeWithGateway(ctx, clinicID, actorID, saleID, in.InstallmentID, 0, amount, desc, idemKey, reqHash, creds, gw, op)
}

// CreateAppointmentDepositCharge creates a hosted deposit payment link for an active appointment.
func (s Store) CreateAppointmentDepositCharge(ctx context.Context, clinicID, actorID int64, in CreateAppointmentDepositInput) (Charge, error) {
	const op = "payments.create_deposit_charge"
	if in.AppointmentID <= 0 || in.AmountCents <= 0 {
		return Charge{}, fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}
	idemKey := strings.TrimSpace(in.IdempotencyKey)
	if idemKey == "" {
		return Charge{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > 120 {
		return Charge{}, fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	reqHash := hashDepositCharge(in.AppointmentID, in.AmountCents, desc)
	if existing, found, err := s.lookupIdempotentCharge(ctx, clinicID, idemKey, reqHash, op); err != nil {
		return Charge{}, err
	} else if found {
		return existing, nil
	}

	var status, serviceName string
	err := s.db.QueryRowContext(
		ctx,
		`SELECT a.status, ci.name
		 FROM appointments a
		 JOIN catalog_items ci ON ci.clinic_id = a.clinic_id AND ci.id = a.service_id
		 WHERE a.clinic_id=$1 AND a.id=$2`,
		clinicID, in.AppointmentID,
	).Scan(&status, &serviceName)
	if errors.Is(err, sql.ErrNoRows) {
		return Charge{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if status != appointments.StatusScheduled && status != appointments.StatusConfirmed {
		return Charge{}, fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}
	if desc == "" {
		desc = fmt.Sprintf("Sinal - %s (#%d)", serviceName, in.AppointmentID)
		if len(desc) > 120 {
			desc = desc[:120]
		}
	}

	creds, err := s.loadActiveCredentials(ctx, clinicID, "")
	if err != nil {
		return Charge{}, err
	}
	gw, err := s.resolveGateway(creds.provider)
	if err != nil {
		return Charge{}, err
	}

	return s.createChargeWithGateway(ctx, clinicID, actorID, 0, 0, in.AppointmentID, in.AmountCents, desc, idemKey, reqHash, creds, gw, op)
}

func (s Store) createChargeWithGateway(
	ctx context.Context,
	clinicID, actorID, saleID, installmentID, appointmentID, amountCents int64,
	description, idemKey, reqHash string,
	creds providerCredentials,
	gw Gateway,
	op string,
) (Charge, error) {
	randNSU, err := randomHex(8)
	if err != nil {
		return Charge{}, fault.New(fault.CodePaymentProviderUnavailable, op, 503, err)
	}
	orderNSU := fmt.Sprintf("cl%d-%s", clinicID, randNSU)
	webhookToken, err := randomHex(24)
	if err != nil {
		return Charge{}, fault.New(fault.CodePaymentProviderUnavailable, op, 503, err)
	}
	tokenHash := hashToken(webhookToken)

	now := s.now().UTC()
	expiresAt := now.Add(DefaultChargeTTL)

	var saleNull, instNull, apptNull, actorNull sql.NullInt64
	if saleID > 0 {
		saleNull = sql.NullInt64{Int64: saleID, Valid: true}
	}
	if installmentID > 0 {
		instNull = sql.NullInt64{Int64: installmentID, Valid: true}
	}
	if appointmentID > 0 {
		apptNull = sql.NullInt64{Int64: appointmentID, Valid: true}
	}
	if actorID > 0 {
		actorNull = sql.NullInt64{Int64: actorID, Valid: true}
	}

	var chargeID int64
	err = s.db.QueryRowContext(
		ctx,
		`INSERT INTO payment_charges(
			clinic_id, sale_id, installment_id, appointment_id, provider, order_nsu,
			description, amount_cents, status, webhook_token_hash, idempotency_key,
			request_hash, actor_account_id, expires_at, created_at, updated_at
		) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'pending',$9,$10,$11,$12,$13,$14,$14)
		RETURNING id`,
		clinicID, saleNull, instNull, apptNull, creds.provider, orderNSU,
		description, amountCents, tokenHash, idemKey, reqHash, actorNull, expiresAt, now,
	).Scan(&chargeID)
	if err != nil {
		if isUniqueViolation(err, "payment_charges_clinic_idempotency_idx") {
			if existing, found, lerr := s.lookupIdempotentCharge(ctx, clinicID, idemKey, reqHash, op); lerr != nil {
				return Charge{}, lerr
			} else if found {
				return existing, nil
			}
		}
		if isUniqueViolation(err, "payment_charges_active_installment_idx") || isUniqueViolation(err, "payment_charges_active_appointment_idx") {
			return Charge{}, fault.New(fault.CodePaymentChargeAlreadyActive, op, 409, nil)
		}
		return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	webhookURL := fmt.Sprintf("%s/webhooks/payments/%s/%d/%s", s.appURL, creds.provider, chargeID, webhookToken)
	redirectURL := fmt.Sprintf("%s/payments/return/%d", s.appURL, chargeID)

	res, gwErr := gw.CreateLink(ctx, CreateLinkInput{
		Handle:         creds.handle,
		APIKey:         creds.apiKey,
		MerchantName:   creds.merchantName,
		MerchantCity:   creds.merchantCity,
		Sandbox:        creds.sandbox,
		OrderNSU:       orderNSU,
		Description:    description,
		AmountCents:    amountCents,
		AllowedMethods: creds.allowedMethods,
		RedirectURL:    redirectURL,
		WebhookURL:     webhookURL,
	})
	if gwErr != nil {
		// Release the active-pending unique slot so the clinic can retry cleanly.
		_, _ = s.db.ExecContext(ctx, `UPDATE payment_charges SET status='failed', updated_at=$2 WHERE id=$1 AND status='pending'`, chargeID, s.now().UTC())
		return Charge{}, gwErr
	}

	if _, err := s.db.ExecContext(
		ctx,
		`UPDATE payment_charges SET checkout_url=$2, pix_emv=$3, provider_slug=$4, updated_at=$5 WHERE id=$1`,
		chargeID, strings.TrimSpace(res.CheckoutURL), strings.TrimSpace(res.PixEMV), strings.TrimSpace(res.Slug), s.now().UTC(),
	); err != nil {
		return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	_, _ = s.db.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1,$2,'payment_charge.created','payment_charge',$3)`,
		clinicID, actorNull, chargeID,
	)
	return s.getChargeByID(ctx, chargeID, clinicID)
}

// ListChargesBySale returns all payment charges associated with a sale, newest first.
func (s Store) ListChargesBySale(ctx context.Context, clinicID, saleID int64) ([]Charge, error) {
	const op = "payments.list_by_sale"
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT `+chargeColumns+` FROM payment_charges WHERE clinic_id=$1 AND sale_id=$2 ORDER BY id DESC`,
		clinicID, saleID,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var out []Charge
	for rows.Next() {
		c, err := scanCharge(rows)
		if err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListChargesByAppointment returns all deposit charges associated with an appointment, newest first.
func (s Store) ListChargesByAppointment(ctx context.Context, clinicID, appointmentID int64) ([]Charge, error) {
	const op = "payments.list_by_appointment"
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT `+chargeColumns+` FROM payment_charges WHERE clinic_id=$1 AND appointment_id=$2 ORDER BY id DESC`,
		clinicID, appointmentID,
	)
	if err != nil {
		return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	defer rows.Close()
	var out []Charge
	for rows.Next() {
		c, err := scanCharge(rows)
		if err != nil {
			return nil, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SumPaidDepositsByAppointment returns the total verified deposit cents paid for an appointment.
func (s Store) SumPaidDepositsByAppointment(ctx context.Context, clinicID, appointmentID int64) (int64, error) {
	const op = "payments.sum_paid_deposits"
	if clinicID <= 0 || appointmentID <= 0 {
		return 0, nil
	}
	var sum int64
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COALESCE(SUM(amount_cents), 0) FROM payment_charges WHERE clinic_id=$1 AND appointment_id=$2 AND status='paid'`,
		clinicID, appointmentID,
	).Scan(&sum); err != nil {
		return 0, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	return sum, nil
}

// GetChargePublicStatus returns minimal non-PII status info for the checkout return page.
func (s Store) GetChargePublicStatus(ctx context.Context, chargeID int64) (PublicChargeStatus, error) {
	const op = "payments.public_status"
	var out PublicChargeStatus
	var paidAt sql.NullTime
	err := s.db.QueryRowContext(
		ctx,
		`SELECT p.id, c.name, p.provider, p.status, p.amount_cents, p.capture_method, p.pix_emv, p.paid_at
		 FROM payment_charges p
		 JOIN clinics c ON c.id = p.clinic_id
		 WHERE p.id=$1`,
		chargeID,
	).Scan(&out.ID, &out.ClinicName, &out.Provider, &out.Status, &out.AmountCents, &out.CaptureMethod, &out.PixEMV, &paidAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PublicChargeStatus{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return PublicChargeStatus{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if paidAt.Valid {
		out.PaidAt = paidAt.Time
	}
	return out, nil
}

// GetChargeByOrderNSU looks up a charge by order_nsu (used exclusively by the local fake checkout simulator).
func (s Store) GetChargeByOrderNSU(ctx context.Context, orderNSU string) (Charge, string, error) {
	const op = "payments.get_by_order_nsu"
	var c Charge
	var paidAt, lastChecked sql.NullTime
	var clinicName string
	err := s.db.QueryRowContext(
		ctx,
		`SELECT p.id, p.clinic_id, COALESCE(p.sale_id, 0), COALESCE(p.installment_id, 0), COALESCE(p.appointment_id, 0),
		        p.provider, p.order_nsu, p.description, p.amount_cents, p.status, p.checkout_url, p.provider_slug,
		        p.provider_transaction_nsu, p.capture_method, COALESCE(p.billing_payment_id, 0), p.expires_at,
		        p.paid_at, p.last_checked_at, p.created_at, p.updated_at, c.name
		 FROM payment_charges p
		 JOIN clinics c ON c.id = p.clinic_id
		 WHERE p.order_nsu=$1`,
		strings.TrimSpace(orderNSU),
	).Scan(
		&c.ID, &c.ClinicID, &c.SaleID, &c.InstallmentID, &c.AppointmentID,
		&c.Provider, &c.OrderNSU, &c.Description, &c.AmountCents, &c.Status, &c.CheckoutURL,
		&c.ProviderSlug, &c.ProviderTransactionNSU, &c.CaptureMethod, &c.BillingPaymentID,
		&c.ExpiresAt, &paidAt, &lastChecked, &c.CreatedAt, &c.UpdatedAt, &clinicName,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Charge{}, "", fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return Charge{}, "", fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if paidAt.Valid {
		c.PaidAt = paidAt.Time
	}
	if lastChecked.Valid {
		c.LastCheckedAt = lastChecked.Time
	}
	return c, clinicName, nil
}

// CancelCharge cancels a pending payment link locally so a new charge can be issued.
func (s Store) CancelCharge(ctx context.Context, clinicID, actorID, chargeID int64) (Charge, error) {
	const op = "payments.cancel_charge"
	now := s.now().UTC()
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE payment_charges SET status='cancelled', updated_at=$3 WHERE clinic_id=$1 AND id=$2 AND status='pending'`,
		clinicID, chargeID, now,
	)
	if err != nil {
		return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if affected == 0 {
		return Charge{}, fault.New(fault.CodeInvalidTransition, op, 409, nil)
	}
	var actor sql.NullInt64
	if actorID > 0 {
		actor = sql.NullInt64{Int64: actorID, Valid: true}
	}
	_, _ = s.db.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1,$2,'payment_charge.cancelled','payment_charge',$3)`,
		clinicID, actor, chargeID,
	)
	return s.getChargeByID(ctx, chargeID, clinicID)
}

// VerifyAndSettle validates the webhook token (when requireToken is true), checks payment status
// authoritatively with the provider gateway, and settles the installment or appointment deposit idempotently.
func (s Store) VerifyAndSettle(ctx context.Context, chargeID int64, rawToken string, requireToken bool, clinicIDFilter int64, txNSU, slug string) (Charge, error) {
	const op = "payments.verify_and_settle"
	var tokenHash []byte
	var charge Charge
	var paidAt, lastChecked sql.NullTime
	err := s.db.QueryRowContext(
		ctx,
		`SELECT `+chargeColumns+`, webhook_token_hash FROM payment_charges WHERE id=$1`,
		chargeID,
	).Scan(
		&charge.ID, &charge.ClinicID, &charge.SaleID, &charge.InstallmentID, &charge.AppointmentID,
		&charge.Provider, &charge.OrderNSU, &charge.Description, &charge.AmountCents, &charge.Status, &charge.CheckoutURL, &charge.PixEMV,
		&charge.ProviderSlug, &charge.ProviderTransactionNSU, &charge.CaptureMethod, &charge.BillingPaymentID,
		&charge.ExpiresAt, &paidAt, &lastChecked, &charge.CreatedAt, &charge.UpdatedAt, &tokenHash,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Charge{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if err != nil {
		return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	if paidAt.Valid {
		charge.PaidAt = paidAt.Time
	}
	if lastChecked.Valid {
		charge.LastCheckedAt = lastChecked.Time
	}

	if clinicIDFilter > 0 && charge.ClinicID != clinicIDFilter {
		return Charge{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
	}
	if requireToken {
		candidate := hashToken(rawToken)
		if len(tokenHash) != len(candidate) || subtle.ConstantTimeCompare(candidate, tokenHash) != 1 {
			return Charge{}, fault.New(fault.CodeResourceNotFound, op, 404, nil)
		}
	}

	// Already finalized — return idempotently without re-calling provider.
	if charge.Status == StatusPaid || charge.Status == StatusConflict {
		return charge, nil
	}

	creds, err := s.loadActiveCredentials(ctx, charge.ClinicID, charge.Provider)
	if err != nil {
		return Charge{}, err
	}
	gw, err := s.resolveGateway(charge.Provider)
	if err != nil {
		return Charge{}, err
	}

	checkSlug := strings.TrimSpace(slug)
	if checkSlug == "" {
		checkSlug = charge.ProviderSlug
	}
	checkTxNSU := strings.TrimSpace(txNSU)
	if checkTxNSU == "" {
		checkTxNSU = charge.ProviderTransactionNSU
	}

	res, err := gw.CheckPayment(ctx, CheckPaymentInput{
		Handle:         creds.handle,
		APIKey:         creds.apiKey,
		Sandbox:        creds.sandbox,
		OrderNSU:       charge.OrderNSU,
		TransactionNSU: checkTxNSU,
		Slug:           checkSlug,
	})
	if err != nil {
		return Charge{}, err
	}

	now := s.now().UTC()
	if !res.Paid {
		_, _ = s.db.ExecContext(
			ctx,
			`UPDATE payment_charges SET last_checked_at=$2, updated_at=$2 WHERE id=$1`,
			charge.ID, now,
		)
		charge.LastCheckedAt = now
		return charge, nil
	}

	method := strings.TrimSpace(res.CaptureMethod)
	if method != MethodCreditCard {
		method = MethodPix
	}
	dedupKey := charge.OrderNSU
	if checkTxNSU != "" {
		dedupKey = charge.OrderNSU + ":" + checkTxNSU
	}

	// Record deduplicated webhook/verification event first (never fail settlement on duplicate delivery).
	_, _ = s.db.ExecContext(
		ctx,
		`INSERT INTO payment_webhook_events(clinic_id, charge_id, provider, dedup_key, verified_paid, processed_at)
		 VALUES($1,$2,$3,$4,true,$5)
		 ON CONFLICT (provider, dedup_key) DO NOTHING`,
		charge.ClinicID, charge.ID, charge.Provider, dedupKey, now,
	)

	if charge.InstallmentID > 0 {
		return s.settleInstallmentCharge(ctx, charge, method, checkTxNSU, checkSlug, now)
	}
	return s.settleAppointmentDeposit(ctx, charge, method, checkTxNSU, checkSlug, now)
}

func (s Store) settleInstallmentCharge(ctx context.Context, charge Charge, method, txNSU, slug string, now time.Time) (Charge, error) {
	const op = "payments.settle_installment"
	payID, err := s.billing.RecordPayment(
		ctx,
		charge.ClinicID,
		0, // system settlement
		charge.InstallmentID,
		charge.AmountCents,
		method,
		now,
		"charge:"+strconv.FormatInt(charge.ID, 10),
	)
	if err != nil {
		var fe *fault.Error
		if errors.As(err, &fe) && fe.Code == fault.CodePaymentExceedsBalance {
			// Installment was manually settled before webhook arrived; mark conflict for operator review.
			if _, uerr := s.db.ExecContext(
				ctx,
				`UPDATE payment_charges
				 SET status='conflict', capture_method=$2, provider_transaction_nsu=$3, provider_slug=$4,
				     paid_at=COALESCE(paid_at, $5), last_checked_at=$5, updated_at=$5
				 WHERE id=$1 AND status NOT IN ('paid', 'conflict')`,
				charge.ID, method, txNSU, slug, now,
			); uerr != nil {
				return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, uerr)
			}
			_, _ = s.db.ExecContext(
				ctx,
				`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
				 VALUES($1, NULL, 'payment_charge.conflict', 'payment_charge', $2)`,
				charge.ClinicID, charge.ID,
			)
			return s.getChargeByID(ctx, charge.ID, charge.ClinicID)
		}
		return Charge{}, err
	}

	if _, err := s.db.ExecContext(
		ctx,
		`UPDATE payment_charges
		 SET status='paid', capture_method=$2, billing_payment_id=$3, provider_transaction_nsu=$4,
		     provider_slug=$5, paid_at=COALESCE(paid_at, $6), last_checked_at=$6, updated_at=$6
		 WHERE id=$1 AND status <> 'paid'`,
		charge.ID, method, payID, txNSU, slug, now,
	); err != nil {
		return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	_, _ = s.db.ExecContext(
		ctx,
		`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
		 VALUES($1, NULL, 'payment_charge.paid', 'payment_charge', $2)`,
		charge.ClinicID, charge.ID,
	)
	return s.getChargeByID(ctx, charge.ID, charge.ClinicID)
}

func (s Store) settleAppointmentDeposit(ctx context.Context, charge Charge, method, txNSU, slug string, now time.Time) (Charge, error) {
	const op = "payments.settle_deposit"
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE payment_charges
		 SET status='paid', capture_method=$2, provider_transaction_nsu=$3, provider_slug=$4,
		     paid_at=COALESCE(paid_at, $5), last_checked_at=$5, updated_at=$5
		 WHERE id=$1 AND status <> 'paid'`,
		charge.ID, method, txNSU, slug, now,
	)
	if err != nil {
		return Charge{}, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	affected, _ := res.RowsAffected()
	if affected > 0 {
		_, _ = s.db.ExecContext(
			ctx,
			`INSERT INTO audit_events(clinic_id, actor_account_id, action, resource_type, resource_id)
			 VALUES($1, NULL, 'payment_charge.deposit_paid', 'payment_charge', $2)`,
			charge.ClinicID, charge.ID,
		)
		// Auto-confirm scheduled appointments once deposit is verified.
		if err := s.appointments.Transition(ctx, charge.ClinicID, 0, charge.AppointmentID, appointments.StatusConfirmed, "Sinal confirmado via pagamento online"); err != nil {
			var fe *fault.Error
			if !errors.As(err, &fe) || fe.Code != fault.CodeInvalidTransition {
				// Leave deposit paid; do not revert confirmed payment.
				_ = err
			}
		}
	}
	return s.getChargeByID(ctx, charge.ID, charge.ClinicID)
}

// ReconcilePendingBatch expires overdue pending links and re-checks aging pending charges.
func (s Store) ReconcilePendingBatch(ctx context.Context, batchLimit int, minAge time.Duration) (int, error) {
	const op = "payments.reconcile_pending"
	if batchLimit <= 0 {
		batchLimit = 10
	}
	if minAge <= 0 {
		minAge = 2 * time.Minute
	}
	now := s.now().UTC()
	processed := 0

	if res, err := s.db.ExecContext(
		ctx,
		`UPDATE payment_charges SET status='expired', updated_at=$1 WHERE status='pending' AND expires_at < $1`,
		now,
	); err == nil {
		if n, rerr := res.RowsAffected(); rerr == nil {
			processed += int(n)
		}
	} else {
		return processed, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	cutoff := now.Add(-minAge)
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id FROM payment_charges
		 WHERE status='pending' AND provider<>'pix_static' AND created_at <= $1 AND (last_checked_at IS NULL OR last_checked_at <= $1)
		 ORDER BY COALESCE(last_checked_at, created_at) ASC, id ASC
		 LIMIT $2`,
		cutoff, batchLimit,
	)
	if err != nil {
		return processed, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return processed, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return processed, fault.New(fault.CodeDatabaseQueryFailed, op, 503, err)
	}

	for _, id := range ids {
		if _, err := s.VerifyAndSettle(ctx, id, "", false, 0, "", ""); err != nil {
			continue
		}
		processed++
	}
	return processed, nil
}
