-- Durable lease and idempotency metadata used by the canonical repositories.
ALTER TABLE notification_outbox
    ADD COLUMN IF NOT EXISTS lease_owner text,
    ADD COLUMN IF NOT EXISTS lease_until timestamptz,
    ADD COLUMN IF NOT EXISTS delivered_at timestamptz;

ALTER TABLE credit_reservations
    ADD COLUMN IF NOT EXISTS metadata jsonb NOT NULL DEFAULT '{}';

ALTER TABLE auth_tokens
    ADD COLUMN IF NOT EXISTS metadata jsonb NOT NULL DEFAULT '{}';

CREATE INDEX IF NOT EXISTS idx_notification_outbox_claimable
    ON notification_outbox (status, available_at, lease_until);
