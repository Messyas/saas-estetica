CREATE TABLE IF NOT EXISTS professionals (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    member_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    name text NOT NULL CHECK (btrim(name) <> ''),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id)
);

CREATE INDEX IF NOT EXISTS professionals_clinic_active_idx ON professionals (clinic_id, active, id DESC);

CREATE TABLE IF NOT EXISTS catalog_items (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    kind text NOT NULL CHECK (kind IN ('service', 'product', 'package')),
    name text NOT NULL CHECK (btrim(name) <> ''),
    price_cents bigint NOT NULL CHECK (price_cents >= 0),
    duration_minutes int NOT NULL DEFAULT 0 CHECK (duration_minutes >= 0),
    session_count int NOT NULL DEFAULT 0 CHECK (session_count >= 0),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    CHECK (kind <> 'service' OR duration_minutes > 0),
    CHECK (kind <> 'package' OR session_count > 0)
);

CREATE INDEX IF NOT EXISTS catalog_items_clinic_kind_idx ON catalog_items (clinic_id, kind, active, id DESC);

CREATE TABLE IF NOT EXISTS clients (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    name text NOT NULL CHECK (btrim(name) <> ''),
    phone_e164 text NOT NULL DEFAULT '',
    email text NOT NULL DEFAULT '',
    preferred_channel text NOT NULL DEFAULT 'whatsapp' CHECK (preferred_channel IN ('whatsapp', 'email', 'none')),
    marketing_consent boolean NOT NULL DEFAULT false,
    marketing_opt_out boolean NOT NULL DEFAULT false,
    owner_professional_id bigint,
    return_due_on date,
    notes text NOT NULL DEFAULT '',
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    FOREIGN KEY (clinic_id, owner_professional_id) REFERENCES professionals(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS clients_clinic_created_id_idx ON clients (clinic_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS clients_clinic_name_id_idx ON clients (clinic_id, name ASC, id ASC);
CREATE INDEX IF NOT EXISTS clients_clinic_phone_idx ON clients (clinic_id, phone_e164) WHERE phone_e164 <> '';
CREATE INDEX IF NOT EXISTS clients_clinic_email_idx ON clients (clinic_id, email) WHERE email <> '';
