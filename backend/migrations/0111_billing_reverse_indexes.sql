-- Reverse lookups used by source conservation. Keep all existing identities,
-- checks, immutable facts, and deferred constraint triggers unchanged.
CREATE INDEX billing_allocations_grant_lot ON billing_credit_allocations(grant_lot_id);
CREATE INDEX billing_ledger_grant_lot_kind ON billing_ledger(grant_lot_id,kind)
 WHERE grant_lot_id IS NOT NULL;
CREATE INDEX billing_postings_allocation_ledger ON billing_ledger_allocations(allocation_id,ledger_id);
