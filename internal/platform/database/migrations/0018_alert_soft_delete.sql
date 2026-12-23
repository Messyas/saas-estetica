ALTER TABLE alerts
    ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
