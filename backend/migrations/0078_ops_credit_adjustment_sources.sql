-- Preserve old positive documents and facts. Negative adjustments name exactly
-- one completed, nonpurchase operational grant; a lot label is not proof.
ALTER TABLE ops_credit_requests ADD COLUMN source_lot_id uuid;
ALTER TABLE ops_credit_requests ADD CONSTRAINT ops_credit_source_workspace_fk
 FOREIGN KEY(workspace_id,source_lot_id) REFERENCES billing_credit_grant_lots(workspace_id,id) DEFERRABLE INITIALLY DEFERRED;
ALTER TABLE ops_credit_requests DROP CONSTRAINT ops_credit_requests_credits_check;
ALTER TABLE ops_credit_requests ADD CONSTRAINT ops_credit_signed_amount CHECK(credits<>0 AND credits>'-9223372036854775808'::bigint);
ALTER TABLE ops_credit_requests ADD CONSTRAINT ops_credit_source_shape CHECK(
 (credits>0 AND source_lot_id IS NULL) OR (credits<0 AND kind='adjustment' AND source_lot_id IS NOT NULL));
ALTER TABLE ops_credit_requests ADD CONSTRAINT ops_credit_source_document CHECK(
 (document->'input'->>'sourceLotId') IS NOT DISTINCT FROM source_lot_id::text);
ALTER TABLE ops_credit_receipts DROP CONSTRAINT ops_credit_receipts_credits_check;
ALTER TABLE ops_credit_receipts ADD CONSTRAINT ops_credit_receipt_signed_amount CHECK(credits<>0 AND credits>'-9223372036854775808'::bigint);
ALTER TABLE ops_credit_receipts DROP CONSTRAINT ops_credit_receipts_lot_id_key;
CREATE UNIQUE INDEX ops_credit_positive_lot_once ON ops_credit_receipts(lot_id) WHERE credits>0;
-- DISTINCT keeps this owner-controlled proof projection non-updatable.
CREATE VIEW ops_nonpurchase_grant_facts AS
 SELECT DISTINCT r.id AS request_id,r.workspace_id,r.kind,r.credits,c.ledger_id,c.lot_id
 FROM ops_credit_requests r JOIN ops_credit_receipts c
 ON c.request_id=r.id AND c.workspace_id=r.workspace_id AND c.credits=r.credits
 WHERE r.credits>0 AND r.source_lot_id IS NULL AND r.kind IN ('trial','compensation','adjustment');
