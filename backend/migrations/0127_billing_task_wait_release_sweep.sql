CREATE TABLE billing_task_wait_release_progress (
 expiry_event_id uuid PRIMARY KEY REFERENCES creation_task_outcome_outbox(event_id),
 next_attempt_at timestamptz,
 completed_at timestamptz,
 failure_code text NOT NULL DEFAULT '' CHECK (failure_code IN ('','source_conflict')),
 CHECK ((next_attempt_at IS NULL) <> (completed_at IS NULL)),
 CHECK (completed_at IS NULL OR failure_code='')
);

CREATE VIEW billing_task_wait_release_sources AS
 SELECT e.workspace_id,e.video_task_id,t.project_id,e.id AS expiry_event_id,o.occurred_at,b.id AS budget_id,b.base_unit_id
 FROM creation_task_outcome_events e
 JOIN creation_task_outcome_outbox o ON o.event_id=e.id
 JOIN creation_video_tasks t ON t.workspace_id=e.workspace_id AND t.id=e.video_task_id AND t.outcome_revision=e.revision
  AND t.status=e.status AND t.execution_scope_id=e.scope_id AND t.execution_cycle=e.cycle
 JOIN creation_task_execution_scopes s ON s.workspace_id=e.workspace_id AND s.video_task_id=e.video_task_id AND s.root_job_id=e.scope_id
 JOIN workflow_runs r ON r.workspace_id=s.workspace_id AND r.id=s.run_id
 JOIN billing_marketing_budgets b ON b.workspace_id=e.workspace_id AND b.video_task_id=e.video_task_id AND b.base_unit_id=r.billing_unit_id
 WHERE e.wait_id IS NOT NULL AND e.status='user_not_continued';

CREATE FUNCTION billing_task_wait_release_progress_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source billing_task_wait_release_sources;
BEGIN
 IF TG_OP='UPDATE' AND (OLD.expiry_event_id<>NEW.expiry_event_id OR OLD.completed_at IS NOT NULL) THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_PROGRESS_IMMUTABLE';
 END IF;
 SELECT * INTO source FROM billing_task_wait_release_sources WHERE expiry_event_id=NEW.expiry_event_id;
 IF NOT FOUND THEN RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_PROGRESS_SOURCE_INVALID'; END IF;
 IF NEW.completed_at IS NOT NULL AND EXISTS(
  SELECT 1 FROM billing_marketing_budgets b CROSS JOIN LATERAL jsonb_array_elements(b.document->'lines') l
  WHERE b.workspace_id=source.workspace_id AND b.id=source.budget_id AND NOT EXISTS(
   SELECT 1 FROM billing_settlement_actions a WHERE a.workspace_id=b.workspace_id AND a.unit_id=source.base_unit_id
    AND a.line_key=l->>'key' AND a.kind='close')) THEN
  RAISE EXCEPTION 'BILLING_TASK_WAIT_RELEASE_LINES_OPEN';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER task_wait_release_progress_source BEFORE INSERT OR UPDATE ON billing_task_wait_release_progress
 FOR EACH ROW EXECUTE FUNCTION billing_task_wait_release_progress_guard();
CREATE TRIGGER task_wait_release_progress_no_delete BEFORE DELETE ON billing_task_wait_release_progress
 FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER task_wait_release_progress_no_truncate BEFORE TRUNCATE ON billing_task_wait_release_progress
 FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
