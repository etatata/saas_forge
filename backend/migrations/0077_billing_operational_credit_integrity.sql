-- Never grandfather reserved-namespace posting history without its source audit.
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM billing_ledger l WHERE l.business_key LIKE 'ops-credit:%' AND
 (l.kind<>'grant' OR NOT EXISTS(SELECT 1 FROM ops_credit_posting_facts f WHERE f.workspace_id=l.workspace_id AND f.ledger_id=l.id
 AND f.lot_id=l.grant_lot_id AND f.credits=l.amount AND 'ops-credit:'||f.request_id::text=l.business_key)))
 THEN RAISE EXCEPTION 'BILLING_OPS_MAPPING_REQUIRED'; END IF;
END $$;
CREATE FUNCTION billing_operational_credit_complete() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.kind<>'grant' OR NEW.business_key !~ '^ops-credit:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
 OR NOT EXISTS(SELECT 1 FROM ops_credit_posting_facts f WHERE f.workspace_id=NEW.workspace_id AND f.ledger_id=NEW.id
 AND f.lot_id=NEW.grant_lot_id AND f.credits=NEW.amount AND 'ops-credit:'||f.request_id::text=NEW.business_key)
 THEN RAISE EXCEPTION 'BILLING_OPS_SOURCE_REQUIRED'; END IF;
 RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER billing_operational_credit_complete AFTER INSERT ON billing_ledger DEFERRABLE INITIALLY DEFERRED
 FOR EACH ROW WHEN (NEW.business_key LIKE 'ops-credit:%') EXECUTE FUNCTION billing_operational_credit_complete();
