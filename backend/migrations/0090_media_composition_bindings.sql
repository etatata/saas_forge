ALTER TABLE work_versions ADD CONSTRAINT work_version_materialization_source UNIQUE(workspace_id,id,input_digest,spec_digest);
CREATE TABLE media_composition_bindings (
 workspace_id uuid NOT NULL,
 work_version_id uuid NOT NULL,
 logical_input_digest text NOT NULL CHECK(logical_input_digest ~ '^[0-9a-f]{64}$'),
 materialized_input_digest text NOT NULL CHECK(materialized_input_digest ~ '^[0-9a-f]{64}$'),
 spec_digest text NOT NULL CHECK(spec_digest ~ '^[0-9a-f]{64}$'),
 manifest jsonb NOT NULL CHECK(jsonb_typeof(manifest)='object'),
 created_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,work_version_id),
 FOREIGN KEY(workspace_id,work_version_id,logical_input_digest,spec_digest) REFERENCES work_versions(workspace_id,id,input_digest,spec_digest)
);
CREATE TRIGGER media_composition_binding_immutable BEFORE UPDATE OR DELETE ON media_composition_bindings FOR EACH ROW EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_composition_binding_no_truncate BEFORE TRUNCATE ON media_composition_bindings FOR EACH STATEMENT EXECUTE FUNCTION media_identity_immutable();
