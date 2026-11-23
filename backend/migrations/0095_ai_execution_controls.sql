-- Local dispositions never rewrite native observations or release cost holds.
CREATE TABLE ai_execution_control_accounts (
 provider text NOT NULL, account_ref text NOT NULL, region text NOT NULL,
 account_slots integer NOT NULL, queue_limit integer NOT NULL CHECK(queue_limit BETWEEN 1 AND 1000),
 workspace_slots integer NOT NULL CHECK(workspace_slots BETWEEN 1 AND account_slots),
 PRIMARY KEY(provider,account_ref,region),
 UNIQUE(provider,account_ref,region,queue_limit,workspace_slots),
 FOREIGN KEY(provider,account_ref,region,account_slots) REFERENCES ai_execution_accounts(provider,account_ref,region,slots)
);
CREATE TABLE ai_execution_control_policies (
 reference text PRIMARY KEY,
 provider text NOT NULL, account_ref text NOT NULL, region text NOT NULL,
 version text NOT NULL CHECK(version='execution-control-v1'),
 queue_limit integer NOT NULL, workspace_slots integer NOT NULL,
 max_attempts bigint NOT NULL CHECK(max_attempts BETWEEN 1 AND 2),
 max_checks bigint NOT NULL CHECK(max_checks BETWEEN 1 AND 10000),
 queue_wait_us bigint NOT NULL CHECK(queue_wait_us BETWEEN 1000 AND 900000000),
 external_wait_us bigint NOT NULL CHECK(external_wait_us BETWEEN 1000 AND 1800000000),
 risk_wait_us bigint NOT NULL CHECK(risk_wait_us BETWEEN external_wait_us AND 86400000000),
 backoff_initial_us bigint NOT NULL CHECK(backoff_initial_us BETWEEN 1000 AND 60000000),
 backoff_max_us bigint NOT NULL CHECK(backoff_max_us BETWEEN backoff_initial_us AND 60000000),
 FOREIGN KEY(reference,provider,account_ref,region) REFERENCES ai_execution_budgets(reference,provider,account_ref,region),
 FOREIGN KEY(provider,account_ref,region,queue_limit,workspace_slots) REFERENCES ai_execution_control_accounts(provider,account_ref,region,queue_limit,workspace_slots)
);
CREATE TABLE ai_execution_control_entries (
 workspace_id uuid NOT NULL, attempt_id uuid NOT NULL,
 budget_reference text NOT NULL REFERENCES ai_execution_control_policies(reference),
 item_key text NOT NULL CHECK(item_key ~ '^[A-Za-z0-9_-]{1,64}$'),
 query_supported boolean NOT NULL, enqueued_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,attempt_id),
 FOREIGN KEY(workspace_id,attempt_id) REFERENCES ai_attempts(workspace_id,id)
);
CREATE INDEX ai_execution_control_entry_account_queue ON ai_execution_control_entries(budget_reference,enqueued_at,attempt_id);
CREATE TABLE ai_execution_control_events (
 id uuid PRIMARY KEY, ordinal bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
 workspace_id uuid NOT NULL, attempt_id uuid NOT NULL,
 kind text NOT NULL CHECK(kind IN ('admitted','queue_wait','query','cancel_requested','business_timeout','canceled','queue_expired','attempt_limit','risk_closed','scope_closed')),
 operation text NOT NULL CHECK(operation IN ('advance','submit','query','cancel')),
 micros bigint NOT NULL CHECK(micros>=0),
 occurred_at timestamptz NOT NULL, next_check_at timestamptz,
 UNIQUE(id,workspace_id,attempt_id,kind,occurred_at),
 FOREIGN KEY(workspace_id,attempt_id) REFERENCES ai_execution_control_entries(workspace_id,attempt_id),
 CHECK((operation='submit' AND micros>0) OR (operation<>'submit' AND micros=0)),
 CHECK((kind IN ('queue_wait','query') AND next_check_at IS NOT NULL AND next_check_at>occurred_at) OR (kind NOT IN ('queue_wait','query') AND next_check_at IS NULL))
);
CREATE INDEX ai_execution_control_events_attempt ON ai_execution_control_events(workspace_id,attempt_id,ordinal);
CREATE UNIQUE INDEX ai_execution_control_one_admission ON ai_execution_control_events(workspace_id,attempt_id) WHERE kind='admitted';
CREATE UNIQUE INDEX ai_execution_control_one_closure ON ai_execution_control_events(workspace_id,attempt_id) WHERE kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed');
CREATE TABLE ai_execution_control_outbox (
 event_id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL, attempt_id uuid NOT NULL, kind text NOT NULL CHECK(kind IN ('cancel_requested','business_timeout','canceled','queue_expired','attempt_limit','risk_closed','scope_closed')),
 occurred_at timestamptz NOT NULL,
 FOREIGN KEY(event_id,workspace_id,attempt_id,kind,occurred_at) REFERENCES ai_execution_control_events(id,workspace_id,attempt_id,kind,occurred_at),
 FOREIGN KEY(workspace_id,attempt_id) REFERENCES ai_execution_control_entries(workspace_id,attempt_id)
);

