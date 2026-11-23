-- A marketing run retains its original billing-unit identity. Covered later
-- stages receive their own jobs and frozen storyboard commands within that run.
ALTER TABLE workflow_jobs DROP CONSTRAINT workflow_jobs_job_key_check, DROP CONSTRAINT workflow_jobs_kind_check;
ALTER TABLE workflow_jobs ADD CONSTRAINT workflow_jobs_command_shape CHECK((kind='stage_start' AND job_key='stage_start') OR (kind='storyboard_production' AND job_key ~ '^storyboard:[0-9a-f-]{36}$'));
ALTER TABLE workflow_outbox DROP CONSTRAINT workflow_outbox_kind_check, DROP CONSTRAINT workflow_outbox_result_shape;
ALTER TABLE workflow_outbox ADD CONSTRAINT workflow_outbox_kind_check CHECK(kind IN ('run_ready','job_result','storyboard_ready')),
 ADD CONSTRAINT workflow_outbox_result_shape CHECK((kind IN ('run_ready','storyboard_ready') AND job_fence IS NULL AND job_result_id IS NULL) OR(kind='job_result' AND job_fence IS NOT NULL AND job_result_id IS NOT NULL));
CREATE UNIQUE INDEX workflow_storyboard_ready_once ON workflow_outbox(workspace_id,job_id) WHERE kind='storyboard_ready';
CREATE TABLE workflow_storyboard_releases (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 video_task_id uuid NOT NULL,
 run_id uuid NOT NULL,
 job_id uuid NOT NULL,
 budget_id uuid NOT NULL,
 document_revision bigint NOT NULL,
 document_digest text NOT NULL CHECK(document_digest ~ '^[a-f0-9]{64}$'),
 snapshot jsonb NOT NULL,
 created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,video_task_id,document_revision),
 UNIQUE(workspace_id,id),
 FOREIGN KEY(workspace_id,run_id,job_id) REFERENCES workflow_jobs(workspace_id,run_id,id),
 FOREIGN KEY(workspace_id,budget_id) REFERENCES billing_marketing_budgets(workspace_id,id),
 FOREIGN KEY(workspace_id,project_id,document_revision) REFERENCES creation_storyboard_versions(workspace_id,project_id,revision)
);
CREATE FUNCTION workflow_storyboard_release_complete() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM workflow_jobs j JOIN workflow_runs r ON r.workspace_id=j.workspace_id AND r.id=j.run_id JOIN workflow_outbox o ON o.workspace_id=j.workspace_id AND o.job_id=j.id JOIN billing_marketing_budgets b ON b.workspace_id=r.workspace_id AND b.id=NEW.budget_id JOIN creation_storyboard_versions v ON v.workspace_id=NEW.workspace_id AND v.project_id=NEW.project_id AND v.revision=NEW.document_revision WHERE j.workspace_id=NEW.workspace_id AND j.id=NEW.job_id AND j.kind='storyboard_production' AND j.job_key='storyboard:'||NEW.id::text AND o.kind='storyboard_ready' AND r.project_id=NEW.project_id AND r.video_task_id=NEW.video_task_id AND r.workflow_type='marketing_video' AND b.base_unit_id=r.billing_unit_id AND b.video_task_id=r.video_task_id AND v.document->>'confirmed'='true' AND v.document->>'digest'=NEW.document_digest AND v.document=NEW.snapshot) THEN RAISE EXCEPTION 'STORYBOARD_RELEASE_INCOMPLETE'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER workflow_storyboard_release_complete AFTER INSERT ON workflow_storyboard_releases DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION workflow_storyboard_release_complete();
CREATE TRIGGER workflow_storyboard_release_immutable BEFORE UPDATE OR DELETE ON workflow_storyboard_releases FOR EACH ROW EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER workflow_storyboard_release_no_truncate BEFORE TRUNCATE ON workflow_storyboard_releases FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact();
CREATE TABLE workflow_storyboard_actions (
 workspace_id uuid NOT NULL,
 actor_id uuid NOT NULL REFERENCES merchant_users(id),
 key_digest text NOT NULL CHECK(key_digest ~ '^[a-f0-9]{64}$'),
 request_digest text NOT NULL CHECK(request_digest ~ '^[a-f0-9]{64}$'),
 release_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,actor_id,key_digest),
 FOREIGN KEY(workspace_id,release_id) REFERENCES workflow_storyboard_releases(workspace_id,id)
);
CREATE TRIGGER workflow_storyboard_actions_immutable BEFORE UPDATE OR DELETE ON workflow_storyboard_actions FOR EACH ROW EXECUTE FUNCTION workflow_immutable_fact();
CREATE TRIGGER workflow_storyboard_actions_no_truncate BEFORE TRUNCATE ON workflow_storyboard_actions FOR EACH STATEMENT EXECUTE FUNCTION workflow_immutable_fact();
