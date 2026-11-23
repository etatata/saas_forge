ALTER TABLE ops_work_quality_appeals ADD CONSTRAINT ops_work_quality_appeal_output_identity
 UNIQUE(workspace_id,id,work_version_id,file_id,file_version_id,file_sha256);

CREATE TABLE ops_work_appeal_repair_authorizations (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 appeal_id uuid NOT NULL,
 quality_event_id uuid NOT NULL,
 work_version_id uuid NOT NULL,
 file_id uuid NOT NULL,
 file_version_id uuid NOT NULL,
 file_sha256 text NOT NULL,
 actor_id uuid NOT NULL REFERENCES admin_users(id),
 security_version bigint NOT NULL CHECK(security_version>=0),
 action_id uuid NOT NULL,
 authorized_until timestamptz NOT NULL,
 registered_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(workspace_id,id),
 UNIQUE(workspace_id,actor_id,action_id),
 FOREIGN KEY(workspace_id,appeal_id,work_version_id,file_id,file_version_id,file_sha256)
 REFERENCES ops_work_quality_appeals(workspace_id,id,work_version_id,file_id,file_version_id,file_sha256),
 FOREIGN KEY(workspace_id,quality_event_id) REFERENCES work_version_assessment_events(workspace_id,id)
);

CREATE INDEX ops_work_appeal_repair_by_defect
 ON ops_work_appeal_repair_authorizations(workspace_id,work_version_id,quality_event_id);

CREATE TABLE ops_work_appeal_repair_receipts (
 workspace_id uuid NOT NULL,
 authorization_id uuid NOT NULL,
 outcome text NOT NULL CHECK(outcome IN ('prepared','expired','rejected')),
 repair_id uuid,
 recorded_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,authorization_id),
 UNIQUE(workspace_id,repair_id),
 FOREIGN KEY(workspace_id,authorization_id) REFERENCES ops_work_appeal_repair_authorizations(workspace_id,id),
 FOREIGN KEY(workspace_id,repair_id) REFERENCES ops_platform_repair_requests(workspace_id,id),
 CHECK((outcome='prepared')=(repair_id IS NOT NULL))
);

CREATE TRIGGER ops_work_appeal_repair_authorization_immutable BEFORE UPDATE OR DELETE ON ops_work_appeal_repair_authorizations
 FOR EACH ROW EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_work_appeal_repair_authorization_no_truncate BEFORE TRUNCATE ON ops_work_appeal_repair_authorizations
 FOR EACH STATEMENT EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_work_appeal_repair_receipt_immutable BEFORE UPDATE OR DELETE ON ops_work_appeal_repair_receipts
 FOR EACH ROW EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_work_appeal_repair_receipt_no_truncate BEFORE TRUNCATE ON ops_work_appeal_repair_receipts
 FOR EACH STATEMENT EXECUTE FUNCTION ops_forbid_audit_mutation();
