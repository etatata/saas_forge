package creationstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/kernel"
)

type MarketingTaskStatus struct {
	ScopeID, State  string
	Cycle, Revision int64
	UpdatedAt       time.Time
	WaitKind        *string
	DeadlineAt      *time.Time
}

// ReadMarketingTaskStatus joins the wait to the exact current task revision.
func (s *Store) ReadMarketingTaskStatus(ctx context.Context, wid, project, task string) (MarketingTaskStatus, error) {
	var out MarketingTaskStatus
	err := s.tx.QueryRowContext(ctx, `SELECT COALESCE(t.execution_scope_id::text,''), t.status, t.outcome_revision,
 t.execution_cycle,t.updated_at,w.kind,w.expires_at
 FROM creation_video_tasks t
 JOIN creation_requests r ON r.workspace_id=t.workspace_id AND r.id=t.request_id AND r.project_id=t.project_id
 LEFT JOIN creation_task_waits w ON w.workspace_id=t.workspace_id AND w.video_task_id=t.id
  AND w.task_revision=t.outcome_revision AND w.task_status=t.status
  AND w.scope_id IS NOT DISTINCT FROM t.execution_scope_id AND w.cycle=t.execution_cycle
  AND (w.kind<>'sample' OR NOT workflow_sample_wait_continued(w.workspace_id,w.scope_id,w.cycle))
 WHERE t.workspace_id=$1 AND t.project_id=$2 AND t.id=$3 AND r.workflow_type='marketing_video'
 AND t.kind IN ('single','variant')`, wid, project, task).Scan(
		&out.ScopeID, &out.State, &out.Revision, &out.Cycle, &out.UpdatedAt, &out.WaitKind, &out.DeadlineAt)
	if errors.Is(err, sql.ErrNoRows) {
		return MarketingTaskStatus{}, kernel.ErrNotFound
	}
	return out, err
}
