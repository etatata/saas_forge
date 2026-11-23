-- Provider attempts and verified outcomes are payment-owned facts. Raw
-- provider payloads stay outside this table after adapter verification.
CREATE TABLE payment_attempts (
 id uuid PRIMARY KEY,
 order_id uuid NOT NULL REFERENCES payment_orders(id),
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 provider text NOT NULL CHECK(provider ~ '^[a-z][a-z0-9_.:-]{1,63}$'),
 request_key text NOT NULL CHECK(request_key ~ '^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$'),
 currency text NOT NULL CHECK(currency IN ('CNY','USD')),
 amount_minor bigint NOT NULL CHECK(amount_minor>0),
 status text NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','unknown','succeeded','failed','late_success')),
 provider_trade_id text,
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 UNIQUE(workspace_id,request_key),
 UNIQUE(provider,provider_trade_id),
 FOREIGN KEY(workspace_id,order_id) REFERENCES payment_orders(workspace_id,id),
 CHECK(status IN ('pending','unknown','failed') OR provider_trade_id IS NOT NULL)
);
CREATE INDEX payment_attempts_order_created ON payment_attempts(order_id,created_at DESC,id);
CREATE INDEX payment_attempts_unknown ON payment_attempts(status,updated_at) WHERE status='unknown';
