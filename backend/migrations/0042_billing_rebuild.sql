DO $$
DECLARE n bigint;
BEGIN
  SELECT COALESCE((SELECT count(*) FROM credits_wallets),0)+COALESCE((SELECT count(*) FROM credits_ledger),0)+COALESCE((SELECT count(*) FROM billing_quotes),0)+COALESCE((SELECT count(*) FROM billing_outbox),0)+COALESCE((SELECT count(*) FROM billing_protected_deliveries),0) INTO n;
  IF n <> 0 THEN RAISE EXCEPTION 'BILLING_LEGACY_DATA_PRESENT: 0020-0022 require row-level mapping before billing rebuild'; END IF;
END $$;

CREATE TABLE billing_wallets (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL UNIQUE REFERENCES workspaces(id),
 available bigint NOT NULL DEFAULT 0 CHECK(available>=0), reserved bigint NOT NULL DEFAULT 0 CHECK(reserved>=0)
);
CREATE TABLE billing_ledger (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id),
 business_key text NOT NULL UNIQUE, kind text NOT NULL CHECK(kind IN ('grant','generation_reserve','generation_release','generation_settle','generation_refund','refund_reserve','refund_release','refund_commit')),
 available_delta bigint NOT NULL, reserved_delta bigint NOT NULL, amount bigint NOT NULL CHECK(amount>0),
 transaction_group_id uuid, billing_unit_id uuid, reservation_id uuid, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE billing_reservations (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id), business_key text NOT NULL UNIQUE,
 kind text NOT NULL CHECK(kind IN ('generation','refund')), amount bigint NOT NULL CHECK(amount>0), status text NOT NULL DEFAULT 'open' CHECK(status IN ('open','released','settled','committed')), created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE billing_units (
 id uuid PRIMARY KEY, workspace_id uuid NOT NULL REFERENCES workspaces(id), business_key text NOT NULL UNIQUE,
 scope jsonb NOT NULL DEFAULT '{}'::jsonb, quote_snapshot jsonb NOT NULL DEFAULT '{}'::jsonb, status text NOT NULL DEFAULT 'open' CHECK(status IN ('open','settled','refunded','released')), created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_reservation_fk FOREIGN KEY(reservation_id) REFERENCES billing_reservations(id);
ALTER TABLE billing_ledger ADD CONSTRAINT billing_ledger_unit_fk FOREIGN KEY(billing_unit_id) REFERENCES billing_units(id);
CREATE INDEX billing_ledger_workspace_created ON billing_ledger(workspace_id,created_at,id);
CREATE INDEX billing_reservations_workspace_status ON billing_reservations(workspace_id,status,kind);
