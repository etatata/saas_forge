-- Pending liabilities retain the original action/quote. Each allocation
-- names the reservation it actually protects, including confirmed increments.
DO $$ DECLARE fk text; BEGIN
 SELECT conname INTO STRICT fk FROM pg_constraint
 WHERE conrelid='billing_pending_delivery_allocations'::regclass
   AND confrelid='billing_pending_delivery_units'::regclass AND contype='f';
 EXECUTE format('ALTER TABLE billing_pending_delivery_allocations DROP CONSTRAINT %I', fk);
END $$;
ALTER TABLE billing_pending_delivery_allocations ADD CONSTRAINT billing_pending_allocation_unit
 FOREIGN KEY(workspace_id,protection_id) REFERENCES billing_pending_delivery_units(workspace_id,id);

CREATE FUNCTION billing_check_pending_allocation_grant() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE p billing_pending_delivery_units;
BEGIN
 SELECT * INTO STRICT p FROM billing_pending_delivery_units
 WHERE workspace_id=NEW.workspace_id AND id=NEW.protection_id;
 IF p.state<>'pending' OR (NEW.reservation_id<>p.reservation_id AND NOT EXISTS(
  SELECT 1 FROM billing_reservations r
  JOIN billing_marketing_grants g ON g.workspace_id=r.workspace_id AND g.unit_id=r.billing_unit_id
  JOIN billing_marketing_budgets b ON b.workspace_id=g.workspace_id AND b.id=g.budget_id
  JOIN billing_units u ON u.workspace_id=g.workspace_id AND u.id=g.unit_id
  WHERE r.workspace_id=p.workspace_id AND r.id=NEW.reservation_id AND r.kind='generation' AND r.business_key=u.business_key
    AND b.base_unit_id=p.unit_id AND u.quote_status='confirmed'
    AND u.scope->>'kind'='marketing_increment' AND u.scope->>'budgetId'=b.id::text
    AND EXISTS(SELECT 1 FROM jsonb_array_elements(u.quote_snapshot->'lines') q WHERE q->>'key'=p.line_key)
 )) THEN RAISE EXCEPTION 'BILLING_DELIVERY_GRANT_MISMATCH'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_pending_allocation_grant BEFORE INSERT ON billing_pending_delivery_allocations
 FOR EACH ROW EXECUTE FUNCTION billing_check_pending_allocation_grant();

-- A terminal receipt consumes or releases the exact allocations held.
CREATE FUNCTION billing_check_delivery_resolution_postings() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE a billing_settlement_actions; mismatch boolean;
BEGIN
 SELECT * INTO STRICT a FROM billing_settlement_actions WHERE workspace_id=NEW.workspace_id AND id=NEW.original_action_id;
 WITH held AS (
  SELECT reservation_id,allocation_id,amount FROM billing_pending_delivery_allocations
   WHERE workspace_id=NEW.workspace_id AND protection_id=NEW.id
 ), posted AS (
  SELECT l.reservation_id,l.allocation_id,l.amount FROM billing_ledger_allocations l
   WHERE l.workspace_id=NEW.workspace_id AND (
    l.ledger_id IN (a.charge_ledger_id,a.release_ledger_id) OR EXISTS(
     SELECT 1 FROM billing_settlement_grant_postings g
     WHERE g.workspace_id=a.workspace_id AND g.action_id=a.id AND g.ledger_id=l.ledger_id
    )
   )
 )
 SELECT EXISTS((SELECT * FROM held EXCEPT ALL SELECT * FROM posted)
               UNION ALL (SELECT * FROM posted EXCEPT ALL SELECT * FROM held)) INTO mismatch;
 IF mismatch THEN RAISE EXCEPTION 'BILLING_DELIVERY_POSTING_MISMATCH'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_delivery_resolution_postings AFTER UPDATE ON billing_pending_delivery_units
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_delivery_resolution_postings();

