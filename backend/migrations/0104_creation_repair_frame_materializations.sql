-- Derived repair content never updates a merchant storyboard or confirmation.
CREATE TABLE creation_repair_frame_materializations (
 workspace_id uuid NOT NULL,repair_id uuid NOT NULL,project_id uuid NOT NULL,
 task_id uuid NOT NULL,request_id uuid NOT NULL,run_id uuid NOT NULL,
 source_document_id uuid NOT NULL,source_revision bigint NOT NULL CHECK(source_revision>0),
 source_digest text NOT NULL CHECK(source_digest ~ '^[a-f0-9]{64}$'),
 frame_output_id uuid NOT NULL,frame_version_id uuid NOT NULL,
 frame_sha256 text NOT NULL CHECK(frame_sha256 ~ '^[a-f0-9]{64}$'),
 content_digest text NOT NULL CHECK(content_digest ~ '^[a-f0-9]{64}$' AND content_digest<>source_digest),
 content_source text NOT NULL,
 content jsonb GENERATED ALWAYS AS (content_source::jsonb) STORED CHECK(jsonb_typeof(content)='object'),document jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,repair_id),UNIQUE(workspace_id,frame_output_id),
 FOREIGN KEY(workspace_id,repair_id) REFERENCES creation_task_repair_origins(workspace_id,id),
 FOREIGN KEY(workspace_id,repair_id) REFERENCES workflow_platform_repair_commands(workspace_id,repair_id),
 FOREIGN KEY(workspace_id,task_id,request_id) REFERENCES creation_video_tasks(workspace_id,id,request_id),
 FOREIGN KEY(workspace_id,run_id) REFERENCES workflow_runs(workspace_id,id),
 FOREIGN KEY(workspace_id,frame_output_id) REFERENCES creation_stage_outputs(workspace_id,id),
 FOREIGN KEY(workspace_id,frame_version_id) REFERENCES file_versions(workspace_id,id),
 CHECK(content_digest=encode(sha256(convert_to(content_source,'UTF8')),'hex')),
 CHECK(COALESCE(document->>'RepairID'=repair_id::text AND document->>'WorkspaceID'=workspace_id::text
  AND document->>'ProjectID'=project_id::text AND document->>'TaskID'=task_id::text
  AND document->>'RequestID'=request_id::text AND document->>'RunID'=run_id::text
  AND document->>'SourceDocumentID'=source_document_id::text AND document->>'SourceRevision'=source_revision::text
  AND document->>'SourceDigest'=source_digest AND document->>'FrameOutputID'=frame_output_id::text
  AND document->>'FrameVersionID'=frame_version_id::text AND document->>'FrameSHA256'=frame_sha256
  AND document->>'Digest'=content_digest AND document->'Content'=content,false))
);

