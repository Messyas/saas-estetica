-- BL-05: Structured face and body map annotations linked append-only to clinical cases.

CREATE TABLE IF NOT EXISTS care_body_maps (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    clinic_id bigint NOT NULL,
    client_id bigint NOT NULL,
    case_id text NOT NULL,
    author_id bigint NOT NULL,
    template_kind text NOT NULL CHECK (template_kind IN ('face', 'body_front', 'body_back')),
    markers jsonb NOT NULL CHECK (jsonb_typeof(markers) = 'array'),
    notes text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (clinic_id, client_id, case_id) REFERENCES care_cases(clinic_id, client_id, id),
    FOREIGN KEY (clinic_id, author_id) REFERENCES memberships(clinic_id, account_id)
);

CREATE INDEX IF NOT EXISTS care_body_maps_case_idx
    ON care_body_maps (clinic_id, client_id, case_id, id DESC);

CREATE TRIGGER care_body_maps_immutable
    BEFORE UPDATE OR DELETE ON care_body_maps
    FOR EACH ROW
    EXECUTE FUNCTION reject_care_mutation();

