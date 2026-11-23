CREATE TABLE ai_execution_accounts (
 provider text NOT NULL,
 account_ref text NOT NULL,
 region text NOT NULL,
 slots integer NOT NULL CHECK(slots BETWEEN 1 AND 100),
 PRIMARY KEY(provider,account_ref,region),
 UNIQUE(provider,account_ref,region,slots)
);
CREATE TRIGGER ai_execution_account_immutable BEFORE UPDATE OR DELETE ON ai_execution_accounts FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_execution_account_no_truncate BEFORE TRUNCATE ON ai_execution_accounts FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
CREATE TABLE ai_execution_budgets (
 profile_digest text NOT NULL CHECK(profile_digest='' OR profile_digest ~ '^[0-9a-f]{64}$'),
 reference text PRIMARY KEY CHECK(reference ~ '^[a-z0-9][a-z0-9-]{1,62}$'),
 limit_micros bigint NOT NULL CHECK(limit_micros>0 AND limit_micros<=1000000000000),
 initial_micros bigint NOT NULL CHECK(initial_micros>=0 AND initial_micros<=limit_micros),
 max_calls bigint NOT NULL CHECK(max_calls>0 AND max_calls<=1000000),
 initial_calls bigint NOT NULL CHECK(initial_calls>=0 AND initial_calls<=max_calls),
 account_slots integer NOT NULL CHECK(account_slots BETWEEN 1 AND 100),
 provider text NOT NULL,
 account_ref text NOT NULL,
 region text NOT NULL,
 UNIQUE(reference,provider,account_ref,region),
 FOREIGN KEY(provider,account_ref,region,account_slots) REFERENCES ai_execution_accounts(provider,account_ref,region,slots)
);
CREATE TABLE ai_execution_reservations (
 workspace_id uuid NOT NULL,
 attempt_id uuid NOT NULL,
 budget_reference text NOT NULL REFERENCES ai_execution_budgets(reference),
 micros bigint NOT NULL CHECK(micros>0),
 PRIMARY KEY(workspace_id,attempt_id),
 FOREIGN KEY(workspace_id,attempt_id) REFERENCES ai_attempts(workspace_id,id)
);
CREATE TRIGGER ai_execution_budget_immutable BEFORE UPDATE OR DELETE ON ai_execution_budgets FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_execution_budget_no_truncate BEFORE TRUNCATE ON ai_execution_budgets FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_execution_reservation_immutable BEFORE UPDATE OR DELETE ON ai_execution_reservations FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity();
CREATE TRIGGER ai_execution_reservation_no_truncate BEFORE TRUNCATE ON ai_execution_reservations FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity();
CREATE INDEX ai_execution_reservations_budget ON ai_execution_reservations(budget_reference);

CREATE FUNCTION ai_execution_reservation_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE budget ai_execution_budgets; attempt ai_attempts; used_micros numeric; used_calls bigint;
BEGIN
 SELECT * INTO STRICT budget FROM ai_execution_budgets WHERE reference=NEW.budget_reference FOR UPDATE;
 SELECT * INTO STRICT attempt FROM ai_attempts WHERE workspace_id=NEW.workspace_id AND id=NEW.attempt_id;
 IF (attempt.provider,attempt.account_ref,attempt.region) IS DISTINCT FROM (budget.provider,budget.account_ref,budget.region) THEN
  RAISE EXCEPTION 'AI_EXECUTION_ACCOUNT_MISMATCH';
 END IF;
 SELECT budget.initial_micros+COALESCE(sum(micros),0),budget.initial_calls+count(*) INTO used_micros,used_calls FROM ai_execution_reservations WHERE budget_reference=budget.reference;
 IF used_micros+NEW.micros>budget.limit_micros OR used_calls>=budget.max_calls THEN
  RAISE EXCEPTION 'AI_EXECUTION_BUDGET_EXHAUSTED';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ai_execution_reservation_integrity BEFORE INSERT ON ai_execution_reservations FOR EACH ROW EXECUTE FUNCTION ai_execution_reservation_guard();