CREATE VIEW ai_execution_control_status AS
SELECT t.*,a.billing_unit_id,a.capability_code,a.provider,a.account_ref,a.region,
 p.queue_limit,p.workspace_slots,p.max_attempts,p.max_checks,p.queue_wait_us,p.external_wait_us,p.risk_wait_us,p.backoff_initial_us,p.backoff_max_us,
 e.admitted_at,e.queue_checks,e.query_checks,e.cancel_requested,e.business_timed_out,e.close_reason,e.last_turn,e.last_event_at,
 (SELECT x.next_check_at FROM ai_execution_control_events x WHERE x.workspace_id=t.workspace_id AND x.attempt_id=t.attempt_id AND x.kind IN ('admitted','queue_wait','query') ORDER BY x.ordinal DESC LIMIT 1) AS next_check_at,
 (SELECT x.observed_at FROM ai_submission_observations x WHERE x.workspace_id=t.workspace_id AND x.attempt_id=t.attempt_id ORDER BY sequence DESC LIMIT 1) AS native_observed_at,
 COALESCE((SELECT x.state FROM ai_submission_observations x WHERE x.workspace_id=t.workspace_id AND x.attempt_id=t.attempt_id ORDER BY sequence DESC LIMIT 1),'') AS native_state
FROM ai_execution_control_entries t
JOIN ai_attempts a ON a.workspace_id=t.workspace_id AND a.id=t.attempt_id
JOIN ai_execution_control_policies p ON p.reference=t.budget_reference
LEFT JOIN LATERAL (
 SELECT max(occurred_at) FILTER(WHERE kind='admitted') AS admitted_at,
 count(*) FILTER(WHERE kind='queue_wait') AS queue_checks,count(*) FILTER(WHERE kind='query') AS query_checks,
 COALESCE(bool_or(kind='cancel_requested'),false) AS cancel_requested,
 COALESCE(bool_or(kind='business_timeout'),false) AS business_timed_out,
 COALESCE(max(kind) FILTER(WHERE kind IN ('canceled','queue_expired','attempt_limit','risk_closed','scope_closed')),'') AS close_reason,
 COALESCE(max(ordinal) FILTER(WHERE kind='admitted'),0) AS last_turn,max(occurred_at) AS last_event_at
 FROM ai_execution_control_events x WHERE x.workspace_id=t.workspace_id AND x.attempt_id=t.attempt_id
) e ON true;

CREATE FUNCTION ai_execution_active_attempts(p text,acc text,reg text)
RETURNS TABLE(workspace_id uuid,attempt_id uuid,state text,prepared_at timestamptz) LANGUAGE sql AS $$
 SELECT a.workspace_id,a.id,COALESCE(x.state,'submitting'),a.prepared_at FROM ai_attempts a
 JOIN ai_execution_reservations r ON r.workspace_id=a.workspace_id AND r.attempt_id=a.id
 LEFT JOIN LATERAL(SELECT o.state FROM ai_submission_observations o WHERE o.workspace_id=a.workspace_id AND o.attempt_id=a.id ORDER BY o.sequence DESC LIMIT 1)x ON true
 WHERE a.provider=p AND a.account_ref=acc AND a.region=reg AND COALESCE(x.state,'submitting') IN ('submitting','accepted','unknown')
 AND NOT EXISTS(SELECT 1 FROM ai_execution_control_events c WHERE c.workspace_id=a.workspace_id AND c.attempt_id=a.id AND c.kind='risk_closed')
