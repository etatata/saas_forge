ALTER TABLE ai_attempts ADD CONSTRAINT ai_attempt_job_source UNIQUE(workspace_id,id,run_id,job_id);
ALTER TABLE workflow_job_results ADD CONSTRAINT workflow_result_stage_source UNIQUE(workspace_id,run_id,job_id,id,status);
ALTER TABLE workflow_runs ADD CONSTRAINT workflow_generation_source UNIQUE(workspace_id,id,project_id,video_task_id,request_id);
CREATE TABLE creation_stage_outputs (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 task_id uuid NOT NULL,
 request_id uuid NOT NULL,
 run_id uuid NOT NULL,
 job_id uuid NOT NULL,
 attempt_id uuid NOT NULL,
 creator_id uuid NOT NULL REFERENCES merchant_users(id),
 kind text NOT NULL CHECK(kind IN ('script','keyframe','video')),
 item_key text NOT NULL,
 input_digest text NOT NULL CHECK(input_digest ~ '^[0-9a-f]{64}$'),
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 content jsonb,
 file_id uuid,
 file_version_id uuid,
 content_type text NOT NULL,
 byte_size bigint NOT NULL CHECK(byte_size>=0),
 width integer NOT NULL CHECK(width>=0),
 height integer NOT NULL CHECK(height>=0),
 duration_ms bigint NOT NULL CHECK(duration_ms>=0),
 created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,job_id),
 UNIQUE(workspace_id,run_id,job_id,id),
 FOREIGN KEY(workspace_id,attempt_id,run_id,job_id) REFERENCES ai_attempts(workspace_id,id,run_id,job_id),
 FOREIGN KEY(workspace_id,project_id) REFERENCES projects(workspace_id,id),
 FOREIGN KEY(workspace_id,run_id,project_id,task_id,request_id) REFERENCES workflow_runs(workspace_id,id,project_id,video_task_id,request_id),
 CHECK((kind='script' AND content IS NOT NULL AND jsonb_typeof(content)='object' AND file_id IS NULL AND file_version_id IS NULL AND content_type='' AND byte_size=0 AND width=0 AND height=0 AND duration_ms=0) OR
       (kind IN ('keyframe','video') AND content IS NULL AND file_id IS NOT NULL AND file_version_id IS NOT NULL AND byte_size>0 AND width>0 AND height>0 AND
         ((kind='keyframe' AND content_type='image/png' AND duration_ms=0) OR (kind='video' AND content_type='video/mp4' AND duration_ms>0))))
);
CREATE TABLE creation_stage_publications (
 workspace_id uuid NOT NULL,
 run_id uuid NOT NULL,
 job_id uuid NOT NULL,
 output_id uuid NOT NULL,
 result_id uuid NOT NULL,
 result_status text NOT NULL DEFAULT 'succeeded' CHECK(result_status='succeeded'),
 PRIMARY KEY(workspace_id,job_id),
 UNIQUE(workspace_id,output_id),
 FOREIGN KEY(workspace_id,run_id,job_id,output_id) REFERENCES creation_stage_outputs(workspace_id,run_id,job_id,id),
 FOREIGN KEY(workspace_id,run_id,job_id,result_id,result_status) REFERENCES workflow_job_results(workspace_id,run_id,job_id,id,status)
);
CREATE TRIGGER creation_stage_output_immutable BEFORE UPDATE OR DELETE ON creation_stage_outputs FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_stage_output_no_truncate BEFORE TRUNCATE ON creation_stage_outputs FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_stage_publication_immutable BEFORE UPDATE OR DELETE ON creation_stage_publications FOR EACH ROW EXECUTE FUNCTION creation_immutable_fact();
CREATE TRIGGER creation_stage_publication_no_truncate BEFORE TRUNCATE ON creation_stage_publications FOR EACH STATEMENT EXECUTE FUNCTION creation_immutable_fact();
