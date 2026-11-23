package creationstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"dianying.local/backend/internal/creation"
	"dianying.local/backend/internal/kernel"
)

func (s *Store) DBNow(ctx context.Context) (time.Time, error) {
	var at time.Time
	err := s.tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&at)
	return at.UTC(), err
}

func (s *Store) LockExecutionTask(ctx context.Context, wid, id string) (string, error) {
	var request string
	err := s.tx.QueryRowContext(ctx, `SELECT request_id::text FROM creation_video_tasks WHERE workspace_id=$1 AND id=$2 FOR UPDATE`, wid, id).Scan(&request)
	if errors.Is(err, sql.ErrNoRows) {
		return "", kernel.ErrNotFound
	}
	return request, err
}
func (s *Store) FindLocalFailure(ctx context.Context, wid, resultID string) (creation.LocalExecutionFailure, bool, error) {
	var out creation.LocalExecutionFailure
	err := s.tx.QueryRowContext(ctx, `SELECT video_task_id::text,request_id::text,run_id::text,job_id::text,job_result_id::text,job_fence,reason_code,occurred_at,recorded_at FROM creation_task_events WHERE workspace_id=$1 AND job_result_id=$2 AND kind='local_execution_failed'`, wid, resultID).Scan(&out.TaskID, &out.RequestID, &out.RunID, &out.JobID, &out.ResultID, &out.Fence, &out.ReasonCode, &out.OccurredAt, &out.RecordedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	out.OccurredAt = out.OccurredAt.UTC()
	out.RecordedAt = out.RecordedAt.UTC()
	return out, err == nil, err
}
func (s *Store) InsertLocalFailure(ctx context.Context, wid string, in creation.LocalExecutionFailure) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO creation_task_events(id,workspace_id,video_task_id,kind,request_id,run_id,job_id,job_result_id,job_fence,result_status,reason_code,occurred_at,recorded_at) VALUES($1,$2,$3,'local_execution_failed',$4,$5,$6,$7,$8,'failed',$9,$10,$11)`, kernel.NewID(), wid, in.TaskID, in.RequestID, in.RunID, in.JobID, in.ResultID, in.Fence, in.ReasonCode, in.OccurredAt, in.RecordedAt)
	return err
}

var _ creation.LocalFailureStore = (*Store)(nil)
