ALTER TABLE file_replicas DROP CONSTRAINT IF EXISTS file_replicas_provider_check;
ALTER TABLE file_replicas ADD CONSTRAINT file_replicas_provider_check CHECK(provider IN ('local-development','oss','r2'));
