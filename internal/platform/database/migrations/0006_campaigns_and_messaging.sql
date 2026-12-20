CREATE TABLE IF NOT EXISTS message_templates (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    title text NOT NULL CHECK (btrim(title) <> ''),
    channel text NOT NULL CHECK (channel IN ('whatsapp', 'email')),
    purpose text NOT NULL DEFAULT '',
    body text NOT NULL CHECK (char_length(body) <= 2000),
    version int NOT NULL DEFAULT 1 CHECK (version > 0),
    active boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id)
);

CREATE INDEX IF NOT EXISTS message_templates_clinic_channel_idx
    ON message_templates (clinic_id, channel, active, id);

CREATE TABLE IF NOT EXISTS campaigns (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    name text NOT NULL CHECK (btrim(name) <> ''),
    objective text NOT NULL CHECK (objective IN ('recover_clients', 'fill_slots', 'repurchase')),
    status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'scheduled', 'active', 'paused', 'ended')),
    starts_on date NOT NULL,
    ends_on date NOT NULL CHECK (ends_on >= starts_on),
    recurrence text NOT NULL DEFAULT 'once' CHECK (recurrence IN ('once', 'monthly', 'yearly')),
    recurrence_day int CHECK (recurrence_day IS NULL OR (recurrence_day >= 1 AND recurrence_day <= 31)),
    series_ends_on date,
    inactive_days int NOT NULL DEFAULT 60 CHECK (inactive_days >= 0),
    include_never_visited boolean NOT NULL DEFAULT false,
    owner_professional_id bigint,
    channel text NOT NULL DEFAULT 'whatsapp' CHECK (channel IN ('whatsapp', 'email')),
    template_id bigint,
    contact_window_start text NOT NULL DEFAULT '',
    contact_window_end text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    CHECK (series_ends_on IS NULL OR series_ends_on >= starts_on),
    FOREIGN KEY (clinic_id, owner_professional_id) REFERENCES professionals(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, template_id) REFERENCES message_templates(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS campaigns_clinic_dates_idx
    ON campaigns (clinic_id, starts_on, ends_on, id);

CREATE TABLE IF NOT EXISTS campaign_occurrences (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    campaign_id bigint NOT NULL,
    occurrence_date date NOT NULL,
    occurrence_key text NOT NULL CHECK (btrim(occurrence_key) <> ''),
    status text NOT NULL DEFAULT 'scheduled' CHECK (status IN ('scheduled', 'active', 'paused', 'ended', 'delayed')),
    eligible_snapshot int NOT NULL DEFAULT 0 CHECK (eligible_snapshot >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    UNIQUE (clinic_id, campaign_id, occurrence_key),
    FOREIGN KEY (clinic_id, campaign_id) REFERENCES campaigns(clinic_id, id) ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS campaign_tasks (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    campaign_id bigint NOT NULL,
    occurrence_id bigint NOT NULL,
    client_id bigint NOT NULL,
    channel text NOT NULL CHECK (channel IN ('whatsapp', 'email')),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'opened', 'sent', 'skipped', 'cancelled')),
    skip_reason text NOT NULL DEFAULT '',
    template_version int NOT NULL DEFAULT 0,
    opened_at timestamptz,
    opened_by bigint REFERENCES accounts(id) ON DELETE SET NULL,
    sent_at timestamptz,
    sent_by bigint REFERENCES accounts(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    UNIQUE (clinic_id, occurrence_id, client_id, channel),
    FOREIGN KEY (clinic_id, campaign_id) REFERENCES campaigns(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, occurrence_id) REFERENCES campaign_occurrences(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, client_id) REFERENCES clients(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS campaign_tasks_clinic_campaign_status_idx
    ON campaign_tasks (clinic_id, campaign_id, status, id);

CREATE TABLE IF NOT EXISTS contacts (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    client_id bigint NOT NULL,
    campaign_id bigint,
    campaign_task_id bigint,
    channel text NOT NULL CHECK (channel IN ('whatsapp', 'email')),
    event_kind text NOT NULL CHECK (event_kind IN ('whatsapp_opened', 'whatsapp_sent', 'email_queued', 'email_accepted', 'email_failed')),
    actor_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    template_id bigint,
    template_version int NOT NULL DEFAULT 0,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    FOREIGN KEY (clinic_id, client_id) REFERENCES clients(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, campaign_id) REFERENCES campaigns(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, campaign_task_id) REFERENCES campaign_tasks(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, template_id) REFERENCES message_templates(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS contacts_clinic_client_time_idx
    ON contacts (clinic_id, client_id, occurred_at DESC);

ALTER TABLE appointments
    ADD CONSTRAINT appointments_clinic_campaign_fk
    FOREIGN KEY (clinic_id, source_campaign_id) REFERENCES campaigns(clinic_id, id) ON DELETE RESTRICT;

ALTER TABLE sales
    ADD CONSTRAINT sales_clinic_campaign_fk
    FOREIGN KEY (clinic_id, source_campaign_id) REFERENCES campaigns(clinic_id, id) ON DELETE RESTRICT;
