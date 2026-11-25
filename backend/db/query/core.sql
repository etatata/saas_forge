-- name: GetUserByEmail :one
SELECT id, email, password_hash, email_verified_at, locale, created_at, updated_at
FROM users
WHERE email = $1;

-- name: GetWorkspaceCredits :one
SELECT workspace_id, balance, updated_at
FROM credit_accounts
WHERE workspace_id = $1;

-- name: ListPublishedContent :many
SELECT id, slug, kind, status, locale, title, body, seo, published_at, created_at, updated_at
FROM content_entries
WHERE locale = $1 AND status = 'published'
ORDER BY published_at DESC NULLS LAST, created_at DESC;

-- name: InsertNotificationOutbox :one
INSERT INTO notification_outbox (kind, locale, recipient, payload)
VALUES ($1, $2, $3, $4)
RETURNING id, kind, locale, recipient, payload, status, attempts, available_at, sent_at, created_at;

-- name: ClaimNotificationOutbox :one
UPDATE notification_outbox
SET status = 'processing', attempts = attempts + 1, lease_owner = $1, lease_until = now() + ($2 * interval '1 second')
WHERE id = (
    SELECT id FROM notification_outbox
    WHERE status IN ('pending', 'retrying')
      AND available_at <= now()
      AND (lease_until IS NULL OR lease_until <= now())
    ORDER BY available_at, created_at
    FOR UPDATE SKIP LOCKED
    LIMIT 1
)
RETURNING id, kind, locale, recipient, payload, status, attempts, available_at, sent_at, created_at;

-- name: RecordNotificationDelivery :one
UPDATE notification_outbox
SET status = $2,
    delivered_at = CASE WHEN $2 = 'delivered' THEN now() ELSE delivered_at END,
    sent_at = CASE WHEN $2 = 'delivered' THEN now() ELSE sent_at END,
    lease_owner = NULL, lease_until = NULL
WHERE id = $1
RETURNING id, kind, locale, recipient, payload, status, attempts, available_at, sent_at, created_at;

-- name: GetUserSession :one
SELECT s.id, s.user_id, s.expires_at, s.revoked_at
FROM sessions s
WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > now();
