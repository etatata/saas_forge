-- 7.2: durable application hand-off after an atomic quote confirmation.
CREATE TABLE IF NOT EXISTS workflow_submissions (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES workspaces(id),
  project_ref text NOT NULL,
  project_revision bigint NOT NULL CHECK(project_revision>=0),
  billing_unit_id uuid NOT NULL REFERENCES billing_units(id),
  idempotency_key text NOT NULL,
  status text NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','claimed','completed','failed')),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE(workspace_id,idempotency_key),
  UNIQUE(billing_unit_id)
);
CREATE INDEX IF NOT EXISTS workflow_submissions_workspace_created ON workflow_submissions(workspace_id,created_at,id);

CREATE TABLE workflow_submission_receipts (
 workspace_id uuid NOT NULL REFERENCES workspaces(id),
 idempotency_key text NOT NULL,
 submission_id uuid NOT NULL REFERENCES workflow_submissions(id),
 PRIMARY KEY(workspace_id,idempotency_key)
);
