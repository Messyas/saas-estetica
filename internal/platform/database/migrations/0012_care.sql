-- Local care workspace. Every child is bound to the clinic and client.
CREATE UNIQUE INDEX appointments_client_scope ON appointments(clinic_id,client_id,id);
CREATE TABLE care_encounters (
 id text PRIMARY KEY, clinic_id bigint NOT NULL, client_id bigint NOT NULL,
 appointment_id bigint, opened_by bigint NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(clinic_id,client_id,id), UNIQUE(clinic_id,appointment_id),
 FOREIGN KEY(clinic_id,client_id) REFERENCES clients(clinic_id,id),
 FOREIGN KEY(clinic_id,client_id,appointment_id) REFERENCES appointments(clinic_id,client_id,id),
 FOREIGN KEY(clinic_id,opened_by) REFERENCES memberships(clinic_id,account_id)
);
CREATE TABLE care_cases (
 id text PRIMARY KEY, clinic_id bigint NOT NULL, client_id bigint NOT NULL,
 encounter_id text NOT NULL, owner_id bigint NOT NULL, title text NOT NULL CHECK(btrim(title)<>''),
 prior_status text NOT NULL CHECK(prior_status IN ('yes','no','unknown','declined')),
 category text NOT NULL, onset text NOT NULL, history text NOT NULL, report text NOT NULL,
 pain smallint CHECK(pain BETWEEN 0 AND 10), plan text NOT NULL DEFAULT '', version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(clinic_id,client_id,id),
 FOREIGN KEY(clinic_id,client_id,encounter_id) REFERENCES care_encounters(clinic_id,client_id,id),
 FOREIGN KEY(clinic_id,owner_id) REFERENCES memberships(clinic_id,account_id)
);
CREATE INDEX care_cases_scope ON care_cases(clinic_id,client_id,created_at DESC,id DESC);
CREATE TABLE care_prior_treatments (
 clinic_id bigint NOT NULL, client_id bigint NOT NULL, case_id text NOT NULL,
 position smallint NOT NULL CHECK(position BETWEEN 1 AND 12),
 treatment text NOT NULL, period text NOT NULL, result text NOT NULL,
 PRIMARY KEY(clinic_id,client_id,case_id,position),
 FOREIGN KEY(clinic_id,client_id,case_id) REFERENCES care_cases(clinic_id,client_id,id)
);
CREATE TABLE care_assignments (
 clinic_id bigint NOT NULL, client_id bigint NOT NULL, case_id text NOT NULL, account_id bigint NOT NULL,
 access text NOT NULL CHECK(access IN ('viewer','editor')),
 PRIMARY KEY(clinic_id,client_id,case_id,account_id),
 FOREIGN KEY(clinic_id,client_id,case_id) REFERENCES care_cases(clinic_id,client_id,id),
 FOREIGN KEY(clinic_id,account_id) REFERENCES memberships(clinic_id,account_id)
);
CREATE TABLE care_entries (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, clinic_id bigint NOT NULL, client_id bigint NOT NULL, case_id text NOT NULL,
 author_id bigint NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), kind text NOT NULL CHECK(kind IN ('note','plan','addendum')),
 content jsonb NOT NULL, satisfaction smallint CHECK(satisfaction BETWEEN 1 AND 5),
 pain smallint CHECK(pain BETWEEN 0 AND 10), parent_id bigint,
 UNIQUE(clinic_id,client_id,case_id,id),
 CHECK((kind='addendum')=(parent_id IS NOT NULL)),
 FOREIGN KEY(clinic_id,client_id,case_id,parent_id) REFERENCES care_entries(clinic_id,client_id,case_id,id),
 FOREIGN KEY(clinic_id,client_id,case_id) REFERENCES care_cases(clinic_id,client_id,id),
 FOREIGN KEY(clinic_id,author_id) REFERENCES memberships(clinic_id,account_id)
);
CREATE INDEX care_entries_scope ON care_entries(clinic_id,client_id,case_id,id DESC);
CREATE TABLE care_assets (
 id text PRIMARY KEY, clinic_id bigint NOT NULL,client_id bigint NOT NULL, case_id text NOT NULL,
 author_id bigint NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), phase text NOT NULL CHECK(phase IN ('before','during','after')),
 caption text NOT NULL, photo bytea NOT NULL CHECK(octet_length(photo) BETWEEN 1 AND 5242880),
 FOREIGN KEY(clinic_id,client_id,case_id) REFERENCES care_cases(clinic_id,client_id,id),
 FOREIGN KEY(clinic_id,author_id) REFERENCES memberships(clinic_id,account_id)
);
CREATE INDEX care_assets_scope ON care_assets(clinic_id,client_id,case_id,created_at DESC);
CREATE TABLE care_documents (
 id text PRIMARY KEY, clinic_id bigint NOT NULL,client_id bigint NOT NULL, case_id text NOT NULL,
 author_id bigint NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), body text NOT NULL, digest bytea NOT NULL,
 secret_hash bytea UNIQUE, expires timestamptz NOT NULL,
 decision text CHECK(decision IN ('accepted','declined','cancelled','superseded')), decided_at timestamptz,
 signer text, ink bytea, CHECK((decision IS NULL)=(secret_hash IS NOT NULL)),
 CHECK(decision IS DISTINCT FROM 'accepted' OR (signer IS NOT NULL AND ink IS NOT NULL)),
 FOREIGN KEY(clinic_id,client_id,case_id) REFERENCES care_cases(clinic_id,client_id,id),
 FOREIGN KEY(clinic_id,author_id) REFERENCES memberships(clinic_id,account_id)
);
CREATE UNIQUE INDEX care_pending_document ON care_documents(case_id) WHERE decision IS NULL;
CREATE INDEX care_documents_scope ON care_documents(clinic_id,client_id,case_id,created_at DESC);
CREATE TABLE care_audit (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, clinic_id bigint NOT NULL, client_id bigint NOT NULL,
 actor_id bigint, case_id text, action text NOT NULL, target_id bigint, created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(clinic_id,client_id) REFERENCES clients(clinic_id,id),
 FOREIGN KEY(clinic_id,client_id,case_id) REFERENCES care_cases(clinic_id,client_id,id)
);
CREATE TABLE care_requests (
 clinic_id bigint NOT NULL, actor_id bigint NOT NULL, request_key text NOT NULL, digest bytea NOT NULL,
 PRIMARY KEY(clinic_id,actor_id,request_key)
);
CREATE FUNCTION reject_care_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'Immutable care record';
END $$;
CREATE TRIGGER care_entries_immutable BEFORE UPDATE OR DELETE ON care_entries FOR EACH ROW EXECUTE FUNCTION reject_care_mutation();
CREATE TRIGGER care_audit_immutable BEFORE UPDATE OR DELETE ON care_audit FOR EACH ROW EXECUTE FUNCTION reject_care_mutation();
CREATE TRIGGER care_decisions_immutable BEFORE UPDATE OR DELETE ON care_documents FOR EACH ROW WHEN (OLD.decision IS NOT NULL) EXECUTE FUNCTION reject_care_mutation();
