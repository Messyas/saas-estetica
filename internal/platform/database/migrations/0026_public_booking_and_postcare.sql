-- BL-11 & BL-12: Public self-booking portal settings and automated post-procedure care/return tasks.

CREATE TABLE IF NOT EXISTS clinic_booking_settings (
    clinic_id bigint PRIMARY KEY REFERENCES clinics(id) ON DELETE RESTRICT,
    slug text NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{2,47}$'),
    enabled boolean NOT NULL DEFAULT false,
    work_start_min int NOT NULL DEFAULT 540 CHECK (work_start_min >= 0 AND work_start_min < 1440),
    work_end_min int NOT NULL DEFAULT 1080 CHECK (work_end_min > work_start_min AND work_end_min <= 1440),
    slot_step_min int NOT NULL DEFAULT 30 CHECK (slot_step_min IN (15, 20, 30, 45, 60)),
    work_weekdays int[] NOT NULL DEFAULT ARRAY[1,2,3,4,5,6]::int[] CHECK (work_weekdays <@ ARRAY[1,2,3,4,5,6,7]::int[] AND cardinality(work_weekdays) >= 1),
    require_deposit boolean NOT NULL DEFAULT false,
    deposit_cents bigint NOT NULL DEFAULT 0 CHECK (deposit_cents >= 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS clinic_postcare_settings (
    clinic_id bigint PRIMARY KEY REFERENCES clinics(id) ON DELETE RESTRICT,
    enabled boolean NOT NULL DEFAULT true,
    post_care_delay_hours int NOT NULL DEFAULT 2 CHECK (post_care_delay_hours >= 0 AND post_care_delay_hours <= 168),
    return_reminder_days int NOT NULL DEFAULT 15 CHECK (return_reminder_days >= 0 AND return_reminder_days <= 365),
    post_care_message text NOT NULL DEFAULT '',
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS post_procedure_tasks (
    id bigserial PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    appointment_id bigint NOT NULL,
    client_id bigint NOT NULL,
    professional_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind IN ('post_care', 'return_reminder')),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'dismissed')),
    due_at timestamptz NOT NULL,
    message text NOT NULL CHECK (btrim(message) <> ''),
    sent_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (clinic_id, appointment_id, kind),
    FOREIGN KEY (clinic_id, appointment_id) REFERENCES appointments(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, client_id) REFERENCES clients(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, professional_id) REFERENCES professionals(clinic_id, id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS post_procedure_tasks_clinic_status_due_idx
    ON post_procedure_tasks (clinic_id, status, due_at, id);

ALTER TABLE notification_rules
    DROP CONSTRAINT IF EXISTS notification_rules_trigger_kind_check;
ALTER TABLE notification_rules
    ADD CONSTRAINT notification_rules_trigger_kind_check
    CHECK (trigger_kind IN (
        'appointment_confirm',
        'appointment_reminder',
        'appointment_change',
        'appointment_cancel',
        'daily_summary',
        'campaign_email',
        'post_procedure_care',
        'return_reminder'
    ));

ALTER TABLE notification_rules
    DROP CONSTRAINT IF EXISTS notification_rules_lead_minutes_check;
ALTER TABLE notification_rules
    ADD CONSTRAINT notification_rules_lead_minutes_check
    CHECK (lead_minutes >= 0 AND lead_minutes <= 259200);

