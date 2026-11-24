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
