CREATE TABLE project_storage_cutover (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    phase text NOT NULL DEFAULT 'active' CHECK (phase IN ('active', 'draining', 'confirmed')),
    source_revision bigint NOT NULL DEFAULT 0,
    target_revision bigint NOT NULL DEFAULT 0
);
INSERT INTO project_storage_cutover (singleton) VALUES (true);
CREATE TABLE project_storage_operations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    revision bigint NOT NULL CHECK (revision > 0),
    kind text NOT NULL CHECK (kind <> ''),
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    finished_at timestamptz,
    signed_until timestamptz
);
CREATE INDEX project_storage_operations_pending ON project_storage_operations(revision) WHERE finished_at IS NULL;
CREATE INDEX project_storage_operations_signatures ON project_storage_operations(revision,signed_until) WHERE signed_until IS NOT NULL;
