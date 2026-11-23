CREATE OR REPLACE FUNCTION ops_credit_receipt_source() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE request ops_credit_requests;
BEGIN
 SELECT * INTO request FROM ops_credit_requests WHERE id=NEW.request_id AND workspace_id=NEW.workspace_id;
 IF NOT FOUND OR request.document IS DISTINCT FROM NEW.document->'request' OR request.credits<>NEW.credits
 THEN RAISE EXCEPTION 'OPS_CREDIT_REQUEST_MISMATCH'; END IF;
 IF NOT EXISTS(SELECT 1 FROM billing_operational_credit_facts g WHERE g.workspace_id=NEW.workspace_id AND g.ledger_id=NEW.ledger_id
 AND g.lot_id=NEW.lot_id AND g.credits=NEW.credits AND g.business_key='ops-credit:'||NEW.request_id::text
 AND g.transaction_ref=billing_current_transaction_ref()
 AND (
  (request.credits>0 AND request.source_lot_id IS NULL AND g.kind='grant' AND g.original_lot_amount=request.credits
   AND g.source_ref=g.business_key AND g.source_kind=CASE WHEN request.kind='adjustment' THEN 'adjustment' ELSE 'grant' END)
  OR (request.credits<0 AND request.kind='adjustment' AND request.source_lot_id=NEW.lot_id AND g.kind='adjustment_debit'
   AND EXISTS(SELECT 1 FROM ops_nonpurchase_grant_facts origin WHERE origin.workspace_id=NEW.workspace_id AND origin.lot_id=NEW.lot_id
    AND g.source_ref='ops-credit:'||origin.request_id::text AND g.original_lot_amount=origin.credits
    AND g.source_kind=CASE WHEN origin.kind='adjustment' THEN 'adjustment' ELSE 'grant' END
    AND EXISTS(SELECT 1 FROM billing_operational_grant_facts original WHERE original.workspace_id=origin.workspace_id
     AND original.ledger_id=origin.ledger_id AND original.lot_id=origin.lot_id AND original.amount=origin.credits
     AND original.business_key=g.source_ref AND original.source_ref=g.source_ref)))
 )) THEN RAISE EXCEPTION 'OPS_CREDIT_POSTING_MISMATCH'; END IF;
 RETURN NEW;
END $$;
