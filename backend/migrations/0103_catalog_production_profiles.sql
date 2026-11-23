-- No defaults or backfill: old skill/template versions retain their meaning.
ALTER TABLE platform_skill_versions ADD COLUMN production_profiles jsonb;
ALTER TABLE platform_skill_versions ADD CONSTRAINT skill_production_profiles_array
 CHECK (production_profiles IS NULL OR (jsonb_typeof(production_profiles)='array' AND jsonb_array_length(production_profiles)=1));
ALTER TABLE platform_template_versions ADD COLUMN production_profile_key text;
ALTER TABLE platform_template_versions ADD CONSTRAINT template_production_profile_key
 CHECK (production_profile_key IS NULL OR production_profile_key = 'product-still');
CREATE FUNCTION catalog_template_profile_reference() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.production_profile_key IS NOT NULL AND NOT EXISTS (
  SELECT 1 FROM platform_skill_versions v WHERE v.id=NEW.skill_version_id AND v.skill_id=NEW.skill_id AND v.state='published'
  AND EXISTS (SELECT 1 FROM jsonb_array_elements(v.production_profiles) p WHERE p->>'key'=NEW.production_profile_key)
 ) THEN RAISE EXCEPTION 'CATALOG_PROFILE_REFERENCE_INVALID'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER template_profile_reference BEFORE INSERT ON platform_template_versions
 FOR EACH ROW EXECUTE FUNCTION catalog_template_profile_reference();
-- Generic catalog guards compare the complete row, including the new columns.
