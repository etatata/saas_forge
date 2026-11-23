CREATE TABLE billing_cost_allocations (
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,event_id uuid NOT NULL,
 version bigint NOT NULL CHECK(version>0),cost_revision bigint NOT NULL CHECK(cost_revision>0),
 currency text NOT NULL,total_amount numeric(36,18) NOT NULL CHECK(total_amount>=0),
 unallocated_amount numeric(36,18) NOT NULL CHECK(unallocated_amount>=0 AND unallocated_amount<=total_amount),
 evidence_id uuid NOT NULL,policy_ref text NOT NULL CHECK(policy_ref ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 reason_code text NOT NULL CHECK(reason_code IN ('initial','cost_revision','allocation_correction')),
 recorded_at timestamptz NOT NULL,document jsonb NOT NULL,
 UNIQUE(workspace_id,event_id,id),UNIQUE(workspace_id,event_id,version),
 UNIQUE(workspace_id,event_id,version,id),UNIQUE(workspace_id,event_id,evidence_id),
 FOREIGN KEY(workspace_id,event_id,cost_revision,currency,total_amount)
 REFERENCES billing_cost_revisions(workspace_id,event_id,revision,currency,actual_amount),
 CHECK((document->>'ID'=id::text AND document->'Event'->>'ID'=event_id::text
 AND document->'Event'->'Origin'->>'WorkspaceID'=workspace_id::text
 AND (document->>'Version')::bigint=version AND (document->>'CostRevision')::bigint=cost_revision
 AND document->>'Currency'=currency AND (document->>'Unallocated')::numeric=unallocated_amount
 AND document->>'EvidenceID'=evidence_id::text AND document->>'PolicyRef'=policy_ref
 AND document->>'ReasonCode'=reason_code AND (document->>'RecordedAt')::timestamptz=recorded_at
 AND jsonb_typeof(document->'Shares') IN ('array','null')) IS TRUE)
);
CREATE TABLE billing_cost_allocation_shares (
 workspace_id uuid NOT NULL,event_id uuid NOT NULL,allocation_id uuid NOT NULL,
 unit_id uuid NOT NULL,task_id uuid NOT NULL,amount numeric(36,18) NOT NULL CHECK(amount>=0),
 PRIMARY KEY(workspace_id,allocation_id,unit_id,task_id),
 FOREIGN KEY(workspace_id,event_id,allocation_id) REFERENCES billing_cost_allocations(workspace_id,event_id,id),
 FOREIGN KEY(workspace_id,unit_id) REFERENCES billing_units(workspace_id,id),
 FOREIGN KEY(workspace_id,task_id) REFERENCES creation_video_tasks(workspace_id,id)
);
CREATE TABLE billing_cost_allocation_heads (
 workspace_id uuid NOT NULL,event_id uuid NOT NULL,version bigint NOT NULL,receipt_id uuid NOT NULL,
 PRIMARY KEY(workspace_id,event_id),
 FOREIGN KEY(workspace_id,event_id,version,receipt_id)
 REFERENCES billing_cost_allocations(workspace_id,event_id,version,id)
);
CREATE TABLE billing_cost_allocation_actions (
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,event_id uuid NOT NULL,receipt_id uuid NOT NULL,command jsonb NOT NULL,
 FOREIGN KEY(workspace_id,event_id,receipt_id) REFERENCES billing_cost_allocations(workspace_id,event_id,id),
 CHECK((command->>'ActionID'=id::text AND command->>'WorkspaceID'=workspace_id::text AND command->>'EventID'=event_id::text
 AND (command->>'ExpectedCostRevision')::bigint>0 AND (command->>'ExpectedAllocationVersion')::bigint>=0) IS TRUE)
);

ALTER TABLE billing_ledger ADD CONSTRAINT billing_cost_ledger_unit_identity UNIQUE(workspace_id,id,billing_unit_id);
CREATE TABLE billing_cost_unit_links (
 workspace_id uuid NOT NULL,event_id uuid NOT NULL,unit_id uuid NOT NULL,ledger_id uuid NOT NULL,linked_at timestamptz NOT NULL,
 PRIMARY KEY(workspace_id,event_id,ledger_id),
 FOREIGN KEY(workspace_id,event_id) REFERENCES billing_cost_events(workspace_id,id),
 FOREIGN KEY(workspace_id,unit_id) REFERENCES billing_units(workspace_id,id),
 FOREIGN KEY(workspace_id,ledger_id,unit_id) REFERENCES billing_ledger(workspace_id,id,billing_unit_id)
);

CREATE FUNCTION billing_validate_cost_allocation() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE original jsonb;current_revision bigint;
BEGIN
 SELECT document INTO original FROM billing_cost_events WHERE workspace_id=NEW.workspace_id AND id=NEW.event_id;
 SELECT revision INTO current_revision FROM billing_cost_heads WHERE workspace_id=NEW.workspace_id AND event_id=NEW.event_id;
 IF original IS DISTINCT FROM NEW.document->'Event' OR current_revision IS DISTINCT FROM NEW.cost_revision THEN RAISE EXCEPTION 'COST_ALLOCATION_SOURCE'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_cost_allocation_source BEFORE INSERT ON billing_cost_allocations FOR EACH ROW EXECUTE FUNCTION billing_validate_cost_allocation();

CREATE FUNCTION billing_validate_cost_share() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source_unit uuid;target_request uuid;
BEGIN
 IF NOT EXISTS(SELECT 1 FROM workflow_cost_target_facts WHERE workspace_id=NEW.workspace_id AND billing_unit_id=NEW.unit_id AND video_task_id=NEW.task_id) THEN RAISE EXCEPTION 'COST_TARGET_UNIT_TASK'; END IF;
 SELECT request_id INTO target_request FROM creation_cost_task_facts WHERE workspace_id=NEW.workspace_id AND task_id=NEW.task_id AND kind IN ('single','variant');
 IF target_request IS NULL THEN RAISE EXCEPTION 'COST_TARGET_KIND'; END IF;
 SELECT unit_id INTO source_unit FROM billing_cost_events WHERE workspace_id=NEW.workspace_id AND id=NEW.event_id;
 IF source_unit IS NOT NULL AND NOT EXISTS(
 SELECT 1 FROM workflow_cost_target_facts w JOIN creation_cost_task_facts t ON t.workspace_id=w.workspace_id AND t.task_id=w.video_task_id
 WHERE w.workspace_id=NEW.workspace_id AND w.billing_unit_id=source_unit AND t.request_id=target_request
 ) THEN RAISE EXCEPTION 'COST_TARGET_REQUEST'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_cost_share_target BEFORE INSERT ON billing_cost_allocation_shares FOR EACH ROW EXECUTE FUNCTION billing_validate_cost_share();

CREATE FUNCTION billing_validate_cost_allocation_head() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR TG_OP='TRUNCATE' THEN RAISE EXCEPTION 'COST_ALLOCATION_HEAD_IMMUTABLE'; END IF;
 IF TG_OP='INSERT' THEN
  IF NEW.version<>1 THEN RAISE EXCEPTION 'COST_ALLOCATION_HEAD_INITIAL'; END IF;
 ELSIF (NEW.workspace_id,NEW.event_id) IS DISTINCT FROM (OLD.workspace_id,OLD.event_id) OR NEW.version<>OLD.version+1 THEN
  RAISE EXCEPTION 'COST_ALLOCATION_HEAD_SEQUENCE';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_cost_allocation_head_sequence BEFORE INSERT OR UPDATE OR DELETE ON billing_cost_allocation_heads FOR EACH ROW EXECUTE FUNCTION billing_validate_cost_allocation_head();
CREATE TRIGGER billing_cost_allocation_head_no_truncate BEFORE TRUNCATE ON billing_cost_allocation_heads FOR EACH STATEMENT EXECUTE FUNCTION billing_validate_cost_allocation_head();

CREATE FUNCTION billing_validate_cost_allocation_action() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE a billing_cost_allocations%ROWTYPE;
BEGIN
 SELECT * INTO a FROM billing_cost_allocations WHERE workspace_id=NEW.workspace_id AND event_id=NEW.event_id AND id=NEW.receipt_id;
 IF (NEW.command->>'ExpectedCostRevision',NEW.command->>'EvidenceID') IS DISTINCT FROM (a.cost_revision::text,a.evidence_id::text) THEN RAISE EXCEPTION 'COST_ALLOCATION_ACTION_MISMATCH'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_cost_allocation_action_shape BEFORE INSERT ON billing_cost_allocation_actions FOR EACH ROW EXECUTE FUNCTION billing_validate_cost_allocation_action();

CREATE FUNCTION billing_cost_allocation_complete() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE wid uuid;eid uuid;allocation uuid;a billing_cost_allocations%ROWTYPE;shares jsonb;assigned numeric;n bigint;latest bigint;head bigint;entries bigint;
BEGIN
 wid:=NEW.workspace_id;eid:=NEW.event_id;
 IF TG_TABLE_NAME='billing_cost_allocations' THEN allocation:=NEW.id;
 ELSIF TG_TABLE_NAME='billing_cost_allocation_heads' THEN allocation:=NEW.receipt_id;
 ELSE allocation:=NEW.allocation_id;END IF;
 SELECT * INTO a FROM billing_cost_allocations WHERE workspace_id=wid AND event_id=eid AND id=allocation;
 shares:=CASE WHEN a.document->'Shares'='null'::jsonb THEN '[]'::jsonb ELSE a.document->'Shares' END;
 SELECT COALESCE(sum(amount),0),count(*) INTO assigned,entries FROM billing_cost_allocation_shares WHERE workspace_id=wid AND allocation_id=allocation;
 IF assigned+a.unallocated_amount<>a.total_amount OR entries<>jsonb_array_length(shares) THEN RAISE EXCEPTION 'COST_ALLOCATION_CONSERVATION'; END IF;
 IF EXISTS(SELECT 1 FROM billing_cost_allocation_shares s WHERE s.workspace_id=wid AND s.allocation_id=allocation
 AND NOT EXISTS(SELECT 1 FROM jsonb_array_elements(shares) p WHERE p->>'UnitID'=s.unit_id::text AND p->>'TaskID'=s.task_id::text AND (p->>'Amount')::numeric=s.amount)) THEN RAISE EXCEPTION 'COST_ALLOCATION_DOCUMENT'; END IF;
 SELECT count(*),max(version) INTO n,latest FROM billing_cost_allocations WHERE workspace_id=wid AND event_id=eid;
 SELECT version INTO head FROM billing_cost_allocation_heads WHERE workspace_id=wid AND event_id=eid;
 IF head IS NULL OR head<>latest OR n<>latest THEN RAISE EXCEPTION 'COST_ALLOCATION_INCOMPLETE_HEAD'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_cost_allocation_complete AFTER INSERT ON billing_cost_allocations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_cost_allocation_complete();
CREATE CONSTRAINT TRIGGER billing_cost_share_complete AFTER INSERT ON billing_cost_allocation_shares DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_cost_allocation_complete();
CREATE CONSTRAINT TRIGGER billing_cost_allocation_head_complete AFTER INSERT OR UPDATE ON billing_cost_allocation_heads DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_cost_allocation_complete();

CREATE FUNCTION billing_validate_cost_unit_link() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE source_unit uuid;ledger_kind text;
BEGIN
 SELECT unit_id INTO source_unit FROM billing_cost_events WHERE workspace_id=NEW.workspace_id AND id=NEW.event_id;
 IF source_unit IS DISTINCT FROM NEW.unit_id AND NOT EXISTS(SELECT 1 FROM billing_cost_allocation_shares WHERE workspace_id=NEW.workspace_id AND event_id=NEW.event_id AND unit_id=NEW.unit_id) THEN RAISE EXCEPTION 'COST_LEDGER_UNIT_UNRELATED'; END IF;
 SELECT kind INTO ledger_kind FROM billing_ledger WHERE workspace_id=NEW.workspace_id AND id=NEW.ledger_id AND billing_unit_id=NEW.unit_id;
 IF ledger_kind IS NULL OR ledger_kind NOT IN ('generation_settle','generation_refund') THEN RAISE EXCEPTION 'COST_LEDGER_KIND'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_cost_unit_link_shape BEFORE INSERT ON billing_cost_unit_links FOR EACH ROW EXECUTE FUNCTION billing_validate_cost_unit_link();

DO $$ DECLARE table_name text; BEGIN
 FOREACH table_name IN ARRAY ARRAY['billing_cost_allocations','billing_cost_allocation_shares','billing_cost_allocation_actions','billing_cost_unit_links'] LOOP
  EXECUTE format('CREATE TRIGGER cost_immutable BEFORE UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation()',table_name);
  EXECUTE format('CREATE TRIGGER cost_no_truncate BEFORE TRUNCATE ON %I FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation()',table_name);
 END LOOP;
END $$;
