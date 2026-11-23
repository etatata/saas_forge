-- Safe optional metadata only. Historical attempts are not assigned a rule.
ALTER TABLE ai_attempts
 ADD COLUMN compilation_rule text NOT NULL DEFAULT '' CHECK(compilation_rule='' OR compilation_rule ~ '^[a-z][a-z0-9-]{1,62}$'),
 ADD COLUMN compilation_digest text NOT NULL DEFAULT '' CHECK(compilation_digest='' OR compilation_digest ~ '^[0-9a-f]{64}$'),
 ADD CONSTRAINT ai_compilation_source CHECK(compilation_digest='' OR compilation_rule<>'');
-- The existing ai attempt identity trigger also protects these new columns.