$$;

CREATE FUNCTION ai_execution_control_next(p text,acc text,reg text) RETURNS uuid LANGUAGE sql AS $$
 SELECT x.attempt_id FROM ai_execution_control_status x
 WHERE x.provider=p AND x.account_ref=acc AND x.region=reg AND x.admitted_at IS NULL AND x.close_reason='' AND NOT x.cancel_requested
 AND NOT EXISTS(SELECT 1 FROM ai_execution_control_status z WHERE z.workspace_id=x.workspace_id AND z.billing_unit_id=x.billing_unit_id AND z.capability_code=x.capability_code AND z.item_key=x.item_key AND z.close_reason<>'')
 AND x.queue_checks<x.max_checks AND x.enqueued_at+x.queue_wait_us*interval '1 microsecond'>clock_timestamp()
 AND (x.next_check_at IS NULL OR x.next_check_at<=clock_timestamp())
 AND (SELECT count(*) FROM ai_execution_active_attempts(p,acc,reg) z WHERE z.workspace_id=x.workspace_id)<x.workspace_slots
 AND (SELECT count(*) FROM ai_execution_control_status y WHERE y.workspace_id=x.workspace_id AND y.billing_unit_id=x.billing_unit_id AND y.capability_code=x.capability_code AND y.item_key=x.item_key AND y.admitted_at IS NOT NULL)<x.max_attempts
 ORDER BY COALESCE((SELECT max(y.last_turn) FROM ai_execution_control_status y WHERE y.provider=p AND y.account_ref=acc AND y.region=reg AND y.workspace_id=x.workspace_id),0),x.enqueued_at,x.attempt_id LIMIT 1
$$;

CREATE FUNCTION ai_execution_control_entry_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE a ai_attempts; p ai_execution_control_policies;
BEGIN
 SELECT * INTO STRICT a FROM ai_attempts WHERE workspace_id=NEW.workspace_id AND id=NEW.attempt_id FOR UPDATE;
 SELECT * INTO STRICT p FROM ai_execution_control_policies WHERE reference=NEW.budget_reference;
 PERFORM pg_advisory_xact_lock(hashtextextended('ai-account:'||p.provider||':'||p.account_ref||':'||p.region,0));
 IF (a.provider,a.account_ref,a.region) IS DISTINCT FROM (p.provider,p.account_ref,p.region) OR a.attempt_number>p.max_attempts OR
 (NEW.query_supported AND a.capability_code<>'video.image_to_video') OR NEW.enqueued_at<a.prepared_at OR NEW.enqueued_at>clock_timestamp() OR
 EXISTS(SELECT 1 FROM ai_submission_observations WHERE workspace_id=a.workspace_id AND attempt_id=a.id) OR
 EXISTS(SELECT 1 FROM ai_attempt_external_ids WHERE workspace_id=a.workspace_id AND attempt_id=a.id) OR
 EXISTS(SELECT 1 FROM ai_execution_reservations WHERE workspace_id=a.workspace_id AND attempt_id=a.id) THEN RAISE EXCEPTION 'AI_EXECUTION_CONTROL_SCOPE_INVALID'; END IF;
 IF (SELECT count(*) FROM ai_execution_control_status x WHERE x.provider=p.provider AND x.account_ref=p.account_ref AND x.region=p.region AND x.admitted_at IS NULL AND x.close_reason='' AND x.enqueued_at+x.queue_wait_us*interval '1 microsecond'>clock_timestamp())>=p.queue_limit THEN RAISE EXCEPTION 'AI_EXECUTION_QUEUE_FULL'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ai_execution_control_entry_integrity BEFORE INSERT ON ai_execution_control_entries FOR EACH ROW EXECUTE FUNCTION ai_execution_control_entry_guard();

