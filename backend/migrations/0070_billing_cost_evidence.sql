-- Add independent financial facts without deriving costs from historical jobs,
-- Credits, provider success, or missing usage. Existing domain facts are retained.
ALTER TABLE ai_attempts ADD CONSTRAINT ai_cost_request_identity
 UNIQUE(workspace_id,id,provider_request_key,billing_unit_id);

CREATE TABLE billing_cost_events (
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 source_kind text NOT NULL CHECK(source_kind IN ('ai','media','storage','delivery','payment','labor')),
 source_id uuid NOT NULL,
 ai_attempt_id uuid GENERATED ALWAYS AS (CASE WHEN source_kind='ai' THEN source_id ELSE NULL END) STORED,
 unit_id uuid,
 provider text NOT NULL CHECK(provider ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 account_ref text NOT NULL CHECK(account_ref ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 region text NOT NULL CHECK(region ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 request_key uuid NOT NULL,
 component text NOT NULL CHECK(component ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 occurred_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL,
 document jsonb NOT NULL,
 UNIQUE(workspace_id,id),
 UNIQUE(source_kind,source_id,component),
 UNIQUE(provider,account_ref,region,request_key,component),
 UNIQUE(workspace_id,id,provider,account_ref,region,component),
 FOREIGN KEY(workspace_id,unit_id) REFERENCES billing_units(workspace_id,id),
 FOREIGN KEY(workspace_id,ai_attempt_id,provider,account_ref,region)
 REFERENCES ai_attempts(workspace_id,id,provider,account_ref,region),
 FOREIGN KEY(workspace_id,ai_attempt_id,request_key,unit_id)
 REFERENCES ai_attempts(workspace_id,id,provider_request_key,billing_unit_id),
 CHECK(source_kind<>'ai' OR unit_id IS NOT NULL),
 CHECK((document->>'ID'=id::text AND document->'Origin'->>'WorkspaceID'=workspace_id::text
 AND document->'Origin'->>'SourceKind'=source_kind AND document->'Origin'->>'SourceID'=source_id::text
 AND NULLIF(document->'Origin'->>'UnitID','')::uuid IS NOT DISTINCT FROM unit_id
 AND document->'Origin'->>'Provider'=provider AND document->'Origin'->>'AccountRef'=account_ref
 AND document->'Origin'->>'Region'=region AND document->'Origin'->>'RequestKey'=request_key::text
 AND document->'Origin'->>'Component'=component
 AND (document->'Origin'->>'OccurredAt')::timestamptz=occurred_at
 AND (document->>'CreatedAt')::timestamptz=created_at) IS TRUE)
);
CREATE INDEX billing_cost_period ON billing_cost_events(workspace_id,occurred_at,id);

CREATE TABLE billing_cost_external_ids (
 workspace_id uuid NOT NULL,event_id uuid NOT NULL,
 provider text NOT NULL,account_ref text NOT NULL,region text NOT NULL,component text NOT NULL,
 external_id text NOT NULL CHECK(external_id ~ '^[A-Za-z0-9][A-Za-z0-9._:-]{0,255}$'),
 observed_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,event_id),
 UNIQUE(provider,account_ref,region,external_id,component),
 FOREIGN KEY(workspace_id,event_id,provider,account_ref,region,component)
 REFERENCES billing_cost_events(workspace_id,id,provider,account_ref,region,component)
);

CREATE TABLE billing_cost_revisions (
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,event_id uuid NOT NULL,
 revision bigint NOT NULL CHECK(revision>0),
 kind text NOT NULL CHECK(kind IN ('observation','adjustment')),
 state text NOT NULL CHECK(state IN ('unknown','provider_reported','reconciled')),
 currency text NOT NULL CHECK(currency ~ '^[A-Z]{3}$'),
 estimated_amount numeric(36,18) CHECK(estimated_amount>=0),
 actual_amount numeric(36,18) CHECK(actual_amount>=0),
 free_confirmed boolean NOT NULL,
 quantity numeric(36,18) CHECK(quantity>=0),
 unit text NOT NULL CHECK(unit ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 price_ref text NOT NULL CHECK(price_ref='' OR price_ref ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 evidence_id uuid NOT NULL,
 source_ref text NOT NULL CHECK(source_ref ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 occurred_at timestamptz NOT NULL,
 policy_ref text NOT NULL CHECK(policy_ref ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 previous_currency text,previous_actual numeric(36,18),delta numeric(37,18),
 reason_code text NOT NULL,
 recorded_at timestamptz NOT NULL,
 document jsonb NOT NULL,
 UNIQUE(workspace_id,event_id,id),UNIQUE(workspace_id,event_id,revision),
 UNIQUE(workspace_id,event_id,revision,id),UNIQUE(workspace_id,event_id,evidence_id),
 UNIQUE(workspace_id,event_id,revision,currency,actual_amount),
 FOREIGN KEY(workspace_id,event_id) REFERENCES billing_cost_events(workspace_id,id),
 CHECK((state='unknown' AND actual_amount IS NULL AND NOT free_confirmed)
 OR (state IN ('provider_reported','reconciled') AND actual_amount IS NOT NULL AND ((actual_amount=0)=free_confirmed))),
 CHECK((kind='observation' AND reason_code='' AND previous_currency IS NULL AND previous_actual IS NULL AND delta IS NULL)
 OR (kind='adjustment' AND state<>'unknown' AND previous_currency ~ '^[A-Z]{3}$' AND previous_actual IS NOT NULL AND previous_actual>=0
 AND reason_code IN ('invoice_correction','provider_correction','finance_correction')
 AND (previous_currency,previous_actual) IS DISTINCT FROM (currency,actual_amount)
 AND ((previous_currency=currency AND delta=actual_amount-previous_actual) OR (previous_currency<>currency AND delta IS NULL)))),
 CHECK((document->>'ID'=id::text AND document->'Event'->>'ID'=event_id::text
 AND document->'Event'->'Origin'->>'WorkspaceID'=workspace_id::text
 AND (document->>'Revision')::bigint=revision AND document->>'Kind'=kind AND document->>'State'=state
 AND document->>'Currency'=currency
 AND (document->>'Estimate')::numeric IS NOT DISTINCT FROM estimated_amount
 AND (document->>'Actual')::numeric IS NOT DISTINCT FROM actual_amount
 AND (document->>'Quantity')::numeric IS NOT DISTINCT FROM quantity
 AND (document->>'FreeConfirmed')::boolean=free_confirmed
 AND document->>'Unit'=unit AND document->>'PriceRef'=price_ref
 AND document->>'EvidenceID'=evidence_id::text AND document->>'SourceRef'=source_ref
 AND document->>'PolicyRef'=policy_ref AND document->>'ReasonCode'=reason_code
 AND NULLIF(document->>'PreviousCurrency','') IS NOT DISTINCT FROM previous_currency
 AND (document->>'PreviousActual')::numeric IS NOT DISTINCT FROM previous_actual
 AND (document->>'Delta')::numeric IS NOT DISTINCT FROM delta
 AND (document->>'OccurredAt')::timestamptz=occurred_at
 AND (document->>'RecordedAt')::timestamptz=recorded_at) IS TRUE)
);

CREATE INDEX billing_cost_estimate_source ON billing_cost_revisions(workspace_id,event_id,revision DESC) WHERE estimated_amount IS NOT NULL;
CREATE INDEX billing_cost_adjustment_source ON billing_cost_revisions(workspace_id,event_id,revision DESC) WHERE kind='adjustment';

CREATE TABLE billing_cost_adjustments (
 workspace_id uuid NOT NULL,event_id uuid NOT NULL,receipt_id uuid PRIMARY KEY,
 previous_revision bigint NOT NULL CHECK(previous_revision>0),
 previous_currency text NOT NULL,previous_actual numeric(36,18) NOT NULL,reason_code text NOT NULL,
 FOREIGN KEY(workspace_id,event_id,receipt_id) REFERENCES billing_cost_revisions(workspace_id,event_id,id),
 FOREIGN KEY(workspace_id,event_id,previous_revision,previous_currency,previous_actual)
 REFERENCES billing_cost_revisions(workspace_id,event_id,revision,currency,actual_amount)
);
CREATE TABLE billing_cost_heads (
 workspace_id uuid NOT NULL,event_id uuid NOT NULL,revision bigint NOT NULL,receipt_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,event_id),
 FOREIGN KEY(workspace_id,event_id,revision,receipt_id)
 REFERENCES billing_cost_revisions(workspace_id,event_id,revision,id)
);
CREATE TABLE billing_cost_actions (
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,event_id uuid NOT NULL,receipt_id uuid NOT NULL,
 command jsonb NOT NULL,
 FOREIGN KEY(workspace_id,event_id,receipt_id) REFERENCES billing_cost_revisions(workspace_id,event_id,id),
 CHECK((command->>'ActionID'=id::text AND command->>'WorkspaceID'=workspace_id::text
 AND (command->>'ExpectedRevision')::bigint>=0) IS TRUE)
);

CREATE FUNCTION billing_validate_cost_revision() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE original jsonb; previous billing_cost_revisions%ROWTYPE;
BEGIN
 SELECT document INTO original FROM billing_cost_events WHERE workspace_id=NEW.workspace_id AND id=NEW.event_id;
 IF original IS DISTINCT FROM NEW.document->'Event' THEN RAISE EXCEPTION 'COST_SOURCE_MISMATCH'; END IF;
 IF NEW.revision=1 THEN
  IF NEW.kind<>'observation' THEN RAISE EXCEPTION 'COST_INITIAL_ADJUSTMENT'; END IF;
 ELSE
  SELECT * INTO previous FROM billing_cost_revisions WHERE workspace_id=NEW.workspace_id AND event_id=NEW.event_id AND revision=NEW.revision-1;
  IF NOT FOUND THEN RAISE EXCEPTION 'COST_REVISION_GAP'; END IF;
  IF NEW.kind='adjustment' THEN
   IF previous.actual_amount IS NULL OR (previous.currency,previous.actual_amount) IS DISTINCT FROM (NEW.previous_currency,NEW.previous_actual) THEN RAISE EXCEPTION 'COST_ADJUSTMENT_BASE'; END IF;
  ELSIF previous.actual_amount IS NOT NULL THEN
   IF (previous.currency,previous.actual_amount) IS DISTINCT FROM (NEW.currency,NEW.actual_amount)
    OR (previous.state='reconciled' AND NEW.state<>'reconciled') THEN RAISE EXCEPTION 'COST_OBSERVATION_OVERWRITE'; END IF;
  END IF;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_cost_revision_shape BEFORE INSERT ON billing_cost_revisions FOR EACH ROW EXECUTE FUNCTION billing_validate_cost_revision();

CREATE FUNCTION billing_validate_cost_head() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR TG_OP='TRUNCATE' THEN RAISE EXCEPTION 'COST_HEAD_IMMUTABLE'; END IF;
 IF TG_OP='INSERT' THEN
  IF NEW.revision<>1 THEN RAISE EXCEPTION 'COST_HEAD_INITIAL_REVISION'; END IF;
 ELSIF (NEW.workspace_id,NEW.event_id) IS DISTINCT FROM (OLD.workspace_id,OLD.event_id) OR NEW.revision<>OLD.revision+1 THEN
  RAISE EXCEPTION 'COST_HEAD_NONMONOTONIC';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_cost_head_sequence BEFORE INSERT OR UPDATE OR DELETE ON billing_cost_heads FOR EACH ROW EXECUTE FUNCTION billing_validate_cost_head();
CREATE TRIGGER billing_cost_head_no_truncate BEFORE TRUNCATE ON billing_cost_heads FOR EACH STATEMENT EXECUTE FUNCTION billing_validate_cost_head();

CREATE FUNCTION billing_validate_cost_action() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE e billing_cost_events%ROWTYPE;r billing_cost_revisions%ROWTYPE;
BEGIN
 SELECT * INTO e FROM billing_cost_events WHERE workspace_id=NEW.workspace_id AND id=NEW.event_id;
 SELECT * INTO r FROM billing_cost_revisions WHERE workspace_id=NEW.workspace_id AND event_id=NEW.event_id AND id=NEW.receipt_id;
 IF (NEW.command->>'SourceKind',NEW.command->>'SourceID',NEW.command->>'Component',NEW.command->>'EvidenceID',NEW.command->>'Kind',NEW.command->>'ReasonCode')
 IS DISTINCT FROM (e.source_kind,e.source_id::text,e.component,r.evidence_id::text,r.kind,r.reason_code) THEN RAISE EXCEPTION 'COST_ACTION_MISMATCH'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_cost_action_shape BEFORE INSERT ON billing_cost_actions FOR EACH ROW EXECUTE FUNCTION billing_validate_cost_action();

CREATE FUNCTION billing_cost_complete() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE wid uuid;eid uuid;n bigint;max_revision bigint;current_revision bigint;
BEGIN
 wid:=NEW.workspace_id;
 IF TG_TABLE_NAME='billing_cost_events' THEN eid:=NEW.id; ELSE eid:=NEW.event_id; END IF;
 SELECT count(*),max(revision) INTO n,max_revision FROM billing_cost_revisions WHERE workspace_id=wid AND event_id=eid;
 SELECT revision INTO current_revision FROM billing_cost_heads WHERE workspace_id=wid AND event_id=eid;
 IF n=0 OR current_revision IS NULL OR current_revision<>max_revision OR n<>max_revision THEN RAISE EXCEPTION 'COST_INCOMPLETE_HEAD'; END IF;
 IF EXISTS(SELECT 1 FROM billing_cost_revisions r LEFT JOIN billing_cost_adjustments a ON a.receipt_id=r.id
 WHERE r.workspace_id=wid AND r.event_id=eid AND ((r.kind='adjustment')<>(a.receipt_id IS NOT NULL)
 OR (a.receipt_id IS NOT NULL AND (a.previous_revision,a.previous_currency,a.previous_actual,a.reason_code) IS DISTINCT FROM (r.revision-1,r.previous_currency,r.previous_actual,r.reason_code)))) THEN
  RAISE EXCEPTION 'COST_INCOMPLETE_ADJUSTMENT';
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_cost_event_complete AFTER INSERT ON billing_cost_events DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_cost_complete();
CREATE CONSTRAINT TRIGGER billing_cost_revision_complete AFTER INSERT ON billing_cost_revisions DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_cost_complete();
CREATE CONSTRAINT TRIGGER billing_cost_head_complete AFTER INSERT OR UPDATE ON billing_cost_heads DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_cost_complete();
CREATE CONSTRAINT TRIGGER billing_cost_adjustment_complete AFTER INSERT ON billing_cost_adjustments DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_cost_complete();

DO $$ DECLARE table_name text; BEGIN
 FOREACH table_name IN ARRAY ARRAY['billing_cost_events','billing_cost_external_ids','billing_cost_revisions','billing_cost_adjustments','billing_cost_actions'] LOOP
  EXECUTE format('CREATE TRIGGER cost_immutable BEFORE UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation()',table_name);
  EXECUTE format('CREATE TRIGGER cost_no_truncate BEFORE TRUNCATE ON %I FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation()',table_name);
 END LOOP;
END $$;
