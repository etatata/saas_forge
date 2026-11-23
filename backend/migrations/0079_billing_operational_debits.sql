-- A debit is a new fact against the original lot, never a grant rewrite or a
-- reservation release. Every debit requires the protected operational audit.
ALTER TABLE billing_ledger DROP CONSTRAINT billing_ledger_kind_check;
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_kind_check CHECK(kind IN ('grant','adjustment_debit','generation_reserve','generation_release','generation_settle','generation_refund','refund_reserve','refund_release','refund_commit'));
ALTER TABLE billing_ledger ADD CONSTRAINT billing_operational_debit_namespace CHECK(kind<>'adjustment_debit' OR business_key LIKE 'ops-credit:%');
ALTER TABLE billing_ledger DROP CONSTRAINT billing_ledger_event_shape;
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_event_shape CHECK(
 (kind IN ('grant','generation_refund') AND available_delta=amount AND reserved_delta=0 AND refund_reserved_delta=0 AND grant_lot_id IS NOT NULL AND reservation_id IS NULL)
 OR (kind='adjustment_debit' AND available_delta=-amount AND reserved_delta=0 AND refund_reserved_delta=0 AND grant_lot_id IS NOT NULL AND reservation_id IS NULL AND billing_unit_id IS NULL)
 OR (kind='generation_refund' AND available_delta=amount AND reserved_delta=0 AND refund_reserved_delta=0 AND grant_lot_id IS NULL AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='generation_reserve' AND available_delta=-amount AND reserved_delta=amount AND refund_reserved_delta=0 AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='generation_release' AND available_delta=amount AND reserved_delta=-amount AND refund_reserved_delta=0 AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='generation_settle' AND available_delta=0 AND reserved_delta=-amount AND refund_reserved_delta=0 AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='refund_reserve' AND available_delta=-amount AND reserved_delta=0 AND refund_reserved_delta=amount AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='refund_release' AND available_delta=amount AND reserved_delta=0 AND refund_reserved_delta=-amount AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
 OR (kind='refund_commit' AND available_delta=0 AND reserved_delta=0 AND refund_reserved_delta=-amount AND reservation_id IS NOT NULL AND billing_unit_id IS NOT NULL)
);
CREATE VIEW billing_operational_credit_facts AS
 SELECT DISTINCT l.workspace_id,l.id AS ledger_id,l.grant_lot_id AS lot_id,l.business_key,l.kind,
 l.available_delta AS credits,g.source_kind,g.source_ref,g.amount AS original_lot_amount,t.transaction_ref
 FROM billing_ledger l
 JOIN billing_credit_grant_lots g ON g.workspace_id=l.workspace_id AND g.id=l.grant_lot_id
 JOIN billing_transaction_groups t ON t.workspace_id=l.workspace_id AND t.id=l.transaction_group_id
 WHERE l.kind IN ('grant','adjustment_debit') AND l.reservation_id IS NULL AND l.business_key LIKE 'ops-credit:%';
CREATE OR REPLACE FUNCTION billing_operational_credit_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.kind NOT IN ('grant','adjustment_debit') OR NEW.business_key !~ '^ops-credit:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
 OR NOT EXISTS(SELECT 1 FROM ops_credit_posting_facts f WHERE f.workspace_id=NEW.workspace_id AND f.ledger_id=NEW.id
 AND f.lot_id=NEW.grant_lot_id AND f.credits=CASE WHEN NEW.kind='grant' THEN NEW.amount ELSE -NEW.amount END
 AND 'ops-credit:'||f.request_id::text=NEW.business_key)
 THEN RAISE EXCEPTION 'BILLING_OPS_SOURCE_REQUIRED'; END IF;
 RETURN NULL;
END $$;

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
 OR EXISTS(SELECT 1 FROM billing_credit_grant_lots g WHERE g.workspace_id=wid AND g.amount<>g.available_amount
  +(SELECT COALESCE(sum(amount-released_amount-returned_amount),0) FROM billing_credit_allocations WHERE grant_lot_id=g.id)
  +(SELECT COALESCE(sum(amount),0) FROM billing_ledger WHERE grant_lot_id=g.id AND kind='adjustment_debit'))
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
