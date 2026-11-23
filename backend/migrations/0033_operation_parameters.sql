CREATE TABLE platform_operation_parameter_versions (
 id uuid PRIMARY KEY,
 parameter_key text NOT NULL CHECK(parameter_key IN ('minimum_margin_ratio','retry_multiplier','credit_reference_price_cny','marketing_regeneration','member_fee_limit_single','member_fee_limit_monthly','user_inactive_timeout_hours','user_inactive_reminder_hours')),
 version integer NOT NULL CHECK(version>0),
 state text NOT NULL CHECK(state IN ('draft','published')),
 value jsonb NOT NULL CHECK(jsonb_typeof(value) IN ('number','object')),
 reason text NOT NULL CHECK(char_length(btrim(reason)) BETWEEN 1 AND 500),
 created_by uuid NOT NULL REFERENCES admin_users(id),
 created_at timestamptz NOT NULL,
 published_by uuid REFERENCES admin_users(id),
 published_at timestamptz,
 UNIQUE(parameter_key,version),
 CHECK((state='draft' AND published_by IS NULL AND published_at IS NULL) OR (state='published' AND published_by IS NOT NULL AND published_at IS NOT NULL))
);
CREATE FUNCTION guard_operation_parameter_version() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR OLD.state<>'draft' OR (to_jsonb(NEW)-'state'-'published_by'-'published_at') IS DISTINCT FROM (to_jsonb(OLD)-'state'-'published_by'-'published_at') THEN RAISE EXCEPTION 'operation parameter versions are immutable'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER immutable_operation_parameter_versions BEFORE UPDATE OR DELETE ON platform_operation_parameter_versions FOR EACH ROW EXECUTE FUNCTION guard_operation_parameter_version();

-- Seed values confirmed in design.md; they are current published versions, not code constants.
INSERT INTO platform_operation_parameter_versions(id,parameter_key,version,state,value,reason,created_by,created_at,published_by,published_at)
SELECT gen_random_uuid(), v.key, 1, 'published', v.value::jsonb, 'initial design seed', a.id, now(), a.id, now()
FROM (VALUES
 ('minimum_margin_ratio','0.30'),('retry_multiplier','1.3'),('credit_reference_price_cny','0.10'),
 ('marketing_regeneration','{"script":2,"storyboard":2,"storyboardImage":1,"voicePreview":1,"shotVideo":0}'),
 ('member_fee_limit_single','500'),('member_fee_limit_monthly','5000'),('user_inactive_timeout_hours','72'),('user_inactive_reminder_hours','24')
) v(key,value) CROSS JOIN LATERAL (SELECT id FROM admin_users ORDER BY created_at,id LIMIT 1) a;
