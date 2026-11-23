-- Keep one proof/action and its original unit. Attach each incremental ledger
-- event to that action and to the reservation from which Credits actually move.
CREATE INDEX billing_marketing_budget_base_unit ON billing_marketing_budgets(workspace_id,base_unit_id);

CREATE TABLE billing_settlement_grant_postings (
 workspace_id uuid NOT NULL,
 action_id uuid NOT NULL,
 budget_id uuid NOT NULL,
 unit_id uuid NOT NULL,
 reservation_id uuid NOT NULL,
 ledger_id uuid PRIMARY KEY,
 amount bigint NOT NULL CHECK(amount>0),
 UNIQUE(workspace_id,action_id,unit_id),
 FOREIGN KEY(workspace_id,action_id) REFERENCES billing_settlement_actions(workspace_id,id),
 FOREIGN KEY(workspace_id,budget_id,unit_id) REFERENCES billing_marketing_grants(workspace_id,budget_id,unit_id),
 FOREIGN KEY(workspace_id,reservation_id,unit_id) REFERENCES billing_reservations(workspace_id,id,billing_unit_id),
 FOREIGN KEY(workspace_id,ledger_id,reservation_id) REFERENCES billing_ledger(workspace_id,id,reservation_id)
);
CREATE TRIGGER billing_settlement_grant_posting_immutable BEFORE UPDATE OR DELETE ON billing_settlement_grant_postings
 FOR EACH ROW EXECUTE FUNCTION billing_forbid_fact_mutation();
CREATE TRIGGER billing_settlement_grant_posting_no_truncate BEFORE TRUNCATE ON billing_settlement_grant_postings
 FOR EACH STATEMENT EXECUTE FUNCTION billing_forbid_fact_mutation();

-- The legacy amount/id pairs remain exact on single-reservation actions.
-- A multi-grant action may have no posting against its original reservation.
DO $$ DECLARE c record; BEGIN
 FOR c IN SELECT conname FROM pg_constraint
  WHERE conrelid='billing_settlement_actions'::regclass AND contype='c'
   AND (pg_get_constraintdef(oid) LIKE '%charge_ledger_id IS NOT NULL%'
     OR pg_get_constraintdef(oid) LIKE '%release_ledger_id IS NOT NULL%'
     OR pg_get_constraintdef(oid) LIKE '%return_ledger_id IS NOT NULL%')
 LOOP
  EXECUTE format('ALTER TABLE billing_settlement_actions DROP CONSTRAINT %I',c.conname);
 END LOOP;
END $$;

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
   p.unit_id=a.unit_id OR b.base_unit_id<>a.unit_id OR a.kind='waive' OR l.kind IS DISTINCT FROM expected_kind OR l.amount<>p.amount
   OR l.billing_unit_id IS DISTINCT FROM p.unit_id OR l.business_key<>'settlement:'||a.id::text||':'||p.unit_id::text OR u.quote_status<>'confirmed'
   OR u.scope->>'kind' IS DISTINCT FROM 'marketing_increment' OR u.scope->>'budgetId' IS DISTINCT FROM b.id::text
   OR NOT EXISTS(SELECT 1 FROM jsonb_array_elements(u.quote_snapshot->'lines') q WHERE q->>'key'=a.line_key)
   OR NOT EXISTS(SELECT 1 FROM jsonb_array_elements(a.document->'GrantPostings') j WHERE j->>'UnitID'=p.unit_id::text
    AND j->>'ReservationID'=p.reservation_id::text AND j->>'LedgerID'=p.ledger_id::text AND (j->>'Amount')::bigint=p.amount)
  )
 ) THEN RAISE EXCEPTION 'BILLING_SETTLEMENT_GRANT_MISMATCH'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_settlement_grant_posting_check AFTER INSERT ON billing_settlement_grant_postings
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION billing_check_settlement_receipt();
