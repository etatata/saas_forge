package workflowstore

import (
	"context"
	"database/sql"
	"dianying.local/backend/internal/kernel"
	"dianying.local/backend/internal/workflow"
	"errors"
)

type Store struct {
	tx                        *sql.Tx
	claimWorkspace, claimTask string
}

func New(tx *sql.Tx) *Store { return &Store{tx: tx} }
func NewTaskScoped(tx *sql.Tx, wid, task string) *Store {
	return &Store{tx: tx, claimWorkspace: wid, claimTask: task}
}
func (s *Store) LockUnit(ctx context.Context, unit string) error {
	_, err := s.tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "workflow-unit:"+unit)
	return err
}
func (s *Store) FindReceipt(ctx context.Context, wid, key string) (workflow.Submission, bool, error) {
	var out workflow.Submission
	err := s.tx.QueryRowContext(ctx, `SELECT s.id::text,s.billing_unit_id::text,s.project_ref,s.project_revision FROM workflow_submission_receipts r JOIN workflow_submissions s ON s.id=r.submission_id WHERE r.workspace_id=$1 AND r.idempotency_key=$2`, wid, key).Scan(&out.ID, &out.UnitID, &out.ProjectRef, &out.ProjectRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) FindSubmission(ctx context.Context, wid, unit string) (workflow.Submission, bool, error) {
	out := workflow.Submission{UnitID: unit}
	err := s.tx.QueryRowContext(ctx, `SELECT id::text,project_ref,project_revision FROM workflow_submissions WHERE workspace_id=$1 AND billing_unit_id=$2`, wid, unit).Scan(&out.ID, &out.ProjectRef, &out.ProjectRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return out, false, nil
	}
	return out, err == nil, err
}
func (s *Store) InsertSubmission(ctx context.Context, wid, key string, row workflow.Submission) error {
	_, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_submissions(id,workspace_id,project_ref,project_revision,billing_unit_id,idempotency_key) VALUES($1,$2,$3,$4,$5,$6)`, row.ID, wid, row.ProjectRef, row.ProjectRevision, row.UnitID, key)
	return err
}
func (s *Store) InsertReceipt(ctx context.Context, wid, key, id string) error {
	result, err := s.tx.ExecContext(ctx, `INSERT INTO workflow_submission_receipts(workspace_id,idempotency_key,submission_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, wid, key, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return kernel.ErrConflict
	}
	return nil
}

var _ workflow.SubmissionStore = (*Store)(nil)
