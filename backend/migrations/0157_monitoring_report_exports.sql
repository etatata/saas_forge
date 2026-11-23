ALTER TABLE monitoring_task_reports ADD CONSTRAINT monitoring_report_owner_key UNIQUE (id,owner_id);

CREATE TABLE monitoring_task_report_exports (
 id uuid PRIMARY KEY,
 owner_id uuid NOT NULL,
 report_id uuid NOT NULL,
 fields text NOT NULL CHECK(fields IN ('tasks','costs')),
 purpose text NOT NULL CHECK(purpose IN ('operations_review','billing_review')),
 created_at timestamptz NOT NULL DEFAULT transaction_timestamp(),
 FOREIGN KEY (report_id,owner_id) REFERENCES monitoring_task_reports(id,owner_id),
 UNIQUE (owner_id,report_id,fields,purpose)
);

CREATE TRIGGER monitoring_report_export_immutable BEFORE UPDATE ON monitoring_task_report_exports
 FOR EACH ROW EXECUTE FUNCTION monitoring_keep_report_snapshot();
CREATE TRIGGER monitoring_report_export_no_truncate BEFORE TRUNCATE ON monitoring_task_report_exports
 FOR EACH STATEMENT EXECUTE FUNCTION monitoring_keep_report_snapshot();
