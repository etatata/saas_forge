ALTER TABLE ai_runs
    ADD COLUMN IF NOT EXISTS idempotency_key text;

CREATE UNIQUE INDEX IF NOT EXISTS idx_ai_runs_workspace_idempotency
    ON ai_runs (workspace_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;
