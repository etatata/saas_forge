-- Billing-owned immutable grant evidence for operational audit constraints.
-- DISTINCT makes this restricted metadata projection non-updatable.
CREATE VIEW billing_operational_grant_facts AS
 SELECT DISTINCT l.workspace_id,l.id AS ledger_id,l.grant_lot_id AS lot_id,l.business_key,l.amount,
 g.source_kind,g.source_ref,g.amount AS original_lot_amount,t.transaction_ref
 FROM billing_ledger l
 JOIN billing_credit_grant_lots g ON g.workspace_id=l.workspace_id AND g.id=l.grant_lot_id
 JOIN billing_transaction_groups t ON t.workspace_id=l.workspace_id AND t.id=l.transaction_group_id
 WHERE l.kind='grant' AND l.reservation_id IS NULL AND l.business_key LIKE 'ops-credit:%';
