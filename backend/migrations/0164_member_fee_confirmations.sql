CREATE TABLE billing_member_fee_periods (
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 user_id uuid NOT NULL REFERENCES merchant_users(id),
 month_start date NOT NULL CHECK(EXTRACT(DAY FROM month_start)=1),
 PRIMARY KEY(workspace_id,user_id,month_start)
);

CREATE TABLE billing_member_fee_confirmations (
 workspace_id uuid NOT NULL, user_id uuid NOT NULL, month_start date NOT NULL,
 reservation_id uuid PRIMARY KEY REFERENCES billing_reservations(id),
 unit_id uuid NOT NULL,
 amount bigint NOT NULL CHECK(amount>0),
 single_limit bigint NOT NULL CHECK(single_limit>=amount),
 monthly_limit bigint NOT NULL CHECK(monthly_limit>=amount),
 settings_revision bigint NOT NULL CHECK(settings_revision>=0),
 single_parameter_version bigint NOT NULL CHECK(single_parameter_version>=0),
 monthly_parameter_version bigint NOT NULL CHECK(monthly_parameter_version>=0),
 confirmed_at timestamptz NOT NULL,
 FOREIGN KEY(workspace_id,user_id,month_start) REFERENCES billing_member_fee_periods(workspace_id,user_id,month_start),
 FOREIGN KEY(workspace_id,unit_id) REFERENCES billing_units(workspace_id,id),
 CHECK(month_start=date_trunc('month',confirmed_at AT TIME ZONE 'Asia/Shanghai')::date)
);
CREATE INDEX billing_member_fee_confirmations_period ON billing_member_fee_confirmations(workspace_id,user_id,month_start);

CREATE FUNCTION billing_member_fee_usage(wid uuid, member uuid, month date) RETURNS numeric LANGUAGE sql STABLE AS $$
 SELECT COALESCE(sum(c.amount-COALESCE(returns.amount,0)),0)
 FROM billing_member_fee_confirmations c
 LEFT JOIN LATERAL (
  SELECT sum(l.amount) AS amount FROM billing_ledger l
   WHERE l.workspace_id=c.workspace_id AND l.reservation_id=c.reservation_id AND l.billing_unit_id=c.unit_id
   AND l.kind IN ('generation_release','generation_refund')
 ) returns ON true
 WHERE c.workspace_id=wid AND c.user_id=member AND c.month_start=month
$$;

CREATE FUNCTION billing_validate_member_fee_confirmation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM 1 FROM billing_member_fee_periods p
  WHERE p.workspace_id=NEW.workspace_id AND p.user_id=NEW.user_id AND p.month_start=NEW.month_start FOR UPDATE;
 IF NOT FOUND OR billing_member_fee_usage(NEW.workspace_id,NEW.user_id,NEW.month_start)+NEW.amount>NEW.monthly_limit THEN
  RAISE EXCEPTION 'MEMBER_FEE_PERIOD_LIMIT';
 END IF;
 IF NOT EXISTS(SELECT 1 FROM billing_reservations r JOIN billing_units u
  ON u.workspace_id=r.workspace_id AND u.id=r.billing_unit_id
  WHERE r.id=NEW.reservation_id AND r.workspace_id=NEW.workspace_id AND r.billing_unit_id=NEW.unit_id
   AND r.kind='generation' AND r.status='open' AND r.amount=NEW.amount AND u.quote_status='open') THEN
  RAISE EXCEPTION 'MEMBER_FEE_RESERVATION_MISMATCH';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_member_fee_confirmation_source BEFORE INSERT ON billing_member_fee_confirmations
 FOR EACH ROW EXECUTE FUNCTION billing_validate_member_fee_confirmation();
CREATE TRIGGER billing_member_fee_confirmation_immutable BEFORE UPDATE OR DELETE ON billing_member_fee_confirmations
 FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_member_fee_confirmation_no_truncate BEFORE TRUNCATE ON billing_member_fee_confirmations
 FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();

CREATE OR REPLACE FUNCTION billing_marketing_regeneration_quote_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NOT EXISTS (
  SELECT 1 FROM billing_marketing_preview_regenerations a
  JOIN workflow_runs r ON r.workspace_id=a.workspace_id AND r.billing_unit_id=a.funding_unit_id
  JOIN creation_task_execution_scopes s ON s.workspace_id=a.workspace_id AND s.root_job_id=a.root_job_id AND s.run_id=r.id
  JOIN creation_confirmations c ON c.workspace_id=r.workspace_id AND c.id=r.confirmation_id AND c.created_by::text=NEW.scope->>'ActorID'
  JOIN billing_marketing_budgets b ON b.workspace_id=a.workspace_id AND b.id=a.budget_id AND b.video_task_id=a.video_task_id
  WHERE a.workspace_id=NEW.workspace_id AND a.funding_unit_id=NEW.id
   AND r.stage='marketing_regeneration' AND r.confirmation_id=NEW.confirmation_id
   AND NEW.scope->>'TaskID'=a.video_task_id::text AND NEW.scope->>'BudgetID'=a.budget_id::text
   AND NEW.scope->>'SourceRootID'=a.source_root_job_id::text AND NEW.scope->>'SourceOutputID'=a.source_output_id::text
   AND NEW.scope->>'ActionKind'=a.kind AND NEW.scope->>'Target'=a.target_key
   AND (c.created_by=a.actor_id OR EXISTS(SELECT 1 FROM workspace_memberships m
    WHERE m.workspace_id=a.workspace_id AND m.user_id=a.actor_id AND m.role IN ('owner','admin')))
   AND NEW.scope->>'RequestID'=r.request_id::text
   AND NEW.scope->>'expiryEventId' IS NOT DISTINCT FROM a.expiry_event_id::text
   AND NEW.quote_snapshot->'parameterSnapshot'=b.document->'parameterSnapshot'
   AND jsonb_array_length(NEW.quote_snapshot->'lines')=1
   AND EXISTS(SELECT 1 FROM jsonb_array_elements(b.document->'lines') original
    CROSS JOIN LATERAL (SELECT NEW.quote_snapshot#>'{lines,0}' line) q
    WHERE original->>'capabilityCode'=CASE a.kind WHEN 'keyframe' THEN 'image.generate' ELSE 'script.generate' END
     AND q.line->>'key'='preview_regeneration_'||a.kind
     AND q.line->>'quantity'='1' AND q.line->>'maxQuantity'='1'
     AND q.line - ARRAY['key','quantity','maxQuantity','coveredCredits','taskWaitCarry','estimateCredits','maxCredits']
       = original - ARRAY['key','quantity','maxQuantity','coveredCredits','taskWaitCarry','estimateCredits','maxCredits'])
 ) THEN RAISE EXCEPTION 'BILLING_MARKETING_REGENERATION_EXECUTION_REQUIRED'; END IF;
 RETURN NULL;
END $$;
