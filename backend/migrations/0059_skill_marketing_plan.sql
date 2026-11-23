-- The plan is part of the existing append-only skill version. Historical
-- versions stay without a plan and cannot create a first marketing quote.
ALTER TABLE platform_skill_versions ADD COLUMN marketing_plan jsonb;
ALTER TABLE platform_skill_versions ADD CONSTRAINT skill_marketing_plan_object
 CHECK (marketing_plan IS NULL OR jsonb_typeof(marketing_plan)='object');
