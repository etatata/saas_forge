ALTER TABLE users
    ADD COLUMN IF NOT EXISTS nickname text NOT NULL DEFAULT '';

ALTER TABLE workspaces
    ADD COLUMN IF NOT EXISTS revision bigint NOT NULL DEFAULT 0;

ALTER TABLE workspace_members
    ADD COLUMN IF NOT EXISTS revision bigint NOT NULL DEFAULT 0;

ALTER TABLE workspace_invitations
    ADD COLUMN IF NOT EXISTS issuer_id uuid REFERENCES users(id),
    ADD COLUMN IF NOT EXISTS idempotency_key text,
    ADD COLUMN IF NOT EXISTS revoked_at timestamptz;

CREATE TABLE IF NOT EXISTS workspace_creation_receipts (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    idempotency_key text NOT NULL,
    name text NOT NULL,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, idempotency_key)
);

CREATE TABLE IF NOT EXISTS workspace_invitation_accept_receipts (
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    idempotency_key text NOT NULL,
    token_hash text NOT NULL,
    workspace_id uuid NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, idempotency_key)
);

DROP INDEX IF EXISTS idx_workspace_invitations_pending;

CREATE UNIQUE INDEX IF NOT EXISTS idx_workspace_invitations_pending
    ON workspace_invitations (workspace_id, email)
    WHERE accepted_at IS NULL AND revoked_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_workspace_invitations_idempotency
    ON workspace_invitations (workspace_id, issuer_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;
