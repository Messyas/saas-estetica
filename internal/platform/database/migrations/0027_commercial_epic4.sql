CREATE TABLE IF NOT EXISTS proposals (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    client_id bigint NOT NULL,
    professional_id bigint NOT NULL,
    title text NOT NULL CHECK (btrim(title) <> ''),
    notes text NOT NULL DEFAULT '',
    public_token text NOT NULL UNIQUE CHECK (char_length(public_token) = 64),
    status text NOT NULL DEFAULT 'sent' CHECK (status IN ('sent', 'approved', 'converted', 'cancelled')),
    gross_cents bigint NOT NULL CHECK (gross_cents >= 0),
    discount_cents bigint NOT NULL DEFAULT 0 CHECK (discount_cents >= 0 AND discount_cents <= gross_cents),
    net_cents bigint NOT NULL CHECK (net_cents = gross_cents - discount_cents),
    installments int NOT NULL DEFAULT 1 CHECK (installments >= 1 AND installments <= 24),
    valid_until date,
    approved_at timestamptz,
    approved_by_name text NOT NULL DEFAULT '',
    converted_sale_id bigint,
    created_by_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    FOREIGN KEY (clinic_id, client_id) REFERENCES clients(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, professional_id) REFERENCES professionals(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, converted_sale_id) REFERENCES sales(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS proposals_clinic_created_idx
    ON proposals (clinic_id, created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS proposal_items (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    proposal_id bigint NOT NULL,
    catalog_item_id bigint NOT NULL,
    item_kind text NOT NULL CHECK (item_kind IN ('service', 'product', 'package')),
    item_name text NOT NULL CHECK (btrim(item_name) <> ''),
    quantity int NOT NULL CHECK (quantity > 0),
    unit_price_cents bigint NOT NULL CHECK (unit_price_cents >= 0),
    line_total_cents bigint NOT NULL CHECK (line_total_cents = quantity * unit_price_cents),
    FOREIGN KEY (clinic_id, proposal_id) REFERENCES proposals(clinic_id, id) ON DELETE CASCADE,
    FOREIGN KEY (clinic_id, catalog_item_id) REFERENCES catalog_items(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS proposal_items_clinic_proposal_idx
    ON proposal_items (clinic_id, proposal_id, id);

CREATE TABLE IF NOT EXISTS commission_rules (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    professional_id bigint NOT NULL,
    catalog_item_id bigint,
    calc_mode text NOT NULL CHECK (calc_mode IN ('percent', 'fixed')),
    basis text NOT NULL CHECK (basis IN ('accrual', 'received')),
    rate_bps int NOT NULL DEFAULT 0 CHECK (rate_bps >= 0 AND rate_bps <= 10000),
    fixed_cents bigint NOT NULL DEFAULT 0 CHECK (fixed_cents >= 0),
    active boolean NOT NULL DEFAULT true,
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    FOREIGN KEY (clinic_id, professional_id) REFERENCES professionals(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, catalog_item_id) REFERENCES catalog_items(clinic_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS commission_rules_default_idx
    ON commission_rules (clinic_id, professional_id)
    WHERE catalog_item_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS commission_rules_item_idx
    ON commission_rules (clinic_id, professional_id, catalog_item_id)
    WHERE catalog_item_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS commission_closings (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    month text NOT NULL CHECK (month ~ '^[0-9]{4}-[0-9]{2}$'),
    status text NOT NULL DEFAULT 'closed' CHECK (status IN ('closed', 'paid')),
    total_base_cents bigint NOT NULL DEFAULT 0,
    total_adjustment_cents bigint NOT NULL DEFAULT 0,
    total_commission_cents bigint NOT NULL DEFAULT 0,
    closed_by_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    closed_at timestamptz NOT NULL DEFAULT now(),
    paid_at timestamptz,
    UNIQUE (clinic_id, id),
    UNIQUE (clinic_id, month)
);

CREATE TABLE IF NOT EXISTS commission_closing_lines (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    closing_id bigint NOT NULL,
    professional_id bigint NOT NULL,
    professional_name text NOT NULL CHECK (btrim(professional_name) <> ''),
    basis text NOT NULL CHECK (basis IN ('accrual', 'received')),
    gross_base_cents bigint NOT NULL DEFAULT 0,
    adjustment_cents bigint NOT NULL DEFAULT 0,
    net_base_cents bigint NOT NULL DEFAULT 0,
    commission_cents bigint NOT NULL DEFAULT 0,
    sales_count int NOT NULL DEFAULT 0 CHECK (sales_count >= 0),
    FOREIGN KEY (clinic_id, closing_id) REFERENCES commission_closings(clinic_id, id) ON DELETE CASCADE,
    FOREIGN KEY (clinic_id, professional_id) REFERENCES professionals(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS commission_closing_lines_closing_idx
    ON commission_closing_lines (clinic_id, closing_id, professional_name ASC, id ASC);

CREATE TABLE IF NOT EXISTS supply_items (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    name text NOT NULL CHECK (btrim(name) <> ''),
    unit text NOT NULL CHECK (btrim(unit) <> ''),
    min_quantity int NOT NULL DEFAULT 0 CHECK (min_quantity >= 0),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id)
);

CREATE INDEX IF NOT EXISTS supply_items_clinic_active_name_idx
    ON supply_items (clinic_id, active, name ASC, id ASC);

CREATE TABLE IF NOT EXISTS supply_lots (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    supply_id bigint NOT NULL,
    lot_code text NOT NULL CHECK (btrim(lot_code) <> ''),
    expires_on date,
    initial_quantity int NOT NULL CHECK (initial_quantity > 0),
    remaining_quantity int NOT NULL CHECK (remaining_quantity >= 0 AND remaining_quantity <= initial_quantity),
    unit_cost_cents bigint NOT NULL DEFAULT 0 CHECK (unit_cost_cents >= 0),
    received_at timestamptz NOT NULL DEFAULT now(),
    notes text NOT NULL DEFAULT '',
    UNIQUE (clinic_id, id),
    UNIQUE (clinic_id, supply_id, lot_code),
    FOREIGN KEY (clinic_id, supply_id) REFERENCES supply_items(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS supply_lots_clinic_supply_expiry_idx
    ON supply_lots (clinic_id, supply_id, expires_on ASC NULLS LAST, id ASC);

CREATE TABLE IF NOT EXISTS supply_movements (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    supply_id bigint NOT NULL,
    lot_id bigint NOT NULL,
    appointment_id bigint,
    kind text NOT NULL CHECK (kind IN ('in', 'consume', 'loss', 'adjust')),
    quantity_delta int NOT NULL CHECK (quantity_delta <> 0),
    reason text NOT NULL DEFAULT '',
    idempotency_key text NOT NULL DEFAULT '',
    actor_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (clinic_id, supply_id) REFERENCES supply_items(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, lot_id) REFERENCES supply_lots(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, appointment_id) REFERENCES appointments(clinic_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS supply_movements_clinic_idempotency_idx
    ON supply_movements (clinic_id, idempotency_key)
    WHERE idempotency_key <> '';

CREATE INDEX IF NOT EXISTS supply_movements_clinic_appt_idx
    ON supply_movements (clinic_id, appointment_id, id DESC)
    WHERE appointment_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS supply_movements_clinic_supply_created_idx
    ON supply_movements (clinic_id, supply_id, created_at DESC, id DESC);

