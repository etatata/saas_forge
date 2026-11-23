CREATE TABLE ops_work_quality_appeals (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES merchant_users(id),
 action_id uuid NOT NULL,
 work_version_id uuid NOT NULL,
 file_id uuid NOT NULL,
 file_version_id uuid NOT NULL,
 file_sha256 text NOT NULL,
 reason_code text NOT NULL CHECK(reason_code ~ '^[A-Z][A-Z_]{0,63}$'),
 submitted_at timestamptz NOT NULL,
 UNIQUE(workspace_id,actor_id,action_id),
 FOREIGN KEY(workspace_id,work_version_id,file_id,file_version_id,file_sha256)
 REFERENCES work_version_outputs(workspace_id,work_version_id,file_id,file_version_id,file_sha256)
);

CREATE INDEX ops_work_quality_appeals_by_version
 ON ops_work_quality_appeals(workspace_id,work_version_id,submitted_at DESC,id DESC);
CREATE TRIGGER ops_work_quality_appeal_immutable BEFORE UPDATE OR DELETE ON ops_work_quality_appeals
 FOR EACH ROW EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_work_quality_appeal_no_truncate BEFORE TRUNCATE ON ops_work_quality_appeals
 FOR EACH STATEMENT EXECUTE FUNCTION ops_forbid_audit_mutation();
