package opsstore

import (
	"context"
	"database/sql"
	"errors"

	"dianying.local/backend/internal/ops"
)

const workQualityAppealColumns = `id::text,workspace_id::text,actor_id::text,action_id::text,
 work_version_id::text,file_id::text,file_version_id::text,file_sha256,reason_code,submitted_at`

func scanWorkQualityAppeal(row *sql.Row) (ops.WorkQualityAppeal, bool, error) {
	var out ops.WorkQualityAppeal
	err := row.Scan(&out.ID, &out.WorkspaceID, &out.ActorID, &out.ActionID, &out.WorkVersionID,
		&out.FileID, &out.FileVersionID, &out.FileSHA256, &out.ReasonCode, &out.SubmittedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	out.SubmittedAt = out.SubmittedAt.UTC()
	return out, err == nil, err
}

func (s *Store) InsertWorkQualityAppeal(ctx context.Context, appeal ops.WorkQualityAppeal) (bool, error) {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO ops_work_quality_appeals
 (id,workspace_id,actor_id,action_id,work_version_id,file_id,file_version_id,file_sha256,reason_code,submitted_at)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
 ON CONFLICT(workspace_id,actor_id,action_id) DO NOTHING`,
		appeal.ID, appeal.WorkspaceID, appeal.ActorID, appeal.ActionID, appeal.WorkVersionID, appeal.FileID,
		appeal.FileVersionID, appeal.FileSHA256, appeal.ReasonCode, appeal.SubmittedAt)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (s *Store) FindWorkQualityAppealAction(ctx context.Context, workspaceID, actorID, actionID string) (ops.WorkQualityAppeal, bool, error) {
	return scanWorkQualityAppeal(s.tx.QueryRowContext(ctx, `SELECT `+workQualityAppealColumns+
		` FROM ops_work_quality_appeals WHERE workspace_id=$1 AND actor_id=$2 AND action_id=$3`, workspaceID, actorID, actionID))
}

func (s *Store) FindLatestWorkQualityAppeal(ctx context.Context, workspaceID, versionID string) (ops.WorkQualityAppeal, bool, error) {
	return scanWorkQualityAppeal(s.tx.QueryRowContext(ctx, `SELECT `+workQualityAppealColumns+
		` FROM ops_work_quality_appeals WHERE workspace_id=$1 AND work_version_id=$2 ORDER BY submitted_at DESC,id DESC LIMIT 1`, workspaceID, versionID))
}

func (s *Store) FindWorkQualityAppeal(ctx context.Context, workspaceID, appealID string) (ops.WorkQualityAppeal, bool, error) {
	return scanWorkQualityAppeal(s.tx.QueryRowContext(ctx, `SELECT `+workQualityAppealColumns+
		` FROM ops_work_quality_appeals WHERE workspace_id=$1 AND id=$2`, workspaceID, appealID))
}

var _ ops.WorkQualityAppealStore = (*Store)(nil)