-- Allow incremental release receipts for audited, exact protection closures.
CREATE OR REPLACE FUNCTION billing_check_settlement_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE a billing_settlement_actions; bad boolean; base_amount numeric; extra_amount numeric; expected_kind text;
BEGIN
 IF TG_TABLE_NAME='billing_settlement_actions' THEN a:=NEW;
 ELSE SELECT * INTO STRICT a FROM billing_settlement_actions WHERE workspace_id=NEW.workspace_id AND id=NEW.action_id;
 END IF;
 SELECT EXISTS(SELECT 1 FROM (VALUES(a.charge_ledger_id,'generation_settle',a.charged),(a.release_ledger_id,'generation_release',a.released),(a.return_ledger_id,'generation_refund',a.returned)) AS expected(id,kind,amount)
 LEFT JOIN billing_ledger l ON l.id=expected.id
 WHERE expected.id IS NOT NULL AND (l.kind IS DISTINCT FROM expected.kind OR l.amount>expected.amount OR l.billing_unit_id IS DISTINCT FROM a.unit_id)) INTO bad;
 IF bad OR (a.document->>'ActionID'=a.id::text AND a.document->>'UnitID'=a.unit_id::text AND a.document->>'ReservationID'=a.reservation_id::text AND a.document->>'LineKey'=a.line_key AND a.document->'Fact'->>'Kind'=a.kind
 AND (a.document->>'Charged')::bigint=a.charged AND (a.document->>'Released')::bigint=a.released AND (a.document->>'Returned')::bigint=a.returned) IS DISTINCT FROM true
 THEN RAISE EXCEPTION 'BILLING_SETTLEMENT_RECEIPT_MISMATCH'; END IF;
 expected_kind:=CASE a.kind WHEN 'complete' THEN 'generation_settle' WHEN 'close' THEN 'generation_release' WHEN 'waive' THEN 'generation_release' WHEN 'return' THEN 'generation_refund' END;
 SELECT COALESCE(sum(amount),0) INTO base_amount FROM billing_ledger WHERE id IN (a.charge_ledger_id,a.release_ledger_id,a.return_ledger_id);
 SELECT COALESCE(sum(amount),0) INTO extra_amount FROM billing_settlement_grant_postings WHERE workspace_id=a.workspace_id AND action_id=a.id;
 IF base_amount+extra_amount<>a.charged+a.released+a.returned
 OR jsonb_typeof(COALESCE(a.document->'GrantPostings','[]'::jsonb)) IS DISTINCT FROM 'array'
 OR jsonb_array_length(COALESCE(a.document->'GrantPostings','[]'::jsonb))<>(SELECT count(*) FROM billing_settlement_grant_postings WHERE workspace_id=a.workspace_id AND action_id=a.id)
 OR EXISTS(
  SELECT 1 FROM billing_settlement_grant_postings p
  JOIN billing_marketing_budgets b ON b.workspace_id=p.workspace_id AND b.id=p.budget_id
  JOIN billing_ledger l ON l.workspace_id=p.workspace_id AND l.id=p.ledger_id
  JOIN billing_units u ON u.workspace_id=p.workspace_id AND u.id=p.unit_id
  WHERE p.workspace_id=a.workspace_id AND p.action_id=a.id AND (
   p.unit_id=a.unit_id OR b.base_unit_id<>a.unit_id OR (a.kind='waive' AND NOT EXISTS(
    SELECT 1 FROM billing_pending_delivery_units d WHERE d.workspace_id=a.workspace_id
      AND d.original_action_id=a.id AND d.state='closed'
   )) OR l.kind IS DISTINCT FROM expected_kind OR l.amount<>p.amount
   OR l.billing_unit_id IS DISTINCT FROM p.unit_id OR l.business_key<>'settlement:'||a.id::text||':'||p.unit_id::text OR u.quote_status<>'confirmed'
   OR u.scope->>'kind' IS DISTINCT FROM 'marketing_increment' OR u.scope->>'budgetId' IS DISTINCT FROM b.id::text
   OR NOT EXISTS(SELECT 1 FROM jsonb_array_elements(u.quote_snapshot->'lines') q WHERE q->>'key'=a.line_key)
   OR NOT EXISTS(SELECT 1 FROM jsonb_array_elements(a.document->'GrantPostings') j WHERE j->>'UnitID'=p.unit_id::text
    AND j->>'ReservationID'=p.reservation_id::text AND j->>'LedgerID'=p.ledger_id::text AND (j->>'Amount')::bigint=p.amount)
  )
 ) THEN RAISE EXCEPTION 'BILLING_SETTLEMENT_GRANT_MISMATCH'; END IF;
 RETURN NULL;
END $$;
