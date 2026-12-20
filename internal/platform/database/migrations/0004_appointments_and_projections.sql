CREATE TABLE IF NOT EXISTS appointments (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    client_id bigint NOT NULL,
    professional_id bigint NOT NULL,
    service_id bigint NOT NULL,
    previous_id bigint,
    source_campaign_id bigint,
    start_at timestamptz NOT NULL,
    end_at timestamptz NOT NULL,
    status text NOT NULL DEFAULT 'scheduled' CHECK (status IN ('scheduled', 'confirmed', 'waiting', 'in_progress', 'completed', 'cancelled', 'no_show', 'rescheduled')),
    came_at timestamptz,
    notes text NOT NULL DEFAULT '',
    idempotency_key text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, id),
    CHECK (end_at > start_at),
    FOREIGN KEY (clinic_id, client_id) REFERENCES clients(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, professional_id) REFERENCES professionals(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, service_id) REFERENCES catalog_items(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, previous_id) REFERENCES appointments(clinic_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX IF NOT EXISTS appointments_clinic_idempotency_idx
    ON appointments (clinic_id, idempotency_key)
    WHERE idempotency_key <> '';
CREATE INDEX IF NOT EXISTS appointments_clinic_start_id_idx
    ON appointments (clinic_id, start_at, id);
CREATE INDEX IF NOT EXISTS appointments_clinic_prof_range_idx
    ON appointments (clinic_id, professional_id, start_at, end_at);

CREATE TABLE IF NOT EXISTS appointment_events (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL,
    appointment_id bigint NOT NULL,
    actor_account_id bigint REFERENCES accounts(id) ON DELETE SET NULL,
    from_status text NOT NULL DEFAULT '',
    to_status text NOT NULL,
    note text NOT NULL DEFAULT '',
    occurred_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (clinic_id, appointment_id) REFERENCES appointments(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS appointment_events_clinic_appt_idx
    ON appointment_events (clinic_id, appointment_id, occurred_at ASC, id ASC);

CREATE TABLE IF NOT EXISTS dashboard_dirty (
    projection_kind text NOT NULL,
    scope_key text NOT NULL,
    bucket_key text NOT NULL,
    generation bigint NOT NULL DEFAULT 1,
    requested_at timestamptz NOT NULL DEFAULT now(),
    lease_until timestamptz,
    attempts int NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    error_code text NOT NULL DEFAULT '',
    PRIMARY KEY (projection_kind, scope_key, bucket_key)
);

CREATE INDEX IF NOT EXISTS dashboard_dirty_poll_idx
    ON dashboard_dirty (next_attempt_at, lease_until);

CREATE TABLE IF NOT EXISTS dashboard_refresh_state (
    projection_kind text NOT NULL,
    scope_key text NOT NULL,
    bucket_key text NOT NULL,
    published_generation bigint NOT NULL DEFAULT 0,
    source_as_of timestamptz NOT NULL DEFAULT now(),
    refreshed_at timestamptz NOT NULL DEFAULT now(),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'ready', 'stale', 'error')),
    PRIMARY KEY (projection_kind, scope_key, bucket_key)
);

CREATE TABLE IF NOT EXISTS dashboard_clinic_daily (
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE CASCADE,
    local_date date NOT NULL,
    appointments_scheduled int NOT NULL DEFAULT 0,
    appointments_attended int NOT NULL DEFAULT 0,
    appointments_completed int NOT NULL DEFAULT 0,
    appointments_no_show int NOT NULL DEFAULT 0,
    appointments_cancelled int NOT NULL DEFAULT 0,
    sales_count int NOT NULL DEFAULT 0,
    billed_cents bigint NOT NULL DEFAULT 0,
    received_cents bigint NOT NULL DEFAULT 0,
    refunded_cents bigint NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (clinic_id, local_date)
);

CREATE TABLE IF NOT EXISTS dashboard_clinic_monthly (
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE CASCADE,
    month_start date NOT NULL,
    appointments_scheduled int NOT NULL DEFAULT 0,
    appointments_attended int NOT NULL DEFAULT 0,
    appointments_completed int NOT NULL DEFAULT 0,
    appointments_no_show int NOT NULL DEFAULT 0,
    appointments_cancelled int NOT NULL DEFAULT 0,
    sales_count int NOT NULL DEFAULT 0,
    distinct_buyers int NOT NULL DEFAULT 0,
    billed_cents bigint NOT NULL DEFAULT 0,
    received_cents bigint NOT NULL DEFAULT 0,
    refunded_cents bigint NOT NULL DEFAULT 0,
    receivable_cents bigint NOT NULL DEFAULT 0,
    overdue_cents bigint NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (clinic_id, month_start)
);

CREATE TABLE IF NOT EXISTS dashboard_clinic_current (
    clinic_id bigint PRIMARY KEY REFERENCES clinics(id) ON DELETE CASCADE,
    open_alerts int NOT NULL DEFAULT 0,
    receivable_cents bigint NOT NULL DEFAULT 0,
    overdue_cents bigint NOT NULL DEFAULT 0,
    as_of timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS dashboard_admin_period (
    period_kind text NOT NULL,
    period_start date NOT NULL,
    dimension_key text NOT NULL DEFAULT 'all',
    active_clinics int NOT NULL DEFAULT 0,
    inactive_clinics int NOT NULL DEFAULT 0,
    active_members int NOT NULL DEFAULT 0,
    appointments_total int NOT NULL DEFAULT 0,
    attended_total int NOT NULL DEFAULT 0,
    completed_total int NOT NULL DEFAULT 0,
    billed_cents bigint NOT NULL DEFAULT 0,
    received_cents bigint NOT NULL DEFAULT 0,
    receivable_cents bigint NOT NULL DEFAULT 0,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (period_kind, period_start, dimension_key)
);
