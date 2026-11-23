-- Historical broad protections have no recoverable reservation/file identity.
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM billing_delivery_protections WHERE status='open') THEN RAISE EXCEPTION 'BILLING_DELIVERY_MAPPING_REQUIRED: explicitly map historical open protection before upgrade';END IF;
END $$;
CREATE TRIGGER billing_legacy_delivery_readonly BEFORE INSERT OR UPDATE OR DELETE ON billing_delivery_protections FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_legacy_delivery_no_truncate BEFORE TRUNCATE ON billing_delivery_protections FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
ALTER TABLE billing_settlement_actions ADD COLUMN waived_credits bigint NOT NULL DEFAULT 0 CHECK(waived_credits>=0);
DO $$ DECLARE c record;BEGIN
 FOR c IN SELECT conname FROM pg_constraint WHERE conrelid='billing_settlement_actions'::regclass AND contype='c' AND pg_get_constraintdef(oid) LIKE '%''complete''%' AND pg_get_constraintdef(oid) LIKE '%''close''%' AND pg_get_constraintdef(oid) LIKE '%''return''%' LOOP
 EXECUTE format('ALTER TABLE billing_settlement_actions DROP CONSTRAINT %I',c.conname);
 END LOOP;
END $$;
ALTER TABLE billing_settlement_actions ADD CONSTRAINT billing_settlement_kinds CHECK(kind IN ('complete','close','return','repair','appeal','waive'));
ALTER TABLE billing_settlement_actions ADD CONSTRAINT billing_settlement_amount_kinds CHECK((kind='complete' OR charged=0) AND (kind IN ('close','waive') OR released=0) AND (kind='return' OR returned=0) AND (kind='waive' OR waived_credits=0));
ALTER TABLE billing_settlement_actions ADD CONSTRAINT billing_waived_receipt CHECK(COALESCE((document->>'WaivedCredits')::bigint,0)=waived_credits AND (kind<>'waive' OR released=waived_credits));
CREATE TABLE billing_pending_delivery_units(
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,unit_id uuid NOT NULL,reservation_id uuid NOT NULL,line_key text NOT NULL,
 proof_id uuid NOT NULL,logical_unit_id uuid NOT NULL,original_action_id uuid NOT NULL,
 sequence bigint GENERATED ALWAYS AS IDENTITY UNIQUE,
 state text NOT NULL CHECK(state IN ('pending','settled','closed')),amount bigint NOT NULL CHECK(amount>=0),
 document jsonb NOT NULL,created_at timestamptz NOT NULL,deadline timestamptz NOT NULL CHECK(deadline=created_at+interval '24 hours'),
 UNIQUE(workspace_id,id),UNIQUE(workspace_id,id,reservation_id),UNIQUE(workspace_id,proof_id),
 FOREIGN KEY(workspace_id,reservation_id,unit_id) REFERENCES billing_reservations(workspace_id,id,billing_unit_id)
);
CREATE INDEX billing_pending_line ON billing_pending_delivery_units(workspace_id,unit_id,line_key,sequence) WHERE state='pending';
CREATE INDEX billing_delivery_timeout ON billing_pending_delivery_units(deadline,sequence) WHERE state='pending';
CREATE TABLE billing_pending_delivery_allocations(
 workspace_id uuid NOT NULL,protection_id uuid NOT NULL,reservation_id uuid NOT NULL,allocation_id uuid NOT NULL,amount bigint NOT NULL CHECK(amount>0),
 PRIMARY KEY(protection_id,allocation_id),
 FOREIGN KEY(workspace_id,protection_id,reservation_id) REFERENCES billing_pending_delivery_units(workspace_id,id,reservation_id),
 FOREIGN KEY(workspace_id,reservation_id,allocation_id) REFERENCES billing_credit_allocations(workspace_id,reservation_id,id)
);
ALTER TABLE work_version_outputs ADD CONSTRAINT work_output_delivery_identity UNIQUE(workspace_id,work_version_id,file_id,file_version_id,file_sha256);
CREATE TABLE billing_delivery_resource_bindings(
 workspace_id uuid NOT NULL,protection_id uuid NOT NULL,work_version_id uuid NOT NULL,file_id uuid NOT NULL,file_version_id uuid NOT NULL,file_sha256 text NOT NULL,
 PRIMARY KEY(workspace_id,protection_id,work_version_id),
 FOREIGN KEY(workspace_id,protection_id) REFERENCES billing_pending_delivery_units(workspace_id,id),
 FOREIGN KEY(workspace_id,work_version_id,file_id,file_version_id,file_sha256) REFERENCES work_version_outputs(workspace_id,work_version_id,file_id,file_version_id,file_sha256)
);
CREATE TABLE billing_delivery_closures(
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,protection_id uuid NOT NULL UNIQUE,actor_id uuid NOT NULL,proof_id uuid NOT NULL UNIQUE,
 policy_version text NOT NULL CHECK(policy_version='delivery-protection-m1-24h-v1'),closed_at timestamptz NOT NULL,
 FOREIGN KEY(workspace_id,protection_id) REFERENCES billing_pending_delivery_units(workspace_id,id)
);
CREATE FUNCTION billing_keep_pending_delivery() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF TG_OP='DELETE' OR (to_jsonb(NEW)-'state') IS DISTINCT FROM (to_jsonb(OLD)-'state') OR OLD.state<>'pending' OR NEW.state NOT IN ('settled','closed') THEN RAISE EXCEPTION 'BILLING_DELIVERY_IMMUTABLE';END IF;RETURN NEW;
END $$;
CREATE TRIGGER billing_pending_delivery_identity BEFORE UPDATE OR DELETE ON billing_pending_delivery_units FOR EACH ROW EXECUTE FUNCTION billing_keep_pending_delivery();
CREATE TRIGGER billing_pending_delivery_no_truncate BEFORE TRUNCATE ON billing_pending_delivery_units FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_pending_posting_immutable BEFORE UPDATE OR DELETE ON billing_pending_delivery_allocations FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_pending_posting_no_truncate BEFORE TRUNCATE ON billing_pending_delivery_allocations FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_binding_immutable BEFORE UPDATE OR DELETE ON billing_delivery_resource_bindings FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_binding_no_truncate BEFORE TRUNCATE ON billing_delivery_resource_bindings FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_closure_immutable BEFORE UPDATE OR DELETE ON billing_delivery_closures FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_closure_no_truncate BEFORE TRUNCATE ON billing_delivery_closures FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE FUNCTION billing_check_pending_delivery() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE p billing_pending_delivery_units;held numeric;a billing_settlement_actions;closed timestamptz;
BEGIN
 IF TG_TABLE_NAME='billing_pending_delivery_units' THEN SELECT * INTO p FROM billing_pending_delivery_units WHERE id=NEW.id;
 ELSE SELECT * INTO p FROM billing_pending_delivery_units WHERE id=NEW.protection_id;END IF;
 SELECT COALESCE(sum(amount),0) INTO held FROM billing_pending_delivery_allocations WHERE protection_id=p.id;
 IF held<>(CASE WHEN p.document->>'State'='pending' THEN p.amount ELSE 0 END) THEN RAISE EXCEPTION 'BILLING_DELIVERY_ALLOCATION_MISMATCH';END IF;
 IF (p.document->>'ID'=p.id::text AND p.document->>'UnitID'=p.unit_id::text AND p.document->>'ReservationID'=p.reservation_id::text AND p.document->>'LineKey'=p.line_key AND p.document->'Expected'->>'ActionID'=p.original_action_id::text AND p.document->'Expected'->'Fact'->>'ProofID'=p.proof_id::text AND p.document->'Expected'->'Fact'->>'LogicalUnitID'=p.logical_unit_id::text AND (p.document->'Expected'->>'Charged')::bigint=p.amount) IS DISTINCT FROM true THEN RAISE EXCEPTION 'BILLING_DELIVERY_FACT_MISMATCH';END IF;
 IF p.state<>'pending' THEN
  SELECT * INTO a FROM billing_settlement_actions WHERE workspace_id=p.workspace_id AND id=p.original_action_id;
  IF NOT FOUND OR a.unit_id<>p.unit_id OR a.reservation_id<>p.reservation_id OR a.line_key<>p.line_key OR a.document->'Fact'->>'ProofID'<>p.proof_id::text OR (p.state='settled' AND (a.kind<>'complete' OR a.charged<>p.amount)) OR (p.state='closed' AND (a.kind<>'waive' OR a.waived_credits<>p.amount)) THEN RAISE EXCEPTION 'BILLING_DELIVERY_RESOLUTION_REQUIRED';END IF;
  IF p.state='closed' THEN SELECT closed_at INTO closed FROM billing_delivery_closures WHERE protection_id=p.id;IF closed IS NULL OR closed<p.deadline THEN RAISE EXCEPTION 'BILLING_DELIVERY_CLOSURE_AUDIT_REQUIRED';END IF;END IF;
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_pending_identity_check AFTER INSERT OR UPDATE ON billing_pending_delivery_units DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_pending_delivery();
CREATE CONSTRAINT TRIGGER billing_pending_allocations_check AFTER INSERT ON billing_pending_delivery_allocations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_pending_delivery();
CREATE CONSTRAINT TRIGGER billing_pending_closure_check AFTER INSERT ON billing_delivery_closures DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_pending_delivery();
CREATE FUNCTION billing_check_protected_remainders() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF EXISTS(SELECT 1 FROM billing_credit_allocations a WHERE a.workspace_id=NEW.workspace_id AND a.amount-a.settled_amount-a.released_amount < (SELECT COALESCE(sum(h.amount),0) FROM billing_pending_delivery_allocations h JOIN billing_pending_delivery_units p ON p.id=h.protection_id WHERE h.allocation_id=a.id AND p.state='pending')) THEN RAISE EXCEPTION 'BILLING_PROTECTED_ALLOCATION_RELEASED';END IF;RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_allocation_protection AFTER UPDATE ON billing_credit_allocations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_protected_remainders();
CREATE CONSTRAINT TRIGGER billing_protection_coverage AFTER INSERT ON billing_pending_delivery_allocations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_protected_remainders();

