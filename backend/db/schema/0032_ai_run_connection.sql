ALTER TABLE ai_runs
    ADD COLUMN connection_revision bigint,
    ADD COLUMN submitted_model text,
    ADD COLUMN upstream_request_id text;
CREATE UNIQUE INDEX ai_runs_provider_request ON ai_runs(provider_id, upstream_request_id)
    WHERE upstream_request_id IS NOT NULL;
