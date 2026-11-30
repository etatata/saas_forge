ALTER TABLE storage_objects
    ADD COLUMN delete_operation_id uuid,
    ADD COLUMN delete_revision bigint,
    ADD COLUMN source_delete_confirmed boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT storage_objects_delete_receipt CHECK
      (delete_operation_id IS NULL OR (deleted_at IS NOT NULL AND logical_key IS NOT NULL AND delete_revision IS NOT NULL));
CREATE INDEX storage_objects_pending_deletes ON storage_objects(delete_operation_id) WHERE delete_operation_id IS NOT NULL;
