ALTER TABLE system_assets ADD COLUMN managed boolean NOT NULL DEFAULT false,
 ADD COLUMN listed boolean NOT NULL DEFAULT true,
 ADD COLUMN sort_order integer NOT NULL DEFAULT 0 CHECK(sort_order BETWEEN -1000000 AND 1000000),
 ADD COLUMN revision bigint NOT NULL DEFAULT 1 CHECK(revision>0),
 ADD COLUMN latest_version integer NOT NULL DEFAULT 0 CHECK(latest_version>=0),
 ADD COLUMN published_version_id uuid;
ALTER TABLE system_assets DROP CONSTRAINT system_assets_kind_check;
ALTER TABLE system_assets ADD CHECK(kind IN ('music','sound_effect','image','voice','character'));
CREATE TABLE system_asset_versions (
 id uuid PRIMARY KEY,
 asset_id uuid NOT NULL REFERENCES system_assets(id),
 version integer NOT NULL CHECK(version>0),
 state text NOT NULL DEFAULT 'draft' CHECK(state IN ('draft','published')),
 name text NOT NULL CHECK(char_length(btrim(name)) BETWEEN 1 AND 100),
 kind text NOT NULL CHECK(kind IN ('music','sound_effect','image','voice','character')),
 file_id uuid NOT NULL REFERENCES system_asset_files(id),
 scope jsonb NOT NULL CHECK(jsonb_typeof(scope)='object'),
 license jsonb NOT NULL CHECK(jsonb_typeof(license)='object'),
 created_by text NOT NULL,created_at timestamptz NOT NULL,
 published_by text,published_at timestamptz,
 UNIQUE(asset_id,version),UNIQUE(asset_id,id),UNIQUE(asset_id,id,file_id),
 CHECK((state='draft' AND published_by IS NULL AND published_at IS NULL) OR (state='published' AND published_by IS NOT NULL AND published_at IS NOT NULL))
);
CREATE TRIGGER guarded_system_asset_versions BEFORE INSERT OR UPDATE OR DELETE ON system_asset_versions FOR EACH ROW EXECUTE FUNCTION guard_catalog_version();
ALTER TABLE system_assets ADD FOREIGN KEY(id,published_version_id) REFERENCES system_asset_versions(asset_id,id);
CREATE OR REPLACE FUNCTION guard_system_asset() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR OLD.status<>'active'
  OR NEW.revision<OLD.revision OR NEW.latest_version<OLD.latest_version
  OR (to_jsonb(NEW)-'browsable'-'previewable'-'generation_purposes'-'status'-'archived_at'-'archive_reason'-'archived_by'-'updated_at'-'listed'-'sort_order'-'revision'-'latest_version'-'published_version_id')
   IS DISTINCT FROM (to_jsonb(OLD)-'browsable'-'previewable'-'generation_purposes'-'status'-'archived_at'-'archive_reason'-'archived_by'-'updated_at'-'listed'-'sort_order'-'revision'-'latest_version'-'published_version_id') THEN
  RAISE EXCEPTION 'system asset identity and safety history are immutable';
 END IF; RETURN NEW;
END $$;
-- Backfill historical CLI assets without rewriting their media or rights evidence.
INSERT INTO system_asset_versions(id,asset_id,version,name,kind,file_id,scope,license,created_by,created_at)
 SELECT gen_random_uuid(),id,1,name,kind,file_id,
 jsonb_build_object('browsable',browsable,'previewable',previewable,'generationPurposes',generation_purposes),
 jsonb_build_object('rightsBasis',rights_basis,'evidenceRef',evidence_ref,'purposes',generation_purposes,'validFrom',created_at,'validUntil','9999-12-31T23:59:59Z'),created_by,created_at FROM system_assets;
UPDATE system_asset_versions SET state='published',published_by=created_by,published_at=created_at;
-- Archived identities stay archived; a one-time backfill may add their version pointer.
ALTER TABLE system_assets DISABLE TRIGGER guarded_system_assets;
UPDATE system_assets a SET published_version_id=v.id,latest_version=1 FROM system_asset_versions v WHERE v.asset_id=a.id;
ALTER TABLE system_assets ENABLE TRIGGER guarded_system_assets;
CREATE FUNCTION seed_system_asset_version() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE vid uuid; BEGIN
 IF NEW.managed THEN RETURN NEW; END IF;
 vid:=gen_random_uuid();
 INSERT INTO system_asset_versions(id,asset_id,version,name,kind,file_id,scope,license,created_by,created_at)
 VALUES(vid,NEW.id,1,NEW.name,NEW.kind,NEW.file_id,
 jsonb_build_object('browsable',NEW.browsable,'previewable',NEW.previewable,'generationPurposes',NEW.generation_purposes),
 jsonb_build_object('rightsBasis',NEW.rights_basis,'evidenceRef',NEW.evidence_ref,'purposes',NEW.generation_purposes,'validFrom',NEW.created_at,'validUntil','9999-12-31T23:59:59Z'),NEW.created_by,NEW.created_at);
 UPDATE system_asset_versions SET state='published',published_by=NEW.created_by,published_at=NEW.created_at WHERE id=vid;
 UPDATE system_assets SET published_version_id=vid,latest_version=1 WHERE id=NEW.id;
 RETURN NEW;
END $$;
CREATE TRIGGER seed_system_asset AFTER INSERT ON system_assets FOR EACH ROW EXECUTE FUNCTION seed_system_asset_version();
ALTER TABLE project_system_asset_refs ADD COLUMN version_id uuid;
ALTER TABLE project_system_asset_refs DISABLE TRIGGER immutable_project_system_asset_refs;
UPDATE project_system_asset_refs r SET version_id=a.published_version_id FROM system_assets a WHERE a.id=r.asset_id;
ALTER TABLE project_system_asset_refs ENABLE TRIGGER immutable_project_system_asset_refs;
ALTER TABLE project_system_asset_refs ALTER COLUMN version_id SET NOT NULL;
ALTER TABLE project_system_asset_refs DROP CONSTRAINT project_system_asset_refs_asset_id_file_id_fkey;
ALTER TABLE project_system_asset_refs ADD FOREIGN KEY(asset_id,version_id,file_id) REFERENCES system_asset_versions(asset_id,id,file_id);
