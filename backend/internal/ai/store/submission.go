package aistore

import (
	"context"
	"saasforge.local/backend/internal/ai"
	"saasforge.local/backend/internal/kernel"
)

func (s *Store) LockSubmission(ctx context.Context, wid, id string) (ai.Attempt, []ai.SubmissionObservation, error) {
	a, found, e := s.LockAttempt(ctx, wid, id)
	if e != nil {
		return a, nil, e
	}
	if !found {
		return a, nil, kernel.ErrNotFound
	}
	history, e := s.ReadSubmissionHistory(ctx, wid, id)
	return a, history, e
}

func (s *Store) ReadSubmissionHistory(ctx context.Context, wid, id string) ([]ai.SubmissionObservation, error) {
	rows, e := s.tx.QueryContext(ctx, `SELECT id::text,workspace_id::text,attempt_id::text,state,external_id,request_id,observed_at FROM ai_submission_observations WHERE workspace_id=$1 AND attempt_id=$2 ORDER BY sequence`, wid, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	history := []ai.SubmissionObservation{}
	for rows.Next() {
		var x ai.SubmissionObservation
		if e = rows.Scan(&x.ID, &x.WorkspaceID, &x.AttemptID, &x.State, &x.ExternalID, &x.RequestID, &x.ObservedAt); e != nil {
			return nil, e
		}
		x.ObservedAt = x.ObservedAt.UTC()
		history = append(history, x)
	}
	return history, rows.Err()
}
func (s *Store) AppendSubmission(ctx context.Context, x ai.SubmissionObservation) error {
	_, e := s.tx.ExecContext(ctx, `INSERT INTO ai_submission_observations(id,workspace_id,attempt_id,sequence,state,external_id,request_id,observed_at) SELECT $1,$2,$3,COALESCE(max(sequence),0)+1,$4,$5,$6,$7 FROM ai_submission_observations WHERE workspace_id=$2 AND attempt_id=$3`, x.ID, x.WorkspaceID, x.AttemptID, x.State, x.ExternalID, x.RequestID, x.ObservedAt)
	return identityError(e)
}

var _ ai.SubmissionStore = (*Store)(nil)
