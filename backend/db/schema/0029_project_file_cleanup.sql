ALTER TABLE project_file_uploads
    ADD COLUMN staging_signed_until timestamptz,
    ADD COLUMN staging_cleaned boolean NOT NULL DEFAULT false;
