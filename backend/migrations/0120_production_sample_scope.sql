-- The original storyboard and work sources remain immutable. NULL preserves
-- prior production semantics without creating sample or billing facts.
ALTER TABLE workflow_storyboard_releases ADD COLUMN production_scope jsonb;
ALTER TABLE work_versions ADD COLUMN production_range jsonb;

CREATE FUNCTION workflow_sample_scope_source() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 expected jsonb;
BEGIN
 IF NEW.production_scope IS NULL THEN RETURN NEW; END IF;
 SELECT jsonb_build_object(
  'unitId',r.billing_unit_id,'windowMs',20000,
  'durationMs',(NEW.snapshot->'content'->>'durationMs')::bigint,
  'firstEndMs',prefix.end_ms,'firstShotCount',prefix.shots
 ) INTO expected
 FROM workflow_runs r CROSS JOIN LATERAL (
  SELECT max((shot->>'endMs')::bigint) AS end_ms,count(*) AS shots
  FROM jsonb_array_elements(NEW.snapshot->'content'->'shots') shot
  WHERE (shot->>'endMs')::bigint<=20000
 ) prefix
 WHERE r.workspace_id=NEW.workspace_id AND r.id=NEW.run_id AND prefix.shots>0;
 IF NEW.production_scope IS DISTINCT FROM expected THEN
  RAISE EXCEPTION 'WORKFLOW_PRODUCTION_SCOPE_CONFLICT';
 END IF;
 RETURN NEW;
END$$;
CREATE TRIGGER workflow_sample_scope_source BEFORE INSERT ON workflow_storyboard_releases
 FOR EACH ROW EXECUTE FUNCTION workflow_sample_scope_source();

CREATE FUNCTION media_production_range_source() RETURNS trigger LANGUAGE plpgsql AS $$DECLARE
 scope jsonb; expected jsonb; sample boolean;
BEGIN
 SELECT p.production_scope INTO scope
 FROM workflow_dags g JOIN workflow_storyboard_releases p ON p.workspace_id=g.workspace_id AND p.job_id=g.root_job_id
 WHERE g.workspace_id=NEW.workspace_id AND g.id=NEW.graph_id;
 IF scope IS NOT NULL THEN
  sample := (scope->>'firstEndMs')::bigint < (scope->>'durationMs')::bigint;
  expected := jsonb_build_object('purpose',CASE WHEN sample THEN 'sample' ELSE 'final' END,
   'unitId',scope->'unitId','endMs',scope->'firstEndMs','durationMs',scope->'durationMs');
  IF NEW.node_key <> (CASE WHEN sample THEN 'compose_sample' ELSE 'compose' END) THEN
   RAISE EXCEPTION 'WORK_VERSION_PRODUCTION_SOURCE_CONFLICT';
  END IF;
 ELSIF NEW.node_key='compose_sample' THEN
  RAISE EXCEPTION 'WORK_VERSION_PRODUCTION_SOURCE_CONFLICT';
 END IF;
 IF NEW.production_range IS DISTINCT FROM expected THEN
  RAISE EXCEPTION 'WORK_VERSION_PRODUCTION_SOURCE_CONFLICT';
 END IF;
 RETURN NEW;
END$$;
CREATE TRIGGER media_production_range_source BEFORE INSERT ON work_versions
 FOR EACH ROW EXECUTE FUNCTION media_production_range_source();

CREATE FUNCTION creation_exclude_sample_final_output() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF EXISTS(SELECT 1 FROM work_versions WHERE workspace_id=NEW.workspace_id
   AND id=NEW.work_version_id AND production_range->>'purpose'='sample') THEN
  RAISE EXCEPTION 'TASK_FINAL_SAMPLE_FORBIDDEN';
 END IF;
 RETURN NEW;
END$$;
CREATE TRIGGER task_final_exclude_sample BEFORE INSERT ON creation_task_final_outputs
 FOR EACH ROW EXECUTE FUNCTION creation_exclude_sample_final_output();
