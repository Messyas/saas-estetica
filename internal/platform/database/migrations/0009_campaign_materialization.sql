-- P0 7.3 / 7.4: Track when a campaign occurrence has been materialized, including 0-eligible runs.
ALTER TABLE campaign_occurrences
    ADD COLUMN IF NOT EXISTS materialized_at timestamptz;
