CREATE INDEX package_uses_visit ON package_uses(clinic_id,appointment_id) WHERE appointment_id IS NOT NULL;

ALTER TABLE care_cases ADD COLUMN planned_sessions smallint CHECK(planned_sessions BETWEEN 1 AND 999),
 ADD COLUMN frequency text NOT NULL DEFAULT '', ADD COLUMN next_visit date;

CREATE TABLE care_case_visits (
 clinic_id bigint NOT NULL, client_id bigint NOT NULL,
 case_id text NOT NULL, encounter_id text NOT NULL,
 linked_by bigint NOT NULL, linked_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(clinic_id,client_id,case_id,encounter_id),
 FOREIGN KEY(clinic_id,client_id,case_id) REFERENCES care_cases(clinic_id,client_id,id),
 FOREIGN KEY(clinic_id,client_id,encounter_id) REFERENCES care_encounters(clinic_id,client_id,id),
 FOREIGN KEY(clinic_id,linked_by) REFERENCES memberships(clinic_id,account_id)
);
CREATE INDEX care_case_visits_encounter ON care_case_visits(clinic_id,client_id,encounter_id,linked_at DESC);
INSERT INTO care_case_visits(clinic_id,client_id,case_id,encounter_id,linked_by,linked_at)
 SELECT c.clinic_id,c.client_id,c.id,c.encounter_id,c.owner_id,c.created_at
 FROM care_cases c JOIN care_encounters e ON e.id=c.encounter_id WHERE e.appointment_id IS NOT NULL;
CREATE TRIGGER care_case_visits_immutable BEFORE UPDATE OR DELETE ON care_case_visits
 FOR EACH ROW EXECUTE FUNCTION reject_care_mutation();

CREATE INDEX care_case_ratings ON care_entries(clinic_id,client_id,case_id,id DESC)
 WHERE satisfaction IS NOT NULL AND kind='note';
