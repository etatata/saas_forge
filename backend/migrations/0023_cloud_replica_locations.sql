-- Preserve historical rows without inventing unverifiable cloud locations.
-- NOT VALID still enforces the constraint for every new row. Historical cloud
-- labels with no location need an explicit verification/migration before use.
ALTER TABLE file_replicas
 ADD COLUMN backend_id text,
 ADD COLUMN storage_bucket text,
 ADD COLUMN storage_region text;

ALTER TABLE file_replicas ADD CONSTRAINT file_replica_location_complete CHECK (
 (provider='local-development' AND backend_id IS NULL AND storage_bucket IS NULL AND storage_region IS NULL)
 OR
 (provider IN ('oss','r2') AND backend_id IS NOT NULL AND backend_id<>''
  AND storage_bucket IS NOT NULL AND storage_bucket<>''
  AND storage_region IS NOT NULL AND storage_region<>''
  AND storage_key NOT LIKE '/%' AND storage_key NOT LIKE '%..%' AND position('/' IN storage_key)>0)
) NOT VALID;
