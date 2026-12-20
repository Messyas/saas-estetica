-- Stage B (INTERACOES.md §7): Persist resumable client cursor per campaign occurrence.
ALTER TABLE campaign_occurrences
    ADD COLUMN IF NOT EXISTS last_client_id bigint NOT NULL DEFAULT 0 CHECK (last_client_id >= 0);
