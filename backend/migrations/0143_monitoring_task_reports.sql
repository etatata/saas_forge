CREATE TABLE monitoring_task_reports (
 id uuid PRIMARY KEY,
 owner_id uuid NOT NULL REFERENCES admin_users(id),
 action_key text NOT NULL CHECK (char_length(action_key) BETWEEN 1 AND 128),
 request_digest text NOT NULL CHECK (request_digest ~ '^[0-9a-f]{64}$'),
 document jsonb NOT NULL,
 items jsonb NOT NULL,
 UNIQUE (owner_id,action_key),
 CHECK ((jsonb_typeof(document)='object' AND document->>'id'=id::text
  AND (document#>>'{summary,total}')::int=jsonb_array_length(items)) IS TRUE),
 CHECK (jsonb_typeof(items)='array' AND jsonb_array_length(items)<=10000)
);

CREATE FUNCTION monitoring_keep_report_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 RAISE EXCEPTION 'MONITORING_REPORT_IMMUTABLE';
END$$;
CREATE TRIGGER monitoring_task_report_immutable BEFORE UPDATE OR DELETE ON monitoring_task_reports
 FOR EACH ROW EXECUTE FUNCTION monitoring_keep_report_snapshot();
CREATE TRIGGER monitoring_task_report_no_truncate BEFORE TRUNCATE ON monitoring_task_reports
 FOR EACH STATEMENT EXECUTE FUNCTION monitoring_keep_report_snapshot();
