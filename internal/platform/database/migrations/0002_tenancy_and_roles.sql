CREATE TABLE IF NOT EXISTS clinics (
    id bigserial PRIMARY KEY,
    name text NOT NULL CHECK (btrim(name) <> ''),
    timezone text NOT NULL DEFAULT 'America/Manaus',
    currency text NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS memberships (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    account_id bigint NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    role_owner boolean NOT NULL DEFAULT false,
    role_operator boolean NOT NULL DEFAULT false,
    role_finance boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, account_id),
    CHECK (role_owner OR role_operator OR role_finance)
);

CREATE INDEX IF NOT EXISTS memberships_account_active_idx ON memberships (account_id, clinic_id) WHERE active;
CREATE INDEX IF NOT EXISTS memberships_clinic_active_idx ON memberships (clinic_id, account_id) WHERE active;

CREATE TABLE IF NOT EXISTS platform_roles (
    account_id bigint PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    platform_admin boolean NOT NULL DEFAULT false,
    platform_finance_read boolean NOT NULL DEFAULT false,
    active boolean NOT NULL DEFAULT true,
    granted_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (NOT platform_finance_read OR platform_admin)
);

CREATE TABLE IF NOT EXISTS audit_events (
    id bigserial PRIMARY KEY,
    clinic_id bigint REFERENCES clinics(id) ON DELETE RESTRICT,
    actor_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    action text NOT NULL,
    resource_type text NOT NULL,
    resource_id bigint NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS audit_events_clinic_created_idx ON audit_events (clinic_id, created_at DESC, id DESC);

ALTER TABLE sessions ADD COLUMN IF NOT EXISTS clinic_id bigint REFERENCES clinics(id) ON DELETE SET NULL;

DO $$
DECLARE
    rec RECORD;
    new_clinic_id bigint;
BEGIN
    FOR rec IN
        SELECT a.id, a.clinic
        FROM accounts a
        WHERE NOT EXISTS (
            SELECT 1 FROM memberships m WHERE m.account_id = a.id
        )
        ORDER BY a.id
    LOOP
        INSERT INTO clinics (name) VALUES (rec.clinic) RETURNING id INTO new_clinic_id;
        INSERT INTO memberships (clinic_id, account_id, role_owner, role_operator, role_finance, active)
        VALUES (new_clinic_id, rec.id, true, true, true, true);
    END LOOP;
END $$;

UPDATE sessions s
SET clinic_id = (
    SELECT m.clinic_id
    FROM memberships m
    JOIN clinics c ON c.id = m.clinic_id
    WHERE m.account_id = s.account AND m.active AND c.active
    ORDER BY m.clinic_id ASC
    LIMIT 1
)
WHERE s.clinic_id IS NULL;