CREATE FUNCTION creation_repair_materialization_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE command workflow_platform_repair_commands;origin creation_task_repair_origins;frame creation_stage_outputs;expected jsonb;
BEGIN
 SELECT * INTO STRICT command FROM workflow_platform_repair_commands WHERE workspace_id=NEW.workspace_id AND repair_id=NEW.repair_id;
 SELECT * INTO STRICT origin FROM creation_task_repair_origins WHERE workspace_id=NEW.workspace_id AND id=NEW.repair_id;
 SELECT * INTO STRICT frame FROM creation_stage_outputs WHERE workspace_id=NEW.workspace_id AND id=NEW.frame_output_id;
 IF (origin.project_id,origin.child_task_id,origin.child_request_id,command.run_id,command.source_document_digest)
  IS DISTINCT FROM (NEW.project_id,NEW.task_id,NEW.request_id,NEW.run_id,NEW.source_digest)
 OR command.snapshot->>'confirmed' IS DISTINCT FROM 'true'
 OR command.snapshot->>'id' IS DISTINCT FROM NEW.source_document_id::text
 OR command.snapshot->>'revision' IS DISTINCT FROM NEW.source_revision::text
 OR command.snapshot->>'digest' IS DISTINCT FROM NEW.source_digest
 OR jsonb_array_length(command.snapshot->'content'->'shots') IS DISTINCT FROM 1
 OR command.snapshot#>>'{content,shots,0,keyframeVersionId}' IS NULL
 OR command.snapshot#>>'{content,shots,0,keyframeVersionId}'=NEW.frame_version_id::text
 THEN RAISE EXCEPTION 'CREATION_REPAIR_MATERIALIZATION_SOURCE_INVALID';END IF;

 IF (frame.project_id,frame.task_id,frame.request_id,frame.run_id,frame.kind,frame.file_version_id,frame.digest,frame.content_type)
  IS DISTINCT FROM (NEW.project_id,NEW.task_id,NEW.request_id,NEW.run_id,'keyframe',NEW.frame_version_id,NEW.frame_sha256,'image/png')
 OR frame.item_key IS DISTINCT FROM command.snapshot#>>'{content,shots,0,id}'
 OR NOT EXISTS(SELECT 1 FROM creation_stage_publications publication JOIN workflow_job_results result
  ON result.workspace_id=publication.workspace_id AND result.id=publication.result_id AND result.job_id=publication.job_id
  WHERE publication.workspace_id=NEW.workspace_id AND publication.output_id=frame.id AND publication.job_id=frame.job_id
   AND result.run_id=NEW.run_id AND result.status='succeeded')
 OR NOT EXISTS(SELECT 1 FROM file_versions version WHERE version.workspace_id=NEW.workspace_id AND version.id=NEW.frame_version_id
  AND version.file_id=frame.file_id AND version.state='ready' AND version.sha256=NEW.frame_sha256 AND version.byte_size=frame.byte_size
  AND version.media->>'kind'='image' AND version.media->>'contentType'='image/png'
  AND (version.media->>'width')::integer=frame.width AND (version.media->>'height')::integer=frame.height)
 THEN RAISE EXCEPTION 'CREATION_REPAIR_MATERIALIZATION_FRAME_INVALID';END IF;

 -- Serialize with control decisions while inspecting the actual native source.
 PERFORM 1 FROM ai_attempts WHERE workspace_id=NEW.workspace_id AND id=frame.attempt_id FOR KEY SHARE;
 IF NOT EXISTS(SELECT 1 FROM ai_repair_execution_consumptions used
  JOIN ai_attempts attempt ON attempt.workspace_id=used.workspace_id AND attempt.id=used.attempt_id
  JOIN ai_repair_execution_authorities authority ON authority.workspace_id=used.workspace_id AND authority.repair_id=used.repair_id
  JOIN ai_execution_control_status ticket ON ticket.workspace_id=attempt.workspace_id AND ticket.attempt_id=attempt.id
  JOIN platform_capability_tier_versions tier ON tier.id=attempt.tier_version_id
  WHERE used.workspace_id=NEW.workspace_id AND used.repair_id=NEW.repair_id AND used.attempt_id=frame.attempt_id
   AND used.capability_code='image.generate' AND attempt.capability_code='image.generate'
   AND attempt.run_id=NEW.run_id AND attempt.job_id=frame.job_id AND authority.run_id=NEW.run_id
   AND ticket.item_key=NEW.repair_id::text AND ticket.admitted_at IS NOT NULL AND ticket.close_reason=''
   AND NOT ticket.cancel_requested AND NOT ticket.business_timed_out AND ticket.native_state='succeeded'
   AND frame.width=(tier.spec->>'width')::integer AND frame.height=(tier.spec->>'height')::integer)
 THEN RAISE EXCEPTION 'CREATION_REPAIR_MATERIALIZATION_NATIVE_INVALID';END IF;

 expected:=jsonb_set(command.snapshot->'content','{shots,0,keyframeVersionId}',to_jsonb(NEW.frame_version_id::text),false);
 -- Stored generated columns are populated after BEFORE triggers.
 IF NEW.content_source::jsonb IS DISTINCT FROM expected THEN RAISE EXCEPTION 'CREATION_REPAIR_MATERIALIZATION_CONTENT_CHANGED';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER creation_repair_materialization_source BEFORE INSERT ON creation_repair_frame_materializations
 FOR EACH ROW EXECUTE FUNCTION creation_repair_materialization_guard();
CREATE TRIGGER creation_repair_materialization_immutable BEFORE UPDATE OR DELETE ON creation_repair_frame_materializations
 FOR EACH ROW EXECUTE FUNCTION creation_preserve_execution_fact();
CREATE TRIGGER creation_repair_materialization_no_truncate BEFORE TRUNCATE ON creation_repair_frame_materializations
 FOR EACH STATEMENT EXECUTE FUNCTION creation_preserve_execution_fact();
