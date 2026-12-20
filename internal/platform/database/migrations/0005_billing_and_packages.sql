CREATE TABLE IF NOT EXISTS sales (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    client_id bigint NOT NULL,
    professional_id bigint NOT NULL,
    appointment_id bigint,
    source_campaign_id bigint,
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'confirmed')),
    gross_cents bigint NOT NULL CHECK (gross_cents >= 0),
    discount_cents bigint NOT NULL DEFAULT 0 CHECK (discount_cents >= 0 AND discount_cents <= gross_cents),
    net_cents bigint NOT NULL CHECK (net_cents = gross_cents - discount_cents),
    currency text NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    confirmed_at timestamptz,
    idempotency_key text NOT NULL DEFAULT '',
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    FOREIGN KEY (clinic_id, client_id) REFERENCES clients(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, professional_id) REFERENCES professionals(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, appointment_id) REFERENCES appointments(clinic_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS sales_clinic_idempotency_idx
    ON sales (clinic_id, idempotency_key)
    WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS sales_clinic_confirmed_id_idx
    ON sales (clinic_id, confirmed_at DESC, id DESC)
    WHERE status = 'confirmed';

CREATE TABLE IF NOT EXISTS sale_items (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    sale_id bigint NOT NULL,
    catalog_item_id bigint NOT NULL,
    item_kind text NOT NULL CHECK (item_kind IN ('service', 'product', 'package')),
    item_name text NOT NULL CHECK (btrim(item_name) <> ''),
    quantity int NOT NULL CHECK (quantity > 0),
    unit_price_cents bigint NOT NULL CHECK (unit_price_cents >= 0),
    session_count int NOT NULL DEFAULT 0 CHECK (session_count >= 0),
    line_total_cents bigint NOT NULL CHECK (line_total_cents = quantity * unit_price_cents),
    FOREIGN KEY (clinic_id, sale_id) REFERENCES sales(clinic_id, id) ON DELETE CASCADE,
    FOREIGN KEY (clinic_id, catalog_item_id) REFERENCES catalog_items(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS sale_items_clinic_sale_idx ON sale_items (clinic_id, sale_id, id);

CREATE TABLE IF NOT EXISTS installments (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    sale_id bigint NOT NULL,
    sequence_no int NOT NULL CHECK (sequence_no > 0),
    due_on date NOT NULL,
    amount_cents bigint NOT NULL CHECK (amount_cents > 0),
    paid_cents bigint NOT NULL DEFAULT 0 CHECK (paid_cents >= 0),
    cancelled_cents bigint NOT NULL DEFAULT 0 CHECK (cancelled_cents >= 0),
    CHECK (paid_cents + cancelled_cents <= amount_cents),
    UNIQUE (clinic_id, id),
    UNIQUE (clinic_id, sale_id, sequence_no),
    FOREIGN KEY (clinic_id, sale_id) REFERENCES sales(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS installments_clinic_due_idx ON installments (clinic_id, due_on, id);

CREATE TABLE IF NOT EXISTS payments (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    sale_id bigint NOT NULL,
    installment_id bigint NOT NULL,
    amount_cents bigint NOT NULL CHECK (amount_cents > 0),
    method text NOT NULL CHECK (method IN ('pix', 'cash', 'card', 'transfer', 'other')),
    received_at timestamptz NOT NULL,
    actor_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    idempotency_key text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (clinic_id, sale_id) REFERENCES sales(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, installment_id) REFERENCES installments(clinic_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS payments_clinic_idempotency_idx
    ON payments (clinic_id, idempotency_key)
    WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS payments_clinic_received_idx ON payments (clinic_id, received_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS financial_adjustments (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    sale_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind IN ('return', 'refund')),
    amount_cents bigint NOT NULL CHECK (amount_cents > 0),
    effective_at timestamptz NOT NULL,
    reason text NOT NULL DEFAULT '',
    actor_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    idempotency_key text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (clinic_id, sale_id) REFERENCES sales(clinic_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS financial_adjustments_clinic_idempotency_idx
    ON financial_adjustments (clinic_id, idempotency_key, kind)
    WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS financial_adjustments_clinic_effective_idx ON financial_adjustments (clinic_id, effective_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS package_entitlements (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    sale_id bigint NOT NULL,
    client_id bigint NOT NULL,
    catalog_item_id bigint NOT NULL,
    package_name text NOT NULL CHECK (btrim(package_name) <> ''),
    total_sessions int NOT NULL CHECK (total_sessions > 0),
    remaining_sessions int NOT NULL CHECK (remaining_sessions >= 0 AND remaining_sessions <= total_sessions),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    FOREIGN KEY (clinic_id, sale_id) REFERENCES sales(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, client_id) REFERENCES clients(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, catalog_item_id) REFERENCES catalog_items(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS package_entitlements_clinic_client_idx ON package_entitlements (clinic_id, client_id, id DESC);

CREATE TABLE IF NOT EXISTS package_uses (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    entitlement_id bigint NOT NULL,
    appointment_id bigint,
    actor_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    used_at timestamptz NOT NULL,
    idempotency_key text NOT NULL DEFAULT '',
    FOREIGN KEY (clinic_id, entitlement_id) REFERENCES package_entitlements(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, appointment_id) REFERENCES appointments(clinic_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS package_uses_clinic_idempotency_idx
    ON package_uses (clinic_id, idempotency_key)
    WHERE idempotency_key <> '';
