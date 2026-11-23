-- Consumer progress is not task state. Every pass freezes its committed upper
-- bound and wraps after completion, including when late transactions commit.
CREATE TABLE ops_notification_sweeps (
 source_kind text PRIMARY KEY CHECK(source_kind='task_outcome'),
 revision bigint NOT NULL CHECK(revision>=0),
 after_at timestamptz,after_event_id uuid,
 upper_at timestamptz,upper_event_id uuid,
 CHECK((after_at IS NULL)=(after_event_id IS NULL)),
 CHECK((upper_at IS NULL)=(upper_event_id IS NULL)),
 CHECK(after_at IS NULL OR (upper_at IS NOT NULL AND (after_at,after_event_id)<=(upper_at,upper_event_id)))
);
CREATE FUNCTION ops_notification_sweep_revision() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF NEW.source_kind<>OLD.source_kind OR NEW.revision<>OLD.revision+1
 THEN RAISE EXCEPTION 'OPS_NOTIFICATION_SWEEP_REVISION_CONFLICT'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ops_notification_sweep_revision BEFORE UPDATE ON ops_notification_sweeps FOR EACH ROW EXECUTE FUNCTION ops_notification_sweep_revision();
CREATE TRIGGER ops_notification_sweep_no_delete BEFORE DELETE ON ops_notification_sweeps FOR EACH ROW EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_notification_sweep_no_truncate BEFORE TRUNCATE ON ops_notification_sweeps FOR EACH STATEMENT EXECUTE FUNCTION ops_forbid_audit_mutation();
