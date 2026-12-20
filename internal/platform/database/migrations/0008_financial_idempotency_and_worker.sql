-- P0 7.1: Request payload hashes for financial idempotency conflict detection.
-- P0 7.3: Persistent worker cursor for fair multi-clinic processing.

ALTER TABLE sales
    ADD COLUMN IF NOT EXISTS request_hash text NOT NULL DEFAULT '';

ALTER TABLE payments
    ADD COLUMN IF NOT EXISTS request_hash text NOT NULL DEFAULT '';

ALTER TABLE financial_adjustments
    ADD COLUMN IF NOT EXISTS request_hash text NOT NULL DEFAULT '';

ALTER TABLE package_uses
    ADD COLUMN IF NOT EXISTS request_hash text NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS worker_cursors (
    worker_name text PRIMARY KEY,
    last_clinic_id bigint NOT NULL DEFAULT 0 CHECK (last_clinic_id >= 0),
    updated_at timestamptz NOT NULL DEFAULT now()
);
