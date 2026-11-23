-- Historical group membership and per-event allocations are not recoverable
-- from aggregate balances. Refuse to invent them or rewrite ledger history.
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM billing_ledger) OR EXISTS(SELECT 1 FROM billing_reservations) THEN
  RAISE EXCEPTION 'BILLING_ASSOCIATION_MAPPING_REQUIRED: export and explicitly map historical transaction groups, units and per-event allocations before upgrading';
 END IF;
END $$;

-- Include transaction start time so restored clusters cannot confuse an old
-- group with a newly allocated transaction number.
CREATE FUNCTION billing_current_transaction_ref() RETURNS text LANGUAGE sql STABLE AS $$
 SELECT pg_current_xact_id()::text || ':' || extract(epoch FROM transaction_timestamp())::text
$$;

CREATE TABLE billing_transaction_groups(
 id uuid PRIMARY KEY,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 transaction_ref text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(workspace_id,id), UNIQUE(workspace_id,transaction_ref)
);
ALTER TABLE billing_units ADD CONSTRAINT billing_unit_workspace_id UNIQUE(workspace_id,id);
ALTER TABLE billing_reservations ADD COLUMN billing_unit_id uuid NOT NULL;
ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservation_unit_fk FOREIGN KEY(workspace_id,billing_unit_id) REFERENCES billing_units(workspace_id,id);
ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservation_unit_identity UNIQUE(workspace_id,id,billing_unit_id);
ALTER TABLE billing_credit_allocations ADD CONSTRAINT billing_allocation_identity UNIQUE(workspace_id,reservation_id,id);
ALTER TABLE billing_ledger ADD COLUMN sequence bigint GENERATED ALWAYS AS IDENTITY UNIQUE;
ALTER TABLE billing_ledger ALTER COLUMN transaction_group_id SET NOT NULL;
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_workspace_id UNIQUE(workspace_id,id);
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_identity UNIQUE(workspace_id,id,reservation_id);
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_group_fk FOREIGN KEY(workspace_id,transaction_group_id) REFERENCES billing_transaction_groups(workspace_id,id);
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_unit_workspace_fk FOREIGN KEY(workspace_id,billing_unit_id) REFERENCES billing_units(workspace_id,id);
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_reservation_unit_fk FOREIGN KEY(workspace_id,reservation_id,billing_unit_id) REFERENCES billing_reservations(workspace_id,id,billing_unit_id);
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_lot_workspace_fk FOREIGN KEY(workspace_id,grant_lot_id) REFERENCES billing_credit_grant_lots(workspace_id,id);
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_event_shape CHECK(
 (kind IN ('grant','generation_refund') AND available_delta=amount AND reserved_delta=0 AND refund_reserved_delta=0 AND grant_lot_id IS NOT NULL AND reservation_id IS NULL)
 OR (kind='generation_reserve' AND available_delta=-amount AND reserved_delta=amount AND refund_reserved_delta=0 AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='generation_release' AND available_delta=amount AND reserved_delta=-amount AND refund_reserved_delta=0 AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='generation_settle' AND available_delta=0 AND reserved_delta=-amount AND refund_reserved_delta=0 AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='refund_reserve' AND available_delta=-amount AND reserved_delta=0 AND refund_reserved_delta=amount AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='refund_release' AND available_delta=amount AND reserved_delta=0 AND refund_reserved_delta=-amount AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='refund_commit' AND available_delta=0 AND reserved_delta=0 AND refund_reserved_delta=-amount AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
);
CREATE UNIQUE INDEX billing_reservation_action_once ON billing_ledger(reservation_id,kind) WHERE reservation_id IS NOT NULL;
CREATE TABLE billing_ledger_allocations(
 ledger_id uuid NOT NULL,
 workspace_id uuid NOT NULL,
 reservation_id uuid NOT NULL,
 allocation_id uuid NOT NULL,
 amount bigint NOT NULL CHECK(amount>0),
 PRIMARY KEY(ledger_id,allocation_id),
 FOREIGN KEY(workspace_id,ledger_id,reservation_id) REFERENCES billing_ledger(workspace_id,id,reservation_id),
 FOREIGN KEY(workspace_id,reservation_id,allocation_id) REFERENCES billing_credit_allocations(workspace_id,reservation_id,id)
);
CREATE FUNCTION billing_forbid_fact_mutation() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 RAISE EXCEPTION 'BILLING_APPEND_ONLY: append a compensating event instead';
END $$;
CREATE TRIGGER billing_ledger_immutable BEFORE UPDATE OR DELETE ON billing_ledger FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_ledger_allocations_immutable BEFORE UPDATE OR DELETE ON billing_ledger_allocations FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();

CREATE FUNCTION billing_check_event_allocations() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE l billing_ledger; total numeric; rk text;
BEGIN
 IF TG_TABLE_NAME='billing_ledger' THEN SELECT * INTO l FROM billing_ledger WHERE id=NEW.id;
 ELSE SELECT * INTO l FROM billing_ledger WHERE id=NEW.ledger_id; END IF;
 IF l.reservation_id IS NOT NULL THEN
  SELECT kind INTO rk FROM billing_reservations WHERE id=l.reservation_id;
  IF (rk='generation') <> (l.kind LIKE 'generation_%') THEN RAISE EXCEPTION 'BILLING_RESERVATION_KIND_MISMATCH'; END IF;
  SELECT COALESCE(sum(amount),0) INTO total FROM billing_ledger_allocations WHERE ledger_id=l.id;
  IF total<>l.amount THEN RAISE EXCEPTION 'BILLING_EVENT_ALLOCATION_MISMATCH'; END IF;
 END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_ledger_allocations_check AFTER INSERT ON billing_ledger DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_event_allocations();
CREATE CONSTRAINT TRIGGER billing_postings_check AFTER INSERT ON billing_ledger_allocations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_event_allocations();

-- Allocation totals are checked at transaction commit, after the wallet,
-- immutable event and source projections have all been written.
CREATE FUNCTION billing_check_source_conservation() RETURNS trigger LANGUAGE plpgsql AS $$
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
 OR EXISTS(SELECT 1 FROM billing_credit_grant_lots g WHERE g.workspace_id=wid AND g.amount<>g.available_amount+(SELECT COALESCE(sum(amount-released_amount),0) FROM billing_credit_allocations WHERE grant_lot_id=g.id))
 OR EXISTS(SELECT 1 FROM billing_credit_grant_lots g WHERE g.workspace_id=wid AND g.amount<>(SELECT COALESCE(sum(amount),0) FROM billing_ledger WHERE grant_lot_id=g.id AND kind IN ('grant','generation_refund')))
 OR EXISTS(
  SELECT 1 FROM billing_credit_allocations a JOIN billing_reservations r ON r.id=a.reservation_id
  WHERE a.workspace_id=wid AND (
   a.amount<>(SELECT COALESCE(sum(p.amount),0) FROM billing_ledger_allocations p JOIN billing_ledger l ON l.id=p.ledger_id WHERE p.allocation_id=a.id AND l.kind IN ('generation_reserve','refund_reserve'))
   OR a.settled_amount<>(SELECT COALESCE(sum(p.amount),0) FROM billing_ledger_allocations p JOIN billing_ledger l ON l.id=p.ledger_id WHERE p.allocation_id=a.id AND l.kind IN ('generation_settle','refund_commit'))
   OR a.released_amount<>(SELECT COALESCE(sum(p.amount),0) FROM billing_ledger_allocations p JOIN billing_ledger l ON l.id=p.ledger_id WHERE p.allocation_id=a.id AND l.kind IN ('generation_release','refund_release'))
  )
 ) THEN RAISE EXCEPTION 'BILLING_SOURCE_CONSERVATION'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_wallet_conservation AFTER INSERT OR UPDATE ON billing_wallets DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_source_conservation();
CREATE CONSTRAINT TRIGGER billing_lot_conservation AFTER INSERT OR UPDATE ON billing_credit_grant_lots DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_source_conservation();
CREATE CONSTRAINT TRIGGER billing_reservation_conservation AFTER INSERT OR UPDATE ON billing_reservations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_source_conservation();
CREATE CONSTRAINT TRIGGER billing_allocation_source_check AFTER INSERT OR UPDATE ON billing_credit_allocations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_source_conservation();
CREATE CONSTRAINT TRIGGER billing_event_conservation AFTER INSERT ON billing_ledger DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_source_conservation();
CREATE CONSTRAINT TRIGGER billing_posting_conservation AFTER INSERT ON billing_ledger_allocations DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_source_conservation();

CREATE FUNCTION billing_preserve_identity() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE fields text[]; field text;
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'BILLING_IDENTITY_IMMUTABLE'; END IF;
 fields:=CASE TG_TABLE_NAME
  WHEN 'billing_wallets' THEN ARRAY['id','workspace_id']
  WHEN 'billing_units' THEN ARRAY['id','workspace_id','business_key','scope','quote_snapshot','created_at','expires_at']
  WHEN 'billing_reservations' THEN ARRAY['id','workspace_id','business_key','kind','amount','billing_unit_id','created_at']
  WHEN 'billing_credit_grant_lots' THEN ARRAY['id','workspace_id','source_kind','source_ref','amount','created_at']
  WHEN 'billing_credit_allocations' THEN ARRAY['id','workspace_id','grant_lot_id','reservation_id','amount','created_at']
 END;
 FOREACH field IN ARRAY fields LOOP
  IF to_jsonb(OLD)->field IS DISTINCT FROM to_jsonb(NEW)->field THEN RAISE EXCEPTION 'BILLING_IDENTITY_IMMUTABLE: %',field; END IF;
 END LOOP;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_wallet_identity BEFORE UPDATE OR DELETE ON billing_wallets FOR EACH ROW EXECUTE FUNCTION billing_preserve_identity();
CREATE TRIGGER billing_unit_identity BEFORE UPDATE OR DELETE ON billing_units FOR EACH ROW EXECUTE FUNCTION billing_preserve_identity();
CREATE TRIGGER billing_reservation_identity BEFORE UPDATE OR DELETE ON billing_reservations FOR EACH ROW EXECUTE FUNCTION billing_preserve_identity();
CREATE TRIGGER billing_lot_identity BEFORE UPDATE OR DELETE ON billing_credit_grant_lots FOR EACH ROW EXECUTE FUNCTION billing_preserve_identity();
CREATE TRIGGER billing_allocation_identity BEFORE UPDATE OR DELETE ON billing_credit_allocations FOR EACH ROW EXECUTE FUNCTION billing_preserve_identity();
CREATE TRIGGER billing_group_immutable BEFORE UPDATE OR DELETE ON billing_transaction_groups FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();

CREATE FUNCTION billing_bind_transaction_group() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE ref text;
BEGIN
 IF TG_TABLE_NAME='billing_transaction_groups' THEN ref:=NEW.transaction_ref;
 ELSE SELECT transaction_ref INTO ref FROM billing_transaction_groups WHERE id=NEW.transaction_group_id AND workspace_id=NEW.workspace_id; END IF;
 IF ref IS DISTINCT FROM billing_current_transaction_ref() THEN RAISE EXCEPTION 'BILLING_TRANSACTION_GROUP_MISMATCH'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_group_transaction BEFORE INSERT ON billing_transaction_groups FOR EACH ROW EXECUTE FUNCTION billing_bind_transaction_group();
CREATE TRIGGER billing_ledger_transaction BEFORE INSERT ON billing_ledger FOR EACH ROW EXECUTE FUNCTION billing_bind_transaction_group();

CREATE TRIGGER billing_wallet_no_truncate BEFORE TRUNCATE ON billing_wallets FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_unit_no_truncate BEFORE TRUNCATE ON billing_units FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_reservation_no_truncate BEFORE TRUNCATE ON billing_reservations FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_lot_no_truncate BEFORE TRUNCATE ON billing_credit_grant_lots FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_allocation_no_truncate BEFORE TRUNCATE ON billing_credit_allocations FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_ledger_no_truncate BEFORE TRUNCATE ON billing_ledger FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_posting_no_truncate BEFORE TRUNCATE ON billing_ledger_allocations FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_group_no_truncate BEFORE TRUNCATE ON billing_transaction_groups FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();
