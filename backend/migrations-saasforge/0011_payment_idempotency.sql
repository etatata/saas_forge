ALTER TABLE payment_orders ADD COLUMN IF NOT EXISTS idempotency_key text;

UPDATE payment_orders
SET idempotency_key = 'legacy:' || id::text
WHERE idempotency_key IS NULL;

ALTER TABLE payment_orders ALTER COLUMN idempotency_key SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS payment_orders_idempotency_key_uq ON payment_orders (idempotency_key);
