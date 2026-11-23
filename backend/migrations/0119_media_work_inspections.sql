ALTER TABLE work_version_outputs ADD CONSTRAINT media_inspection_output_identity
 UNIQUE(workspace_id,work_version_id,result_id);

CREATE TABLE work_version_inspections (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 work_version_id uuid NOT NULL,
 result_id uuid NOT NULL,
 file_id uuid NOT NULL,
 file_version_id uuid NOT NULL,
 file_sha256 text NOT NULL,
 spec_digest text NOT NULL,
 profile_digest text NOT NULL CHECK(profile_digest ~ '^[0-9a-f]{64}$'),
 policy_ref text NOT NULL CHECK(policy_ref ~ '^[a-z][a-z0-9_.-]{0,63}$'),
 duration_ms bigint NOT NULL CHECK(duration_ms BETWEEN 1 AND 600000),
 start_ms bigint NOT NULL CHECK(start_ms>=0),
 end_ms bigint NOT NULL CHECK(end_ms>start_ms AND end_ms<=duration_ms),
 product text NOT NULL CHECK(product IN ('passed','defect','unchecked')),
 captions text NOT NULL CHECK(captions IN ('passed','defect','unchecked')),
 sync text NOT NULL CHECK(sync IN ('passed','defect','unchecked')),
 composition text NOT NULL CHECK(composition IN ('passed','defect','unchecked')),
 sound text NOT NULL CHECK(sound IN ('passed','defect','unchecked')),
 style text NOT NULL CHECK(style IN ('passed','defect','unchecked')),
 digest text NOT NULL CHECK(digest ~ '^[0-9a-f]{64}$'),
 admin_actor_id uuid NOT NULL REFERENCES admin_users(id),
 action_id uuid NOT NULL,
 recorded_at timestamptz NOT NULL,
 CHECK('unchecked' <> ANY(ARRAY[product,captions,sync,composition,sound,style])),
 UNIQUE(workspace_id,admin_actor_id,action_id),
 FOREIGN KEY(workspace_id,work_version_id,result_id) REFERENCES work_version_outputs(workspace_id,work_version_id,result_id),
 FOREIGN KEY(workspace_id,work_version_id,file_id,file_version_id,file_sha256)
  REFERENCES work_version_outputs(workspace_id,work_version_id,file_id,file_version_id,file_sha256),
 FOREIGN KEY(workspace_id,work_version_id,spec_digest) REFERENCES work_versions(workspace_id,id,spec_digest)
);
CREATE INDEX media_work_inspection_history ON work_version_inspections(workspace_id,work_version_id,recorded_at,id);
CREATE TRIGGER media_work_inspection_immutable BEFORE UPDATE OR DELETE ON work_version_inspections
 FOR EACH ROW EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_work_inspection_no_truncate BEFORE TRUNCATE ON work_version_inspections
 FOR EACH STATEMENT EXECUTE FUNCTION media_identity_immutable();

CREATE TABLE work_version_inspection_assessments (
 workspace_id uuid NOT NULL,
 assessment_id uuid PRIMARY KEY REFERENCES work_version_assessment_events(id),
 inspection_id uuid NOT NULL REFERENCES work_version_inspections(id)
);
CREATE TRIGGER media_inspection_assessment_immutable BEFORE UPDATE OR DELETE ON work_version_inspection_assessments
 FOR EACH ROW EXECUTE FUNCTION media_identity_immutable();
CREATE TRIGGER media_inspection_assessment_no_truncate BEFORE TRUNCATE ON work_version_inspection_assessments
 FOR EACH STATEMENT EXECUTE FUNCTION media_identity_immutable();

CREATE FUNCTION media_inspection_assessment_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM work_version_inspections i JOIN work_version_assessment_events e
   ON e.workspace_id=i.workspace_id AND e.work_version_id=i.work_version_id
  WHERE i.id=NEW.inspection_id AND e.id=NEW.assessment_id AND i.workspace_id=NEW.workspace_id AND e.stream='quality'
   AND i.result_id=e.evidence_id AND i.digest=e.evidence_digest AND i.policy_ref=e.policy_ref
   AND i.start_ms=0 AND i.end_ms=i.duration_ms
   AND ((e.state='passed' AND 'passed'=ALL(ARRAY[i.product,i.captions,i.sync,i.composition,i.sound,i.style]))
    OR (e.state='defect' AND CASE
     WHEN e.reason_code IN ('PRODUCT_MISMATCH','PRICE_MISMATCH','BRAND_MISMATCH') THEN i.product='defect'
     WHEN e.reason_code='TEXT_MISMATCH' THEN 'defect'=ANY(ARRAY[i.captions,i.composition])
     WHEN e.reason_code='AUDIO_VIDEO_MISMATCH' THEN 'defect'=ANY(ARRAY[i.sync,i.sound])
     WHEN e.reason_code='TRUNCATED_CONTENT' THEN 'defect'=ANY(ARRAY[i.captions,i.composition,i.sound])
     ELSE false END)))
 THEN RAISE EXCEPTION 'MEDIA_INSPECTION_ASSESSMENT_INVALID'; END IF;
 RETURN NEW;
END$$;
CREATE TRIGGER media_inspection_assessment_guard BEFORE INSERT ON work_version_inspection_assessments
 FOR EACH ROW EXECUTE FUNCTION media_inspection_assessment_guard();
