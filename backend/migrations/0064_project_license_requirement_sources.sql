-- Preserve every old requirement without inferring its original authoring source.
ALTER TABLE project_license_requirements
 ADD COLUMN source text NOT NULL DEFAULT 'legacy'
 CHECK (source IN ('legacy','manual','storyboard'));
ALTER TABLE project_license_requirements DROP CONSTRAINT project_license_requirements_pkey;
ALTER TABLE project_license_requirements
 ADD PRIMARY KEY (workspace_id,project_id,subject_type,subject_id,purpose,region,source);
