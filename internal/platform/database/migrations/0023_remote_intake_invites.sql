-- BL-04: Remote pre-consultation intake links with pinned questionnaire model, signature, and SHA-256 evidence digest.

CREATE TABLE IF NOT EXISTS care_intake_invites (
    id text PRIMARY KEY,
    clinic_id bigint NOT NULL REFERENCES clinics(id) ON DELETE RESTRICT,
    client_id bigint NOT NULL,
    case_id text NOT NULL DEFAULT '',
    appointment_id bigint,
    service_id bigint NOT NULL,
    service_name text NOT NULL CHECK (btrim(service_name) <> ''),
    model_id bigint NOT NULL REFERENCES care_questionnaires(id),
    author_id bigint NOT NULL,
    term_body text NOT NULL DEFAULT '',
    secret_hash bytea UNIQUE,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'submitted', 'expired', 'cancelled')),
    expires_at timestamptz NOT NULL,
    submitted_at timestamptz,
    signer_name text NOT NULL DEFAULT '',
    ink bytea,
    answers jsonb,
    evidence_digest bytea,
    client_ip text NOT NULL DEFAULT '',
    client_ua text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((status = 'pending') = (secret_hash IS NOT NULL)),
    CHECK (status <> 'submitted' OR (submitted_at IS NOT NULL AND btrim(signer_name) <> '' AND ink IS NOT NULL AND answers IS NOT NULL AND evidence_digest IS NOT NULL)),
    FOREIGN KEY (clinic_id, client_id) REFERENCES clients(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, service_id) REFERENCES catalog_items(clinic_id, id) ON DELETE RESTRICT,
    FOREIGN KEY (clinic_id, author_id) REFERENCES memberships(clinic_id, account_id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS care_intake_invites_client_idx
    ON care_intake_invites (clinic_id, client_id, created_at DESC);

CREATE TRIGGER care_intake_invites_immutable
    BEFORE UPDATE OR DELETE ON care_intake_invites
    FOR EACH ROW
    WHEN (OLD.status = 'submitted')
    EXECUTE FUNCTION reject_care_mutation();

