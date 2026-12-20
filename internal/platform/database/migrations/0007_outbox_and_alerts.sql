CREATE TABLE IF NOT EXISTS notification_rules (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    trigger_kind text NOT NULL CHECK (trigger_kind IN ('appointment_confirm', 'appointment_reminder', 'appointment_change', 'appointment_cancel', 'daily_summary', 'campaign_email')),
    lead_minutes int NOT NULL DEFAULT 1440 CHECK (lead_minutes >= 0 AND lead_minutes <= 43200),
    template_id bigint,
    enabled boolean NOT NULL DEFAULT false,
    daily_quota int NOT NULL DEFAULT 100 CHECK (daily_quota >= 0 AND daily_quota <= 10000),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, trigger_kind),
    FOREIGN KEY (clinic_id, template_id) REFERENCES message_templates(clinic_id, id) ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS email_outbox (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    idempotency_key text NOT NULL CHECK (btrim(idempotency_key) <> ''),
    recipient_email text NOT NULL DEFAULT '',
    recipient_kind text NOT NULL CHECK (recipient_kind IN ('client', 'professional')),
    subject text NOT NULL CHECK (btrim(subject) <> ''),
    body text NOT NULL,
    entity_type text NOT NULL DEFAULT '',
    entity_id bigint NOT NULL DEFAULT 0,
    entity_version int NOT NULL DEFAULT 1,
    campaign_id bigint,
    campaign_task_id bigint,
    status text NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'accepted', 'failed', 'cancelled', 'unknown')),
    attempts int NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts int NOT NULL DEFAULT 3 CHECK (max_attempts >= 1 AND max_attempts <= 10),
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    last_error_code text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, idempotency_key),
    FOREIGN KEY (clinic_id, campaign_id) REFERENCES campaigns(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, campaign_task_id) REFERENCES campaign_tasks(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS email_outbox_status_next_lease_idx
    ON email_outbox (status, next_attempt_at, lease_until);

CREATE TABLE IF NOT EXISTS alerts (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    rule_key text NOT NULL CHECK (btrim(rule_key) <> ''),
    occurrence_key text NOT NULL CHECK (btrim(occurrence_key) <> ''),
    entity_type text NOT NULL CHECK (btrim(entity_type) <> ''),
    entity_id bigint NOT NULL DEFAULT 0,
    owner_professional_id bigint,
    reason text NOT NULL CHECK (btrim(reason) <> ''),
    due_at timestamptz,
    status text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'snoozed', 'resolved')),
    snoozed_until timestamptz,
    resolved_at timestamptz,
    resolved_reason text NOT NULL DEFAULT '',
    read_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, rule_key, occurrence_key),
    FOREIGN KEY (clinic_id, owner_professional_id) REFERENCES professionals(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS alerts_clinic_status_due_id_idx
    ON alerts (clinic_id, status, due_at, id);

ALTER TABLE appointments
    ADD COLUMN IF NOT EXISTS version int NOT NULL DEFAULT 1;
