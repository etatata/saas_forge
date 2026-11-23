-- Existing attempts keep an absent proof; no new POST is authorized by absence.
ALTER TABLE ai_attempts
 ADD COLUMN execution_verification_id uuid REFERENCES platform_catalog_verifications(id),
 ADD COLUMN execution_constraints_digest text NOT NULL DEFAULT '' CHECK(execution_constraints_digest='' OR execution_constraints_digest ~ '^[0-9a-f]{64}$'),
 ADD CONSTRAINT ai_execution_constraint_source CHECK((execution_verification_id IS NULL)=(execution_constraints_digest=''));
-- Existing immutable attempt trigger protects these source references too.
