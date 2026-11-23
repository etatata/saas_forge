-- Resolve an accepted repair cancellation only after a known native terminal
-- result. Ordinary paid cancellation and unknown-risk timing stay unchanged.
CREATE OR REPLACE FUNCTION ai_execution_control_event_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE v ai_execution_control_status; slots integer; active_count bigint; uncertain boolean; sent bigint; expected_next timestamptz;
BEGIN
 PERFORM 1 FROM ai_attempts WHERE workspace_id=NEW.workspace_id AND id=NEW.attempt_id FOR UPDATE;
 SELECT * INTO STRICT v FROM ai_execution_control_status WHERE workspace_id=NEW.workspace_id AND attempt_id=NEW.attempt_id;
 PERFORM pg_advisory_xact_lock(hashtextextended('ai-account:'||v.provider||':'||v.account_ref||':'||v.region,0));
 IF v.close_reason<>'' OR NEW.occurred_at<v.enqueued_at OR NEW.occurred_at>clock_timestamp() OR NEW.occurred_at<v.last_event_at OR
 NEW.micros>(SELECT limit_micros FROM ai_execution_budgets WHERE reference=v.budget_reference) THEN RAISE EXCEPTION 'AI_EXECUTION_CONTROL_TRANSITION_INVALID'; END IF;
 SELECT count(*) INTO sent FROM ai_execution_control_status x WHERE x.workspace_id=v.workspace_id AND x.billing_unit_id=v.billing_unit_id AND x.capability_code=v.capability_code AND x.item_key=v.item_key AND x.admitted_at IS NOT NULL AND x.attempt_id<>v.attempt_id;
 CASE NEW.kind
 WHEN 'admitted' THEN
  SELECT account_slots INTO STRICT slots FROM ai_execution_control_accounts WHERE provider=v.provider AND account_ref=v.account_ref AND region=v.region;
  SELECT count(*),COALESCE(bool_or(state='unknown' OR (state='submitting' AND prepared_at<clock_timestamp()-interval '5 minutes')),false) INTO active_count,uncertain FROM ai_execution_active_attempts(v.provider,v.account_ref,v.region);
  IF NEW.operation<>'submit' OR v.admitted_at IS NOT NULL OR v.native_state<>'' OR v.cancel_requested OR sent>=v.max_attempts OR uncertain OR active_count>=slots OR ai_execution_control_next(v.provider,v.account_ref,v.region) IS DISTINCT FROM v.attempt_id THEN RAISE EXCEPTION 'AI_EXECUTION_ADMISSION_INVALID'; END IF;
 WHEN 'queue_wait' THEN
  expected_next:=LEAST(NEW.occurred_at+LEAST(v.backoff_max_us::numeric,v.backoff_initial_us*power(2::numeric,LEAST(v.queue_checks,16)))::bigint*interval '1 microsecond',v.enqueued_at+v.queue_wait_us*interval '1 microsecond');
  IF NEW.next_check_at IS DISTINCT FROM expected_next OR v.admitted_at IS NOT NULL OR v.cancel_requested OR v.queue_checks>=v.max_checks OR NEW.occurred_at>=v.enqueued_at+v.queue_wait_us*interval '1 microsecond' OR NEW.occurred_at<v.next_check_at OR NEW.next_check_at>v.enqueued_at+v.queue_wait_us*interval '1 microsecond' THEN RAISE EXCEPTION 'AI_EXECUTION_QUEUE_WAIT_INVALID'; END IF;
 WHEN 'query' THEN
  expected_next:=LEAST(NEW.occurred_at+LEAST(v.backoff_max_us::numeric,v.backoff_initial_us*power(2::numeric,LEAST(v.query_checks,16)))::bigint*interval '1 microsecond',v.admitted_at+v.risk_wait_us*interval '1 microsecond',CASE WHEN v.business_timed_out THEN v.admitted_at+v.risk_wait_us*interval '1 microsecond' ELSE v.admitted_at+v.external_wait_us*interval '1 microsecond' END);
  IF NEW.next_check_at IS DISTINCT FROM expected_next OR NEW.operation<>'query' OR v.admitted_at IS NULL OR NOT v.query_supported OR v.native_state NOT IN ('submitting','accepted','unknown') OR v.query_checks>=v.max_checks OR NEW.occurred_at<v.next_check_at OR NEW.occurred_at>=v.admitted_at+v.risk_wait_us*interval '1 microsecond' OR NEW.next_check_at>v.admitted_at+v.risk_wait_us*interval '1 microsecond' OR NOT EXISTS(SELECT 1 FROM ai_attempt_external_ids WHERE workspace_id=v.workspace_id AND attempt_id=v.attempt_id) THEN RAISE EXCEPTION 'AI_EXECUTION_QUERY_INVALID'; END IF;
 WHEN 'cancel_requested' THEN
  IF NEW.operation<>'cancel' OR v.cancel_requested OR v.native_state IN ('succeeded','failed','rejected') THEN RAISE EXCEPTION 'AI_EXECUTION_CANCEL_REQUEST_INVALID'; END IF;
 WHEN 'business_timeout' THEN
  IF v.admitted_at IS NULL OR v.business_timed_out OR (v.native_state IN ('succeeded','failed','rejected') AND v.native_observed_at<v.admitted_at+v.external_wait_us*interval '1 microsecond') OR NEW.occurred_at<v.admitted_at+v.external_wait_us*interval '1 microsecond' THEN RAISE EXCEPTION 'AI_EXECUTION_BUSINESS_TIMEOUT_INVALID'; END IF;
 WHEN 'canceled' THEN
  IF NOT v.cancel_requested OR ((v.admitted_at IS NOT NULL OR v.native_state<>'') AND NOT (
   v.admitted_at IS NOT NULL AND v.native_state IN ('succeeded','failed','rejected')
   AND EXISTS(SELECT 1 FROM ai_attempts attempt JOIN workflow_runs run ON run.workspace_id=attempt.workspace_id AND run.id=attempt.run_id
    WHERE attempt.workspace_id=v.workspace_id AND attempt.id=v.attempt_id AND run.funding_kind='platform_repair')
  )) THEN RAISE EXCEPTION 'AI_EXECUTION_CANCEL_INVALID'; END IF;
 WHEN 'queue_expired' THEN
  IF v.admitted_at IS NOT NULL OR (NEW.occurred_at<v.enqueued_at+v.queue_wait_us*interval '1 microsecond' AND v.queue_checks<v.max_checks) THEN RAISE EXCEPTION 'AI_EXECUTION_QUEUE_CLOSE_INVALID'; END IF;
 WHEN 'attempt_limit' THEN
  IF v.admitted_at IS NOT NULL OR sent<v.max_attempts THEN RAISE EXCEPTION 'AI_EXECUTION_ATTEMPT_LIMIT_INVALID'; END IF;
 WHEN 'scope_closed' THEN
  IF v.admitted_at IS NOT NULL OR NOT EXISTS(SELECT 1 FROM ai_execution_control_status x WHERE x.workspace_id=v.workspace_id AND x.billing_unit_id=v.billing_unit_id AND x.capability_code=v.capability_code AND x.item_key=v.item_key AND x.attempt_id<>v.attempt_id AND x.close_reason<>'') THEN RAISE EXCEPTION 'AI_EXECUTION_SCOPE_CLOSE_INVALID'; END IF;
 WHEN 'risk_closed' THEN
  IF v.admitted_at IS NULL OR (v.native_state NOT IN ('submitting','accepted','unknown') AND NOT (v.native_state IN ('succeeded','failed','rejected') AND v.native_observed_at>=v.admitted_at+v.risk_wait_us*interval '1 microsecond')) OR NEW.occurred_at<v.admitted_at+v.risk_wait_us*interval '1 microsecond' THEN RAISE EXCEPTION 'AI_EXECUTION_RISK_CLOSE_INVALID'; END IF;
 ELSE RAISE EXCEPTION 'AI_EXECUTION_CONTROL_TRANSITION_INVALID';
 END CASE;
 RETURN NEW;
END $$;