-- Pending and completed effects share one immutable action/proof namespace.
CREATE TABLE billing_settlement_action_identities(
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,unit_id uuid NOT NULL,line_key text NOT NULL,proof_id uuid NOT NULL,
 UNIQUE(workspace_id,proof_id),
 FOREIGN KEY(workspace_id,unit_id) REFERENCES billing_units(workspace_id,id)
);
INSERT INTO billing_settlement_action_identities(id,workspace_id,unit_id,line_key,proof_id)
 SELECT id,workspace_id,unit_id,line_key,(document->'Fact'->>'ProofID')::uuid FROM billing_settlement_actions;
CREATE TRIGGER billing_action_identity_immutable BEFORE UPDATE OR DELETE ON billing_settlement_action_identities FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_action_identity_no_truncate BEFORE TRUNCATE ON billing_settlement_action_identities FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE FUNCTION billing_bind_settlement_action() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE action_id uuid;proof uuid;bound billing_settlement_action_identities;
BEGIN
 IF TG_TABLE_NAME='billing_pending_delivery_units' THEN action_id:=NEW.original_action_id;proof:=NEW.proof_id;
 ELSE action_id:=NEW.id;proof:=(NEW.document->'Fact'->>'ProofID')::uuid;END IF;
 INSERT INTO billing_settlement_action_identities(id,workspace_id,unit_id,line_key,proof_id) VALUES(action_id,NEW.workspace_id,NEW.unit_id,NEW.line_key,proof) ON CONFLICT DO NOTHING;
 SELECT * INTO bound FROM billing_settlement_action_identities WHERE id=action_id;
 IF NOT FOUND OR bound.workspace_id<>NEW.workspace_id OR bound.unit_id<>NEW.unit_id OR bound.line_key<>NEW.line_key OR bound.proof_id<>proof THEN RAISE EXCEPTION 'BILLING_SETTLEMENT_ACTION_BOUND';END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_pending_action_bound BEFORE INSERT ON billing_pending_delivery_units FOR EACH ROW EXECUTE FUNCTION billing_bind_settlement_action();
CREATE TRIGGER billing_completed_action_bound BEFORE INSERT ON billing_settlement_actions FOR EACH ROW EXECUTE FUNCTION billing_bind_settlement_action();
