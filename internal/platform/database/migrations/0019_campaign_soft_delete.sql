ALTER TABLE campaigns
    ADD COLUMN IF NOT EXISTS deleted_at timestamptz;
