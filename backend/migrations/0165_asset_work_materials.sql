ALTER TABLE work_versions ADD CONSTRAINT work_version_material_scope UNIQUE(workspace_id,id,project_id,video_task_id);

CREATE TABLE asset_work_materials (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL,
 project_id uuid NOT NULL,
 task_id uuid NOT NULL,
 work_version_id uuid NOT NULL,
 file_id uuid NOT NULL,
 file_version_id uuid NOT NULL,
 file_sha256 text NOT NULL,
 created_by uuid NOT NULL REFERENCES merchant_users(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(workspace_id,work_version_id),
 FOREIGN KEY(workspace_id,work_version_id,project_id,task_id)
 REFERENCES work_versions(workspace_id,id,project_id,video_task_id),
 FOREIGN KEY(workspace_id,work_version_id,file_id,file_version_id,file_sha256)
 REFERENCES work_version_outputs(workspace_id,work_version_id,file_id,file_version_id,file_sha256)
);

CREATE INDEX asset_work_materials_page ON asset_work_materials(workspace_id,created_at DESC,id DESC);

CREATE FUNCTION asset_keep_work_material() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 RAISE EXCEPTION 'ASSET_WORK_MATERIAL_IMMUTABLE';
END$$;
CREATE TRIGGER asset_work_material_immutable BEFORE UPDATE OR DELETE ON asset_work_materials
 FOR EACH ROW EXECUTE FUNCTION asset_keep_work_material();