CREATE FUNCTION ai_execution_control_event_guard() RETURNS trigger LANGUAGE plpgsql AS $$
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
  IF v.admitted_at IS NOT NULL OR v.native_state<>'' OR NOT v.cancel_requested THEN RAISE EXCEPTION 'AI_EXECUTION_CANCEL_INVALID'; END IF;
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
CREATE TRIGGER ai_execution_control_event_integrity BEFORE INSERT ON ai_execution_control_events FOR EACH ROW EXECUTE FUNCTION ai_execution_control_event_guard();

CREATE FUNCTION ai_execution_control_publish() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.kind IN ('cancel_requested','business_timeout','canceled','queue_expired','attempt_limit','risk_closed','scope_closed') THEN
  INSERT INTO ai_execution_control_outbox(event_id,workspace_id,attempt_id,kind,occurred_at) VALUES(NEW.id,NEW.workspace_id,NEW.attempt_id,NEW.kind,NEW.occurred_at);
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ai_execution_control_event_outbox AFTER INSERT ON ai_execution_control_events FOR EACH ROW EXECUTE FUNCTION ai_execution_control_publish();

CREATE FUNCTION ai_execution_control_admission_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.kind='admitted' AND (NOT EXISTS(SELECT 1 FROM ai_execution_reservations WHERE workspace_id=NEW.workspace_id AND attempt_id=NEW.attempt_id AND micros=NEW.micros) OR NOT EXISTS(SELECT 1 FROM ai_submission_observations WHERE workspace_id=NEW.workspace_id AND attempt_id=NEW.attempt_id AND state='submitting')) THEN RAISE EXCEPTION 'AI_EXECUTION_ADMISSION_INCOMPLETE'; END IF;
 RETURN NEW;
END $$;
CREATE CONSTRAINT TRIGGER ai_execution_control_admission_atomic AFTER INSERT ON ai_execution_control_events DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION ai_execution_control_admission_complete();

CREATE FUNCTION ai_execution_control_native_gate() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE a ai_attempts; expected_ref text;
BEGIN
 IF TG_TABLE_NAME='ai_submission_observations' THEN
  IF NEW.state<>'submitting' THEN RETURN NEW; END IF;
 ELSE
  expected_ref:=NEW.budget_reference;
 END IF;
 SELECT * INTO STRICT a FROM ai_attempts WHERE workspace_id=NEW.workspace_id AND id=NEW.attempt_id;
 IF EXISTS(SELECT 1 FROM ai_execution_control_accounts WHERE provider=a.provider AND account_ref=a.account_ref AND region=a.region) AND NOT EXISTS(SELECT 1 FROM ai_execution_control_status x WHERE x.workspace_id=a.workspace_id AND x.attempt_id=a.id AND x.admitted_at IS NOT NULL AND x.close_reason='' AND NOT x.cancel_requested AND (expected_ref IS NULL OR x.budget_reference=expected_ref)) THEN RAISE EXCEPTION 'AI_EXECUTION_CONTROL_REQUIRED'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ai_execution_control_submission_gate BEFORE INSERT ON ai_submission_observations FOR EACH ROW EXECUTE FUNCTION ai_execution_control_native_gate();
CREATE TRIGGER ai_execution_control_reservation_gate BEFORE INSERT ON ai_execution_reservations FOR EACH ROW EXECUTE FUNCTION ai_execution_control_native_gate();

DO $$ DECLARE tbl text; BEGIN
 FOREACH tbl IN ARRAY ARRAY['ai_execution_control_accounts','ai_execution_control_policies','ai_execution_control_entries','ai_execution_control_events','ai_execution_control_outbox'] LOOP
  EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION ai_preserve_identity()',tbl||'_immutable',tbl);
  EXECUTE format('CREATE TRIGGER %I BEFORE TRUNCATE ON %I FOR EACH STATEMENT EXECUTE FUNCTION ai_preserve_identity()',tbl||'_no_truncate',tbl);
 END LOOP;
END $$;
