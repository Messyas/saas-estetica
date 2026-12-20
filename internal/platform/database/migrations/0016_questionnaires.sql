-- Definitions are append-only. A service-specific revision overrides the common form.
CREATE TABLE care_questionnaires (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 clinic_id bigint, service_id bigint, revision integer NOT NULL CHECK(revision>0),
 definition jsonb NOT NULL CHECK(jsonb_typeof(definition->'questions')='array'),
 CHECK ((clinic_id IS NULL)=(service_id IS NULL)),
 FOREIGN KEY(clinic_id,service_id) REFERENCES catalog_items(clinic_id,id),
 UNIQUE NULLS NOT DISTINCT (clinic_id,service_id,revision)
);
INSERT INTO care_questionnaires(revision,definition) VALUES(1,'{"questions":[
 {"key":"allergies","label":"Alergias relatadas","when":"yes","options":[{"value":"yes","label":"Sim"},{"value":"no","label":"Não"},{"value":"unknown","label":"Não sabe"},{"value":"declined","label":"Preferiu não responder"},{"value":"unreported","label":"Não informado"}]},
 {"key":"medications","label":"Uso de medicamentos","when":"yes","options":[{"value":"yes","label":"Sim"},{"value":"no","label":"Não"},{"value":"unknown","label":"Não sabe"},{"value":"declined","label":"Preferiu não responder"},{"value":"unreported","label":"Não informado"}]},
 {"key":"interventions","label":"Intervenções anteriores","when":"yes","options":[{"value":"yes","label":"Sim"},{"value":"no","label":"Não"},{"value":"unknown","label":"Não sabe"},{"value":"declined","label":"Preferiu não responder"},{"value":"unreported","label":"Não informado"}]},
 {"key":"restrictions","label":"Contraindicações relatadas","when":"yes","options":[{"value":"yes","label":"Sim"},{"value":"no","label":"Não"},{"value":"unknown","label":"Não sabe"},{"value":"declined","label":"Preferiu não responder"},{"value":"unreported","label":"Não informado"}]},
 {"key":"onset","label":"Início dos sintomas","when":"approximate","options":[{"value":"approximate","label":"Data ou duração aproximada"},{"value":"unknown","label":"Não sabe"},{"value":"declined","label":"Preferiu não responder"},{"value":"unreported","label":"Não informado"}]},
 {"key":"course","label":"Evolução dos sintomas","when":"reported","options":[{"value":"reported","label":"Evolução descrita"},{"value":"unknown","label":"Não sabe"},{"value":"declined","label":"Preferiu não responder"},{"value":"unreported","label":"Não informado"}]}
]}');

CREATE TABLE care_answers (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 clinic_id bigint NOT NULL, client_id bigint NOT NULL, case_id text NOT NULL, encounter_id text NOT NULL,
 service_id bigint NOT NULL, service_name text NOT NULL,
 model_id bigint NOT NULL REFERENCES care_questionnaires(id),
 author_id bigint NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 answers jsonb NOT NULL CHECK(jsonb_typeof(answers)='object'),
 FOREIGN KEY(clinic_id,client_id,case_id,encounter_id) REFERENCES care_case_visits(clinic_id,client_id,case_id,encounter_id),
 FOREIGN KEY(clinic_id,service_id) REFERENCES catalog_items(clinic_id,id),
 FOREIGN KEY(clinic_id,author_id) REFERENCES memberships(clinic_id,account_id),
 UNIQUE(clinic_id,client_id,case_id,encounter_id)
);
CREATE INDEX care_answer_history ON care_answers(clinic_id,client_id,case_id,id DESC);
CREATE TRIGGER care_answers_immutable BEFORE UPDATE OR DELETE ON care_answers
 FOR EACH ROW EXECUTE FUNCTION reject_care_mutation();
CREATE TRIGGER care_models_immutable BEFORE UPDATE OR DELETE ON care_questionnaires
 FOR EACH ROW EXECUTE FUNCTION reject_care_mutation();
