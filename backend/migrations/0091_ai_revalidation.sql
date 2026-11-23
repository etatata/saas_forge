-- Append-only validation authority; never rewrites the original budget.
CREATE TABLE ai_execution_budget_amendments(
 id uuid PRIMARY KEY,
 budget_reference text NOT NULL REFERENCES ai_execution_budgets(reference),
 evidence_digest text NOT NULL CHECK(evidence_digest ~ '^[0-9a-f]{64}$'),
 reason text NOT NULL CHECK(reason='product-facts-revalidation-v2'),
 expected_calls bigint NOT NULL CHECK(expected_calls>0),
 max_calls bigint NOT NULL CHECK(max_calls=expected_calls+2),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(budget_reference)
);
CREATE TRIGGER ai_execution_budget_amendment_immutable BEFORE UPDATE OR DELETE ON ai_execution_budget_amendments FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_execution_budget_amendment_no_truncate BEFORE TRUNCATE ON ai_execution_budget_amendments FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
CREATE FUNCTION ai_execution_budget_amendment_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE b ai_execution_budgets; used bigint;
BEGIN
 SELECT * INTO STRICT b FROM ai_execution_budgets WHERE reference=NEW.budget_reference FOR UPDATE;
 SELECT b.initial_calls+count(*) INTO used FROM ai_execution_reservations WHERE budget_reference=b.reference;
 IF used<>NEW.expected_calls OR NEW.max_calls<=b.max_calls THEN RAISE EXCEPTION 'AI_BUDGET_AMENDMENT_STALE';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ai_execution_budget_amendment_integrity BEFORE INSERT ON ai_execution_budget_amendments FOR EACH ROW EXECUTE FUNCTION ai_execution_budget_amendment_guard();
ALTER TABLE creation_stage_outputs ADD CONSTRAINT creation_stage_output_validation_source UNIQUE(workspace_id,id);
CREATE TABLE ai_revalidation_artifacts(
 workspace_id uuid NOT NULL,
 attempt_id uuid NOT NULL,
 source_output_id uuid NOT NULL,
 sha256 text NOT NULL CHECK(sha256 ~ '^[0-9a-f]{64}$'),
 byte_size bigint NOT NULL CHECK(byte_size>0 AND byte_size<=268435456),
 kind text NOT NULL CHECK(kind IN ('image','video')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,attempt_id),
 FOREIGN KEY(workspace_id,attempt_id) REFERENCES ai_attempts(workspace_id,id),
 FOREIGN KEY(workspace_id,source_output_id) REFERENCES creation_stage_outputs(workspace_id,id)
);
CREATE TABLE ai_revalidation_reviews(
 workspace_id uuid NOT NULL,
 attempt_id uuid NOT NULL,
 sha256 text NOT NULL CHECK(sha256 ~ '^[0-9a-f]{64}$'),
 evidence_digest text NOT NULL CHECK(evidence_digest ~ '^[0-9a-f]{64}$'),
 rule_version text NOT NULL CHECK(rule_version='product-facts-revalidation-v2'),
 result text NOT NULL CHECK(result IN ('passed','rejected')),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(workspace_id,attempt_id),
 FOREIGN KEY(workspace_id,attempt_id) REFERENCES ai_revalidation_artifacts(workspace_id,attempt_id)
);
CREATE TRIGGER ai_revalidation_artifact_immutable BEFORE UPDATE OR DELETE ON ai_revalidation_artifacts FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_revalidation_artifact_no_truncate BEFORE TRUNCATE ON ai_revalidation_artifacts FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_revalidation_review_immutable BEFORE UPDATE OR DELETE ON ai_revalidation_reviews FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_revalidation_review_no_truncate BEFORE TRUNCATE ON ai_revalidation_reviews FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
CREATE OR REPLACE FUNCTION ai_execution_reservation_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE budget ai_execution_budgets; attempt ai_attempts; used_micros numeric; used_calls bigint;
BEGIN
 SELECT * INTO STRICT budget FROM ai_execution_budgets WHERE reference=NEW.budget_reference FOR UPDATE;
 SELECT * INTO STRICT attempt FROM ai_attempts WHERE workspace_id=NEW.workspace_id AND id=NEW.attempt_id;
 IF (attempt.provider,attempt.account_ref,attempt.region) IS DISTINCT FROM (budget.provider,budget.account_ref,budget.region) THEN
  RAISE EXCEPTION 'AI_EXECUTION_ACCOUNT_MISMATCH';
 END IF;
 SELECT budget.initial_micros+COALESCE(sum(micros),0),budget.initial_calls+count(*) INTO used_micros,used_calls FROM ai_execution_reservations WHERE budget_reference=budget.reference;
 IF used_micros+NEW.micros>budget.limit_micros OR used_calls>=GREATEST(budget.max_calls,COALESCE((SELECT max(max_calls) FROM ai_execution_budget_amendments WHERE budget_reference=budget.reference),budget.max_calls)) THEN
  RAISE EXCEPTION 'AI_EXECUTION_BUDGET_EXHAUSTED';
 END IF;
 RETURN NEW;
END $$;

CREATE FUNCTION ai_revalidation_artifact_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM ai_attempts a JOIN creation_stage_outputs o ON o.workspace_id=a.workspace_id AND o.job_id=a.job_id JOIN ai_attempts original ON original.workspace_id=o.workspace_id AND original.id=o.attempt_id JOIN creation_stage_publications p ON p.workspace_id=o.workspace_id AND p.output_id=o.id WHERE a.workspace_id=NEW.workspace_id AND a.id=NEW.attempt_id AND a.attempt_number=2 AND original.attempt_number=1 AND o.id=NEW.source_output_id AND a.model=original.model AND a.capability_version_id=original.capability_version_id AND a.tier_version_id=original.tier_version_id AND ((o.kind='keyframe' AND NEW.kind='image') OR (o.kind='video' AND NEW.kind='video'))) THEN RAISE EXCEPTION 'AI_REVALIDATION_SOURCE_MISMATCH';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ai_revalidation_artifact_integrity BEFORE INSERT ON ai_revalidation_artifacts FOR EACH ROW EXECUTE FUNCTION ai_revalidation_artifact_guard();
CREATE FUNCTION ai_revalidation_review_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS(SELECT 1 FROM ai_revalidation_artifacts WHERE workspace_id=NEW.workspace_id AND attempt_id=NEW.attempt_id AND sha256=NEW.sha256 AND kind='image') THEN RAISE EXCEPTION 'AI_REVALIDATION_REVIEW_MISMATCH';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ai_revalidation_review_integrity BEFORE INSERT ON ai_revalidation_reviews FOR EACH ROW EXECUTE FUNCTION ai_revalidation_review_guard();
