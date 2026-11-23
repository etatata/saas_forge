CREATE TABLE ops_credit_receipts (
 id uuid PRIMARY KEY,
 request_id uuid NOT NULL UNIQUE,
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 ledger_id uuid NOT NULL UNIQUE,
 lot_id uuid NOT NULL UNIQUE,
 credits bigint NOT NULL CHECK(credits>0),
 recorded_at timestamptz NOT NULL,
 document jsonb NOT NULL,
 FOREIGN KEY(workspace_id,request_id) REFERENCES ops_credit_requests(workspace_id,id),
 FOREIGN KEY(workspace_id,ledger_id) REFERENCES billing_ledger(workspace_id,id),
 FOREIGN KEY(workspace_id,lot_id) REFERENCES billing_credit_grant_lots(workspace_id,id),
 CHECK(COALESCE(document->>'id'=id::text AND (document->>'recordedAt')::timestamptz=recorded_at
 AND document->'request'->>'id'=request_id::text AND document->'posting'->>'requestId'=request_id::text
 AND document->'posting'->>'workspaceId'=workspace_id::text AND document->'posting'->>'ledgerId'=ledger_id::text
 AND document->'posting'->>'lotId'=lot_id::text AND (document->'posting'->>'credits')::bigint=credits,false))
);
CREATE FUNCTION ops_credit_receipt_source() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE request ops_credit_requests;
BEGIN
 SELECT * INTO request FROM ops_credit_requests WHERE id=NEW.request_id AND workspace_id=NEW.workspace_id;
 IF NOT FOUND OR request.document IS DISTINCT FROM NEW.document->'request' OR request.credits<>NEW.credits
 THEN RAISE EXCEPTION 'OPS_CREDIT_REQUEST_MISMATCH'; END IF;
 IF NOT EXISTS(SELECT 1 FROM billing_operational_grant_facts g WHERE g.workspace_id=NEW.workspace_id AND g.ledger_id=NEW.ledger_id
 AND g.lot_id=NEW.lot_id AND g.amount=NEW.credits AND g.original_lot_amount=NEW.credits
 AND g.business_key='ops-credit:'||NEW.request_id::text AND g.source_ref=g.business_key
 AND g.source_kind=CASE WHEN request.kind='adjustment' THEN 'adjustment' ELSE 'grant' END
 AND g.transaction_ref=billing_current_transaction_ref())
 THEN RAISE EXCEPTION 'OPS_CREDIT_POSTING_MISMATCH'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER ops_credit_receipt_source BEFORE INSERT ON ops_credit_receipts FOR EACH ROW EXECUTE FUNCTION ops_credit_receipt_source();
CREATE TRIGGER ops_credit_receipt_immutable BEFORE UPDATE OR DELETE ON ops_credit_receipts FOR EACH ROW EXECUTE FUNCTION ops_forbid_audit_mutation();
CREATE TRIGGER ops_credit_receipt_no_truncate BEFORE TRUNCATE ON ops_credit_receipts FOR EACH STATEMENT EXECUTE FUNCTION ops_forbid_audit_mutation();
-- Ops-owned minimal completed posting evidence for billing's commit check.
CREATE VIEW ops_credit_posting_facts AS
 SELECT DISTINCT r.id AS request_id,r.workspace_id,r.credits,c.ledger_id,c.lot_id
 FROM ops_credit_requests r JOIN ops_credit_receipts c ON c.request_id=r.id AND c.workspace_id=r.workspace_id AND c.credits=r.credits;
