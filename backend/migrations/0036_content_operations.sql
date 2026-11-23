-- AL-07 ordinary delisting is independent of emergency stop / license revocation.
ALTER TABLE platform_templates ADD COLUMN listed boolean NOT NULL DEFAULT true,
 ADD COLUMN sort_order integer NOT NULL DEFAULT 0 CHECK(sort_order BETWEEN -1000000 AND 1000000);
ALTER TABLE platform_template_versions ADD COLUMN license jsonb NOT NULL DEFAULT '{}'::jsonb CHECK(jsonb_typeof(license)='object'),
 ADD COLUMN asset_file_ids uuid[] NOT NULL DEFAULT '{}';
CREATE OR REPLACE FUNCTION guard_catalog_identity() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'catalog identities are append-only'; END IF;
 IF (to_jsonb(NEW)-'status'-'revision'-'latest_version'-'published_version_id'-'updated_at'-'listed'-'sort_order')
 IS DISTINCT FROM (to_jsonb(OLD)-'status'-'revision'-'latest_version'-'published_version_id'-'updated_at'-'listed'-'sort_order') THEN
 RAISE EXCEPTION 'catalog identity keys are immutable'; END IF;
 IF NEW.revision<OLD.revision OR NEW.latest_version<OLD.latest_version THEN RAISE EXCEPTION 'catalog counters cannot decrease'; END IF;
 RETURN NEW;
END $$;
