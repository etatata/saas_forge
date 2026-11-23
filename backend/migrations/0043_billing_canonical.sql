-- 2.19: canonical billing-owned quote, dispatch and delivery-protection records.
-- The legacy tables remain readable for historical migration evidence, but all
-- new business writes use these billing-owned tables.
ALTER TABLE billing_units ADD COLUMN IF NOT EXISTS quote_status text NOT NULL DEFAULT 'open';
ALTER TABLE billing_units ADD COLUMN IF NOT EXISTS expires_at timestamptz;
ALTER TABLE billing_units DROP CONSTRAINT IF EXISTS billing_units_quote_status_check;
ALTER TABLE billing_units ADD CONSTRAINT billing_units_quote_status_check CHECK (quote_status IN ('open','confirmed','expired'));

CREATE TABLE IF NOT EXISTS billing_dispatch_outbox (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES workspaces(id),
  business_key text NOT NULL UNIQUE,
  unit_id uuid NOT NULL REFERENCES billing_units(id),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS billing_delivery_protections (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES workspaces(id),
  business_key text NOT NULL UNIQUE,
  amount bigint NOT NULL CHECK(amount>0),
  status text NOT NULL DEFAULT 'open' CHECK(status IN ('open','closed')),
  created_at timestamptz NOT NULL DEFAULT now()
);

-- Copy any rows created by the pre-2.19 prototype into the canonical ledger.
-- A deployment that already ran 0042 has empty legacy tables; this remains
-- useful for databases that received prototype writes during the transition.
INSERT INTO billing_wallets(id,workspace_id,available,reserved)
SELECT id,workspace_id,available,reserved FROM credits_wallets
ON CONFLICT(workspace_id) DO UPDATE SET available=EXCLUDED.available,reserved=EXCLUDED.reserved;

INSERT INTO billing_ledger(id,workspace_id,business_key,kind,available_delta,reserved_delta,amount,created_at)
SELECT id,workspace_id,business_key,
       CASE kind WHEN 'reserve' THEN 'generation_reserve' WHEN 'release' THEN 'generation_release'
                 WHEN 'settle' THEN 'generation_settle' WHEN 'refund' THEN 'generation_refund' ELSE kind END,
       available_delta,reserved_delta,amount,created_at
FROM credits_ledger
ON CONFLICT(business_key) DO NOTHING;

INSERT INTO billing_units(id,workspace_id,business_key,scope,quote_snapshot,status,quote_status,expires_at)
SELECT md5('legacy-quote:'||q.id)::uuid,q.workspace_id,'quote:'||q.id,'{}'::jsonb,
       jsonb_build_object('estimateCredits',q.estimate_credits,'maxCredits',q.max_credits),
       'open',q.status,q.expires_at
FROM billing_quotes q
ON CONFLICT(business_key) DO NOTHING;

INSERT INTO billing_dispatch_outbox(id,workspace_id,business_key,unit_id,created_at)
SELECT o.id,o.workspace_id,'quote:'||o.quote_id,md5('legacy-quote:'||o.quote_id)::uuid,o.created_at
FROM billing_outbox o
ON CONFLICT(business_key) DO NOTHING;

INSERT INTO billing_delivery_protections(id,workspace_id,business_key,amount,status,created_at)
SELECT id,workspace_id,business_key,amount,status,created_at
FROM billing_protected_deliveries
ON CONFLICT(business_key) DO NOTHING;
