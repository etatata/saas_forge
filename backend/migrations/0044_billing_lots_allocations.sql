-- 7.1: preserve the source of Credits and the allocation of each reservation.
CREATE TABLE IF NOT EXISTS billing_credit_grant_lots (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES workspaces(id),
  source_kind text NOT NULL CHECK(source_kind IN ('grant','refund','adjustment')),
  source_ref text NOT NULL,
  amount bigint NOT NULL CHECK(amount>0),
  available_amount bigint NOT NULL CHECK(available_amount>=0 AND available_amount<=amount),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(workspace_id,source_kind,source_ref)
);

CREATE TABLE IF NOT EXISTS billing_credit_allocations (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES workspaces(id),
  grant_lot_id uuid NOT NULL REFERENCES billing_credit_grant_lots(id),
  reservation_id uuid NOT NULL REFERENCES billing_reservations(id),
  amount bigint NOT NULL CHECK(amount>0),
  settled_amount bigint NOT NULL DEFAULT 0 CHECK(settled_amount>=0 AND settled_amount<=amount),
  released_amount bigint NOT NULL DEFAULT 0 CHECK(released_amount>=0 AND released_amount<=amount),
  status text NOT NULL DEFAULT 'open' CHECK(status IN ('open','settled','released','partially_settled')),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(reservation_id,grant_lot_id)
);

ALTER TABLE billing_ledger ADD COLUMN IF NOT EXISTS grant_lot_id uuid;
ALTER TABLE billing_ledger ADD COLUMN IF NOT EXISTS allocation_id uuid;
ALTER TABLE billing_wallets ADD COLUMN IF NOT EXISTS refund_reserved bigint NOT NULL DEFAULT 0 CHECK(refund_reserved>=0);
ALTER TABLE billing_ledger ADD COLUMN IF NOT EXISTS refund_reserved_delta bigint NOT NULL DEFAULT 0;
ALTER TABLE billing_ledger DROP CONSTRAINT IF EXISTS billing_ledger_grant_lot_fk;
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_grant_lot_fk FOREIGN KEY(grant_lot_id) REFERENCES billing_credit_grant_lots(id);
ALTER TABLE billing_ledger DROP CONSTRAINT IF EXISTS billing_ledger_allocation_fk;
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_allocation_fk FOREIGN KEY(allocation_id) REFERENCES billing_credit_allocations(id);
CREATE INDEX IF NOT EXISTS billing_credit_lots_workspace_available ON billing_credit_grant_lots(workspace_id,available_amount,created_at,id);
CREATE INDEX IF NOT EXISTS billing_credit_allocations_reservation ON billing_credit_allocations(reservation_id,status,id);

-- Preserve canonical rows created by 0043 before the lot tables existed.
INSERT INTO billing_credit_grant_lots(id,workspace_id,source_kind,source_ref,amount,available_amount,created_at)
SELECT md5('billing-lot:'||l.id::text)::uuid,l.workspace_id,
       CASE WHEN l.kind='generation_refund' THEN 'refund' ELSE 'grant' END,
       l.business_key,l.amount,l.amount,l.created_at
FROM billing_ledger l
WHERE l.kind IN ('grant','generation_refund') AND l.grant_lot_id IS NULL
ON CONFLICT(workspace_id,source_kind,source_ref) DO NOTHING;

UPDATE billing_ledger l
SET grant_lot_id=g.id
FROM billing_credit_grant_lots g
WHERE l.grant_lot_id IS NULL
  AND g.workspace_id=l.workspace_id
  AND g.source_ref=l.business_key
  AND ((l.kind='grant' AND g.source_kind='grant') OR (l.kind='generation_refund' AND g.source_kind='refund'));
