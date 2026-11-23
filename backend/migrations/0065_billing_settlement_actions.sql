-- Additive lifecycle facts; preserve historical ledger rows and quote snapshots.
DROP INDEX billing_reservation_action_once;
CREATE UNIQUE INDEX billing_reservation_initial_once ON billing_ledger(reservation_id,kind)
 WHERE reservation_id IS NOT NULL AND kind IN ('generation_reserve','refund_reserve','refund_commit','refund_release');
ALTER TABLE billing_credit_allocations ADD COLUMN returned_amount bigint NOT NULL DEFAULT 0 CHECK(returned_amount>=0 AND returned_amount<=settled_amount);
ALTER TABLE billing_ledger DROP CONSTRAINT billing_ledger_event_shape;
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_event_shape CHECK(
 (kind IN ('grant','generation_refund') AND available_delta=amount AND reserved_delta=0 AND refund_reserved_delta=0 AND grant_lot_id IS NOT NULL AND reservation_id IS NULL)
 OR (kind='generation_refund' AND available_delta=amount AND reserved_delta=0 AND refund_reserved_delta=0 AND grant_lot_id IS NULL AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='generation_reserve' AND available_delta=-amount AND reserved_delta=amount AND refund_reserved_delta=0 AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='generation_release' AND available_delta=amount AND reserved_delta=-amount AND refund_reserved_delta=0 AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='generation_settle' AND available_delta=0 AND reserved_delta=-amount AND refund_reserved_delta=0 AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='refund_reserve' AND available_delta=-amount AND reserved_delta=0 AND refund_reserved_delta=amount AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='refund_release' AND available_delta=amount AND reserved_delta=0 AND refund_reserved_delta=-amount AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='refund_commit' AND available_delta=0 AND reserved_delta=0 AND refund_reserved_delta=-amount AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
);
CREATE TABLE billing_settlement_actions (
 id uuid PRIMARY KEY,workspace_id uuid NOT NULL,unit_id uuid NOT NULL,reservation_id uuid NOT NULL,line_key text NOT NULL,
 kind text NOT NULL CHECK(kind IN ('complete','close','return','repair','appeal')),
 charged bigint NOT NULL CHECK(charged>=0),released bigint NOT NULL CHECK(released>=0),returned bigint NOT NULL CHECK(returned>=0),
 charge_ledger_id uuid,release_ledger_id uuid,return_ledger_id uuid,
 document jsonb NOT NULL,created_at timestamptz NOT NULL,
 UNIQUE(workspace_id,id),UNIQUE(workspace_id,unit_id,line_key,id),
 FOREIGN KEY(workspace_id,reservation_id,unit_id) REFERENCES billing_reservations(workspace_id,id,billing_unit_id),
 FOREIGN KEY(workspace_id,charge_ledger_id,reservation_id) REFERENCES billing_ledger(workspace_id,id,reservation_id),
 FOREIGN KEY(workspace_id,release_ledger_id,reservation_id) REFERENCES billing_ledger(workspace_id,id,reservation_id),
 FOREIGN KEY(workspace_id,return_ledger_id,reservation_id) REFERENCES billing_ledger(workspace_id,id,reservation_id),
 CHECK((charged>0)=(charge_ledger_id IS NOT NULL)),CHECK((released>0)=(release_ledger_id IS NOT NULL)),CHECK((returned>0)=(return_ledger_id IS NOT NULL)),
 CHECK((kind='complete' OR charged=0) AND (kind='close' OR released=0) AND (kind='return' OR returned=0)),
 CHECK(document->>'ActionID'=id::text AND document->>'UnitID'=unit_id::text AND document->>'ReservationID'=reservation_id::text AND document->>'LineKey'=line_key AND document->'Fact'->>'Kind'=kind
 AND (document->>'Charged')::bigint=charged AND (document->>'Released')::bigint=released AND (document->>'Returned')::bigint=returned)
);
CREATE INDEX billing_settlement_line_history ON billing_settlement_actions(workspace_id,unit_id,line_key,created_at,id);
CREATE TRIGGER billing_settlement_immutable BEFORE UPDATE OR DELETE ON billing_settlement_actions FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_settlement_no_truncate BEFORE TRUNCATE ON billing_settlement_actions FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TABLE billing_consumption_returns (
 workspace_id uuid NOT NULL,refund_ledger_id uuid NOT NULL,original_ledger_id uuid NOT NULL,reservation_id uuid NOT NULL,allocation_id uuid NOT NULL,amount bigint NOT NULL CHECK(amount>0),
 PRIMARY KEY(refund_ledger_id,allocation_id),
 FOREIGN KEY(workspace_id,refund_ledger_id,reservation_id) REFERENCES billing_ledger(workspace_id,id,reservation_id),
 FOREIGN KEY(workspace_id,original_ledger_id,reservation_id) REFERENCES billing_ledger(workspace_id,id,reservation_id),
 FOREIGN KEY(workspace_id,reservation_id,allocation_id) REFERENCES billing_credit_allocations(workspace_id,reservation_id,id),
 FOREIGN KEY(original_ledger_id,allocation_id) REFERENCES billing_ledger_allocations(ledger_id,allocation_id),
 FOREIGN KEY(refund_ledger_id,allocation_id) REFERENCES billing_ledger_allocations(ledger_id,allocation_id)
);
CREATE TRIGGER billing_return_immutable BEFORE UPDATE OR DELETE ON billing_consumption_returns FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_return_no_truncate BEFORE TRUNCATE ON billing_consumption_returns FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE FUNCTION billing_check_consumption_return() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE original_kind text;refund_kind text;paid numeric;given numeric;posting numeric;
BEGIN
 SELECT kind INTO original_kind FROM billing_ledger WHERE id=NEW.original_ledger_id;
 SELECT kind INTO refund_kind FROM billing_ledger WHERE id=NEW.refund_ledger_id;
 SELECT amount INTO paid FROM billing_ledger_allocations WHERE ledger_id=NEW.original_ledger_id AND allocation_id=NEW.allocation_id;
 SELECT COALESCE(sum(amount),0) INTO given FROM billing_consumption_returns WHERE original_ledger_id=NEW.original_ledger_id AND allocation_id=NEW.allocation_id;
 SELECT amount INTO posting FROM billing_ledger_allocations WHERE ledger_id=NEW.refund_ledger_id AND allocation_id=NEW.allocation_id;
 IF original_kind<>'generation_settle' OR refund_kind<>'generation_refund' OR given>paid OR posting<>NEW.amount THEN RAISE EXCEPTION 'BILLING_RETURN_SOURCE_MISMATCH';END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_return_source AFTER INSERT ON billing_consumption_returns DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_consumption_return();
CREATE FUNCTION billing_require_return_source() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE linked numeric;
BEGIN
 IF NEW.kind='generation_refund' THEN
  IF NEW.reservation_id IS NULL THEN RAISE EXCEPTION 'BILLING_RETURN_SOURCE_REQUIRED';END IF;
  SELECT COALESCE(sum(amount),0) INTO linked FROM billing_consumption_returns WHERE refund_ledger_id=NEW.id;
  IF linked<>NEW.amount THEN RAISE EXCEPTION 'BILLING_RETURN_SOURCE_REQUIRED';END IF;
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_refund_source_required AFTER INSERT ON billing_ledger DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_require_return_source();

CREATE OR REPLACE FUNCTION billing_check_source_conservation() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE wid uuid; w billing_wallets;
BEGIN
 wid:=NEW.workspace_id;
 SELECT * INTO w FROM billing_wallets WHERE workspace_id=wid;
 IF NOT FOUND THEN RAISE EXCEPTION 'BILLING_WALLET_REQUIRED'; END IF;
 IF w.available<>(SELECT COALESCE(sum(available_delta),0) FROM billing_ledger WHERE workspace_id=wid)
 OR w.reserved<>(SELECT COALESCE(sum(reserved_delta),0) FROM billing_ledger WHERE workspace_id=wid)
 OR w.refund_reserved<>(SELECT COALESCE(sum(refund_reserved_delta),0) FROM billing_ledger WHERE workspace_id=wid)
 OR w.available<>(SELECT COALESCE(sum(available_amount),0) FROM billing_credit_grant_lots WHERE workspace_id=wid)
 OR w.reserved<>(SELECT COALESCE(sum(a.amount-a.settled_amount-a.released_amount),0) FROM billing_credit_allocations a JOIN billing_reservations r ON r.id=a.reservation_id WHERE a.workspace_id=wid AND r.kind='generation')
 OR w.refund_reserved<>(SELECT COALESCE(sum(a.amount-a.settled_amount-a.released_amount),0) FROM billing_credit_allocations a JOIN billing_reservations r ON r.id=a.reservation_id WHERE a.workspace_id=wid AND r.kind='refund')
 THEN RAISE EXCEPTION 'BILLING_WALLET_CONSERVATION'; END IF;
 IF EXISTS(SELECT 1 FROM billing_reservations r WHERE r.workspace_id=wid AND r.amount<>(SELECT COALESCE(sum(amount),0) FROM billing_credit_allocations WHERE reservation_id=r.id))
 OR EXISTS(SELECT 1 FROM billing_credit_grant_lots g WHERE g.workspace_id=wid AND g.amount<>g.available_amount+(SELECT COALESCE(sum(amount-released_amount-returned_amount),0) FROM billing_credit_allocations WHERE grant_lot_id=g.id))
 OR EXISTS(SELECT 1 FROM billing_credit_grant_lots g WHERE g.workspace_id=wid AND g.amount<>(SELECT COALESCE(sum(amount),0) FROM billing_ledger WHERE grant_lot_id=g.id AND kind IN ('grant','generation_refund') AND reservation_id IS NULL))
 OR EXISTS(
  SELECT 1 FROM billing_credit_allocations a JOIN billing_reservations r ON r.id=a.reservation_id
  WHERE a.workspace_id=wid AND (
   a.amount<>(SELECT COALESCE(sum(p.amount),0) FROM billing_ledger_allocations p JOIN billing_ledger l ON l.id=p.ledger_id WHERE p.allocation_id=a.id AND l.kind IN ('generation_reserve','refund_reserve'))
   OR a.settled_amount<>(SELECT COALESCE(sum(p.amount),0) FROM billing_ledger_allocations p JOIN billing_ledger l ON l.id=p.ledger_id WHERE p.allocation_id=a.id AND l.kind IN ('generation_settle','refund_commit'))
   OR a.released_amount<>(SELECT COALESCE(sum(p.amount),0) FROM billing_ledger_allocations p JOIN billing_ledger l ON l.id=p.ledger_id WHERE p.allocation_id=a.id AND l.kind IN ('generation_release','refund_release'))
   OR a.returned_amount<>(SELECT COALESCE(sum(p.amount),0) FROM billing_ledger_allocations p JOIN billing_ledger l ON l.id=p.ledger_id WHERE p.allocation_id=a.id AND l.kind='generation_refund')
  )
 ) THEN RAISE EXCEPTION 'BILLING_SOURCE_CONSERVATION'; END IF;
 RETURN NULL;
END $$;

CREATE INDEX billing_repair_scope ON billing_settlement_actions(workspace_id,(document->'Fact'->>'RepairScopeID')) WHERE kind='repair';
CREATE UNIQUE INDEX billing_completion_charge_ledger_once ON billing_settlement_actions(charge_ledger_id) WHERE charge_ledger_id IS NOT NULL;
CREATE UNIQUE INDEX billing_line_release_ledger_once ON billing_settlement_actions(release_ledger_id) WHERE release_ledger_id IS NOT NULL;
CREATE UNIQUE INDEX billing_action_return_ledger_once ON billing_settlement_actions(return_ledger_id) WHERE return_ledger_id IS NOT NULL;
CREATE FUNCTION billing_check_settlement_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE bad boolean;
BEGIN
 SELECT EXISTS(SELECT 1 FROM (VALUES(NEW.charge_ledger_id,'generation_settle',NEW.charged),(NEW.release_ledger_id,'generation_release',NEW.released),(NEW.return_ledger_id,'generation_refund',NEW.returned)) AS expected(id,kind,amount)
 LEFT JOIN billing_ledger l ON l.id=expected.id
 WHERE expected.id IS NOT NULL AND (l.kind IS DISTINCT FROM expected.kind OR l.amount IS DISTINCT FROM expected.amount OR l.billing_unit_id IS DISTINCT FROM NEW.unit_id)) INTO bad;
 IF bad THEN RAISE EXCEPTION 'BILLING_SETTLEMENT_RECEIPT_MISMATCH';END IF;
 IF (NEW.document->>'ActionID'=NEW.id::text AND NEW.document->>'UnitID'=NEW.unit_id::text AND NEW.document->>'ReservationID'=NEW.reservation_id::text AND NEW.document->>'LineKey'=NEW.line_key AND NEW.document->'Fact'->>'Kind'=NEW.kind
 AND (NEW.document->>'Charged')::bigint=NEW.charged AND (NEW.document->>'Released')::bigint=NEW.released AND (NEW.document->>'Returned')::bigint=NEW.returned) IS DISTINCT FROM true
 THEN RAISE EXCEPTION 'BILLING_SETTLEMENT_RECEIPT_MISMATCH';END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_settlement_receipt_check AFTER INSERT ON billing_settlement_actions DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_settlement_receipt();

CREATE UNIQUE INDEX billing_settlement_proof_once ON billing_settlement_actions(workspace_id,(document->'Fact'->>'ProofID'));
