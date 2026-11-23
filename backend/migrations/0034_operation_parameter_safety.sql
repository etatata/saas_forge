-- Seed configuration belongs to the system, so a first deployment does not depend
-- on an admin account having been provisioned before migrations run.
ALTER TABLE platform_operation_parameter_versions ALTER COLUMN created_by DROP NOT NULL;
ALTER TABLE platform_operation_parameter_versions DROP CONSTRAINT platform_operation_parameter_versions_check;
ALTER TABLE platform_operation_parameter_versions ADD CONSTRAINT operation_parameter_publication_actor CHECK (
 (state='draft' AND created_by IS NOT NULL AND published_by IS NULL AND published_at IS NULL)
 OR (state='published' AND published_at IS NOT NULL AND
   (published_by IS NOT NULL OR (created_by IS NULL AND reason='initial design seed')))
);
ALTER TABLE platform_operation_parameter_versions ADD COLUMN base_version integer NOT NULL DEFAULT 1 CHECK(base_version>0);

-- Reconstruct the base of existing drafts without changing their content or
-- publication facts. Migration holds an exclusive table lock; restore the guard
-- before allowing application traffic to resume.
ALTER TABLE platform_operation_parameter_versions DISABLE TRIGGER immutable_operation_parameter_versions;
UPDATE platform_operation_parameter_versions draft SET base_version=COALESCE((
 SELECT max(live.version) FROM platform_operation_parameter_versions live
 WHERE live.parameter_key=draft.parameter_key AND live.state='published'
 AND live.version<draft.version AND live.published_at<=draft.created_at
),1) WHERE draft.state='draft';
ALTER TABLE platform_operation_parameter_versions ENABLE TRIGGER immutable_operation_parameter_versions;

INSERT INTO platform_operation_parameter_versions(id,parameter_key,version,state,value,reason,created_at,published_at)
SELECT gen_random_uuid(),v.key,1,'published',v.value::jsonb,'initial design seed',now(),now()
FROM (VALUES
 ('minimum_margin_ratio','0.30'),('retry_multiplier','1.3'),('credit_reference_price_cny','0.10'),
 ('marketing_regeneration','{"script":2,"storyboard":2,"storyboardImage":1,"voicePreview":1,"shotVideo":0}'),
 ('member_fee_limit_single','500'),('member_fee_limit_monthly','5000'),('user_inactive_timeout_hours','72'),('user_inactive_reminder_hours','24')
) v(key,value)
ON CONFLICT(parameter_key,version) DO NOTHING;
