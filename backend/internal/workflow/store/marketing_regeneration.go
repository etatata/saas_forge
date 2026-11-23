package workflowstore

import (
	"context"
	"time"

	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
)

// AppendMarketingRegeneration starts a new preview within the original paid run.
func (s *Store) AppendMarketingRegeneration(ctx context.Context, run workflow.Run, root string, at time.Time) error {
	if _, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_jobs(id,workspace_id,run_id,job_key,kind,created_at,next_run_at)
 VALUES($1,$2,$3,'regenerate:'||$1::uuid::text,'marketing_regeneration',$4,$4)`, root, run.WorkspaceID, run.ID, at); err != nil {
		return err
	}
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_outbox(id,workspace_id,run_id,job_id,kind,occurred_at)
 VALUES($1,$2,$3,$4,'regeneration_ready',$5)`, kernel.NewID(), run.WorkspaceID, run.ID, root, at)
	return err
}
