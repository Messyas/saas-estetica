-- Online payment provider configurations and checkout charge records (InfinitePay + local fake).

CREATE TABLE IF NOT EXISTS clinic_payment_providers (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    provider text NOT NULL CHECK (provider IN ('infinitepay', 'fake')),
    active boolean NOT NULL DEFAULT true,
    account_handle text NOT NULL CHECK (btrim(account_handle) <> ''),
    secret_ciphertext bytea NOT NULL,
    secret_hint text NOT NULL DEFAULT '',
    allowed_methods text[] NOT NULL DEFAULT ARRAY['pix', 'credit_card']::text[],
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, provider),
    CHECK (allowed_methods <@ ARRAY['pix', 'credit_card']::text[] AND cardinality(allowed_methods) >= 1)
);

CREATE TABLE IF NOT EXISTS payment_charges (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    sale_id bigint,
    installment_id bigint,
    appointment_id bigint,
    provider text NOT NULL CHECK (provider IN ('infinitepay', 'fake')),
    order_nsu text NOT NULL CHECK (btrim(order_nsu) <> ''),
    description text NOT NULL CHECK (btrim(description) <> ''),
    amount_cents bigint NOT NULL CHECK (amount_cents > 0),
    status text NOT NULL CHECK (status IN ('pending', 'paid', 'expired', 'cancelled', 'conflict', 'failed')),
    checkout_url text NOT NULL DEFAULT '',
    provider_slug text NOT NULL DEFAULT '',
    provider_transaction_nsu text NOT NULL DEFAULT '',
    capture_method text NOT NULL DEFAULT '' CHECK (capture_method IN ('', 'pix', 'credit_card')),
    webhook_token_hash bytea NOT NULL,
    billing_payment_id bigint,
    idempotency_key text NOT NULL DEFAULT '',
    request_hash text NOT NULL DEFAULT '',
    actor_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    expires_at timestamptz NOT NULL,
    paid_at timestamptz,
    last_checked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, order_nsu),
    CHECK (
        (installment_id IS NOT NULL AND sale_id IS NOT NULL AND appointment_id IS NULL)
        OR (appointment_id IS NOT NULL AND installment_id IS NULL AND sale_id IS NULL)
    ),
    FOREIGN KEY (clinic_id, sale_id) REFERENCES sales(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, installment_id) REFERENCES installments(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, appointment_id) REFERENCES appointments(clinic_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS payment_charges_clinic_idempotency_idx
    ON payment_charges (clinic_id, idempotency_key)
    WHERE idempotency_key <> '';

CREATE UNIQUE INDEX IF NOT EXISTS payment_charges_active_installment_idx
    ON payment_charges (clinic_id, installment_id)
    WHERE installment_id IS NOT NULL AND status = 'pending';

CREATE UNIQUE INDEX IF NOT EXISTS payment_charges_active_appointment_idx
    ON payment_charges (clinic_id, appointment_id)
    WHERE appointment_id IS NOT NULL AND status = 'pending';

CREATE INDEX IF NOT EXISTS payment_charges_pending_reconcile_idx
    ON payment_charges (status, last_checked_at, id)
    WHERE status = 'pending';

CREATE TABLE IF NOT EXISTS payment_webhook_events (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    charge_id bigint NOT NULL REFERENCES payment_charges(id) ON DELETE RESTRICT,
    provider text NOT NULL CHECK (provider IN ('infinitepay', 'fake')),
    dedup_key text NOT NULL CHECK (btrim(dedup_key) <> ''),
    verified_paid boolean NOT NULL,
    processed_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (provider, dedup_key)
);

