-- Refuse an upgrade when historical Credits cannot be mapped to source lots.
-- This intentionally does not invent FIFO allocations or opening grants.
DO $$
BEGIN
 IF EXISTS (
  SELECT 1 FROM billing_wallets w
  WHERE w.available <> COALESCE((SELECT sum(g.available_amount) FROM billing_credit_grant_lots g WHERE g.workspace_id=w.workspace_id),0)
    OR w.reserved <> COALESCE((SELECT sum(a.amount-a.settled_amount-a.released_amount) FROM billing_credit_allocations a JOIN billing_reservations r ON r.id=a.reservation_id WHERE a.workspace_id=w.workspace_id AND r.kind='generation'),0)
    OR w.refund_reserved <> COALESCE((SELECT sum(a.amount-a.settled_amount-a.released_amount) FROM billing_credit_allocations a JOIN billing_reservations r ON r.id=a.reservation_id WHERE a.workspace_id=w.workspace_id AND r.kind='refund'),0)
    OR w.available <> COALESCE((SELECT sum(l.available_delta) FROM billing_ledger l WHERE l.workspace_id=w.workspace_id),0)
    OR w.reserved <> COALESCE((SELECT sum(l.reserved_delta) FROM billing_ledger l WHERE l.workspace_id=w.workspace_id),0)
    OR w.refund_reserved <> COALESCE((SELECT sum(l.refund_reserved_delta) FROM billing_ledger l WHERE l.workspace_id=w.workspace_id),0)
 ) OR EXISTS (
  SELECT 1 FROM billing_reservations r
  WHERE r.amount <> COALESCE((SELECT sum(a.amount) FROM billing_credit_allocations a WHERE a.reservation_id=r.id AND a.workspace_id=r.workspace_id),0)
 ) OR EXISTS (
  SELECT 1 FROM billing_reservations r
  WHERE COALESCE((SELECT sum(a.settled_amount) FROM billing_credit_allocations a WHERE a.reservation_id=r.id),0)
      <> COALESCE((SELECT sum(l.amount) FROM billing_ledger l WHERE l.reservation_id=r.id AND ((r.kind='generation' AND l.kind='generation_settle') OR (r.kind='refund' AND l.kind='refund_commit'))),0)
     OR COALESCE((SELECT sum(a.released_amount) FROM billing_credit_allocations a WHERE a.reservation_id=r.id),0)
      <> COALESCE((SELECT sum(l.amount) FROM billing_ledger l WHERE l.reservation_id=r.id AND ((r.kind='generation' AND l.kind='generation_release') OR (r.kind='refund' AND l.kind='refund_release'))),0)
 ) THEN
  RAISE EXCEPTION 'BILLING_SOURCE_MAPPING_REQUIRED: preserve source ledger and map historical reservations and consumed Credits before upgrading';
 END IF;
END $$;

ALTER TABLE billing_credit_allocations ADD CONSTRAINT billing_allocation_conservation CHECK(settled_amount+released_amount<=amount);
ALTER TABLE billing_credit_grant_lots ADD CONSTRAINT billing_lot_workspace_id UNIQUE(workspace_id,id);
ALTER TABLE billing_reservations ADD CONSTRAINT billing_reservation_workspace_id UNIQUE(workspace_id,id);
ALTER TABLE billing_credit_allocations ADD CONSTRAINT billing_allocation_lot_workspace_fk FOREIGN KEY(workspace_id,grant_lot_id) REFERENCES billing_credit_grant_lots(workspace_id,id);
ALTER TABLE billing_credit_allocations ADD CONSTRAINT billing_allocation_reservation_workspace_fk FOREIGN KEY(workspace_id,reservation_id) REFERENCES billing_reservations(workspace_id,id);
