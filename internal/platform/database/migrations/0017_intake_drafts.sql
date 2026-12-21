ALTER TABLE care_cases ADD COLUMN onset_kind text NOT NULL DEFAULT ''
 CHECK (onset_kind IN ('','exact','approximate','unknown'));

-- Never recycle a revision when a draft is finalized and another starts.
CREATE SEQUENCE care_draft_revision;
CREATE TABLE care_drafts (
 clinic_id bigint NOT NULL, client_id bigint NOT NULL, author_id bigint NOT NULL,
 appointment_id bigint, revision bigint PRIMARY KEY DEFAULT nextval('care_draft_revision'),
 concerns jsonb NOT NULL CHECK (jsonb_typeof(concerns)='array' AND jsonb_array_length(concerns) BETWEEN 1 AND 12),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE NULLS NOT DISTINCT (clinic_id,client_id,author_id,appointment_id),
 FOREIGN KEY(clinic_id,client_id) REFERENCES clients(clinic_id,id),
 FOREIGN KEY(clinic_id,author_id) REFERENCES memberships(clinic_id,account_id),
 FOREIGN KEY(clinic_id,client_id,appointment_id) REFERENCES appointments(clinic_id,client_id,id)
);
