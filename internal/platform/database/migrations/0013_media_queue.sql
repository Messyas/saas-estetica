-- Existing photos stay readable; signatures live in care_documents.
ALTER TABLE care_assets ADD COLUMN mime text NOT NULL DEFAULT 'image/jpeg'
    CHECK(mime IN ('image/jpeg','image/avif')),
    ADD COLUMN thumbnail bytea CHECK(octet_length(thumbnail) BETWEEN 1 AND 524288),
    ADD COLUMN width integer, ADD COLUMN height integer;
CREATE INDEX care_assets_history ON care_assets(clinic_id,client_id,case_id,created_at DESC,id DESC);

CREATE TABLE care_media_jobs (
    id text PRIMARY KEY, batch text NOT NULL, clinic_id bigint NOT NULL,
    client_id bigint NOT NULL, case_id text NOT NULL, author_id bigint NOT NULL,
    phase text NOT NULL CHECK(phase IN ('before','during','after')), caption text NOT NULL,
    source bytea, source_size int NOT NULL CHECK(source_size BETWEEN 1 AND 16777216),
    state text NOT NULL DEFAULT 'staged' CHECK(state IN ('staged','queued','processing','failed')),
    attempts int NOT NULL DEFAULT 0, lease text,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    due_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK((state='processing')=(lease IS NOT NULL)),
    CHECK((state='failed')=(source IS NULL)),
    FOREIGN KEY(clinic_id,client_id,case_id) REFERENCES care_cases(clinic_id,client_id,id),
    FOREIGN KEY(clinic_id,author_id) REFERENCES memberships(clinic_id,account_id)
);
CREATE INDEX care_media_due ON care_media_jobs(due_at,id) WHERE state IN ('queued','processing');
CREATE INDEX care_media_batch ON care_media_jobs(batch);
CREATE INDEX care_media_status ON care_media_jobs(clinic_id,client_id,case_id,state);
CREATE INDEX care_media_expiry ON care_media_jobs(created_at);
