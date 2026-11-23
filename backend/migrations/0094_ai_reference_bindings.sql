-- Only safe typed provenance; no names, text, prompts or locations.
CREATE FUNCTION ai_safe_reference_bindings(items jsonb) RETURNS boolean LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE b jsonb; n bigint; k text;
BEGIN
 IF jsonb_typeof(items)<>'array' OR jsonb_array_length(items)>256 OR octet_length(items::text)>131072 THEN RETURN false;END IF;
 FOR b,n IN SELECT value,ordinality-1 FROM jsonb_array_elements(items) WITH ORDINALITY LOOP
  IF jsonb_typeof(b)<>'object' OR NOT(b ?& ARRAY['position','kind','entityId','versionId','role','purpose','region','digest']) THEN RETURN false;END IF;
  FOR k IN SELECT jsonb_object_keys(b) LOOP
   IF NOT k=ANY(ARRAY['position','kind','entityId','versionId','fileVersionId','mediaKind','role','purpose','region','digest']) THEN RETURN false;END IF;
  END LOOP;
  IF jsonb_typeof(b->'position')<>'number' OR b->>'position'<>n::text THEN RETURN false;END IF;
  FOREACH k IN ARRAY ARRAY['kind','entityId','versionId','role','purpose','region','digest'] LOOP IF jsonb_typeof(b->k)<>'string' THEN RETURN false;END IF;END LOOP;
  IF b->>'kind' NOT IN ('product','store','brand','character','file','validation_artifact') OR b->>'role' NOT IN ('facts','first_frame','product_image','store_photo','brand_logo','brand_light_logo','brand_dark_logo','character_image','character_voice','attachment','last_frame') OR b->>'purpose'<>'marketing' OR b->>'region' !~ '^[A-Z]{2}$' OR b->>'digest' !~ '^[0-9a-f]{64}$' THEN RETURN false;END IF;
  FOREACH k IN ARRAY ARRAY['entityId','versionId'] LOOP IF b->>k !~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN RETURN false;END IF;END LOOP;
  IF b ? 'fileVersionId' AND (jsonb_typeof(b->'fileVersionId')<>'string' OR b->>'fileVersionId' !~ '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$') THEN RETURN false;END IF;
  IF b ? 'mediaKind' AND (jsonb_typeof(b->'mediaKind')<>'string' OR b->>'mediaKind' NOT IN ('image','audio','video')) THEN RETURN false;END IF;
 END LOOP;
 RETURN true;
END $$;
ALTER TABLE ai_attempts
 ADD COLUMN reference_rule text NOT NULL DEFAULT '' CHECK(reference_rule='' OR reference_rule ~ '^[a-z][a-z0-9-]{1,62}$'),
 ADD COLUMN reference_scope_digest text NOT NULL DEFAULT '' CHECK(reference_scope_digest='' OR reference_scope_digest ~ '^[0-9a-f]{64}$'),
 ADD COLUMN reference_digest text NOT NULL DEFAULT '' CHECK(reference_digest='' OR reference_digest ~ '^[0-9a-f]{64}$'),
 ADD COLUMN reference_bindings jsonb CHECK(reference_bindings IS NULL OR ai_safe_reference_bindings(reference_bindings)),
 ADD CONSTRAINT ai_reference_source CHECK((reference_rule='' AND reference_scope_digest='' AND reference_digest='' AND reference_bindings IS NULL) OR (reference_rule<>'' AND reference_scope_digest<>'' AND reference_digest<>'' AND reference_bindings IS NOT NULL));
-- Existing identity triggers protect these optional columns. Historical rows
-- keep absent proof and are never assigned a new reference rule by migration.
